package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif" // (decoded, as png and jpeg)
	_ "image/jpeg"
	"image/png"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/sys/unix"
)

// Images in kitty (its graphics protocol): an image alone on its line in
// markdown (a ticket's description, a comment), fetched once, shown where
// its link was. Kitty is given the image's file, a
// virtual placement of it (U=1), then the frame holds Unicode placeholders
// (U+10EEEE, its row and column in diacritics, its id in their color):
// text, as the frame's other cells, scrolled and clipped with them; a
// click on it opens it (see picMark; not a hyperlink: kitty would
// underline it all, hovered).
// Elsewhere than in kitty, an image stays a link

// pic: an image fetched, by its URL (its query left out: Linear signs
// its uploads' links for minutes)
type pic struct {
	id     int // kitty's (1-255: a 256-color foreground holds it)
	w, h   int // in pixels
	placed [2]int
	err    bool
	tried  string // failing (or under way): the link it was, signed (see picLines)
}

// pics: the images, while kitty shows them (nil: it doesn't, see
// startPics)
var pics struct {
	on     bool
	cellW  int
	cellH  int
	byURL  map[string]*pic
	wanted map[string]string // the images to fetch: their links, signed
	nextID int
	// wake: tells deck images are wanted (a frame asks for them, see
	// picLines: no message to answer with), so it fetches them at once,
	// not on the clock's next tick (nil: the tick does)
	wake func()
}

// picsWantedMsg: images asked for by a frame, to fetch (see pics.wake)
type picsWantedMsg struct{}

// picRows: an image's height at most, in rows
const picRows = 24

// startPics: images shown, in kitty (not through tmux, nor in a
// snapshot)
func startPics() {
	if os.Getenv("KITTY_WINDOW_ID") == "" || os.Getenv("TMUX") != "" {
		return
	}
	pics.on = true
	pics.byURL = map[string]*pic{}
	pics.wanted = map[string]string{}
	measureCells()
}

// measureCells: a cell's size in pixels, as the terminal tells it (else a
// guess)
func measureCells() {
	pics.cellW, pics.cellH = 10, 20
	if ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ); err == nil && ws.Col > 0 && ws.Row > 0 && ws.Xpixel > 0 {
		pics.cellW, pics.cellH = int(ws.Xpixel)/int(ws.Col), int(ws.Ypixel)/int(ws.Row)
	}
}

func picKey(url string) string { u, _, _ := strings.Cut(url, "?"); return u }

// picLines: an image's lines, width wide at most: its placeholders, its
// placement asked of kitty at its size; nil when not shown (not in kitty,
// not fetched yet: asked for, see fetchPics; failing). Failing, it's asked
// for again when its link is signed anew: Linear's signatures last 5
// minutes, a description prefetched (see prefetchFresh) can hold one
// expired, its next fetch a fresh one
func picLines(url string, width int) []string {
	if !pics.on || url == "" {
		return nil
	}
	p := pics.byURL[picKey(url)]
	if p == nil || p.err && p.tried != "" && p.tried != url {
		if len(pics.wanted) == 0 && pics.wake != nil {
			go pics.wake() // (off the frame: its program waits on it)
		}
		pics.wanted[picKey(url)] = url
		return nil
	}
	if p.err {
		return nil
	}
	cols, rows := picSize(p.w, p.h, width)
	if p.placed != [2]int{cols, rows} {
		p.placed = [2]int{cols, rows}
		placePic(p.id, cols, rows)
	}
	return placeholders(p.id, cols, rows)
}

// picSize: an image's size in cells: as wide as it is (in cells), the
// width at most, picRows high at most, its proportions kept
func picSize(w, h, width int) (cols, rows int) {
	cols = max(min(width, ceilDiv(w, pics.cellW)), 1)
	rows = max(ceilDiv(h*cols*pics.cellW, w*pics.cellH), 1)
	if rows > picRows {
		rows = picRows
		cols = max(min(cols, ceilDiv(w*rows*pics.cellH, h*pics.cellW)), 1)
	}
	return cols, min(rows, len(kittyDiacritics))
}

func ceilDiv(a, b int) int { return (a + max(b, 1) - 1) / max(b, 1) }

// placeholders: an image's cells, rows of cols: on each, its first one
// its row's and column's diacritics, the next ones bare (kitty counts
// them on), in its id's color
func placeholders(id, cols, rows int) []string {
	out := make([]string, rows)
	for r := range rows {
		out[r] = fmt.Sprintf("\x1b[38;5;%dm\U0010EEEE%c%c%s\x1b[39m", id, kittyDiacritics[r], kittyDiacritics[0],
			strings.Repeat("\U0010EEEE", cols-1))
	}
	return out
}

// picMsg: an image fetched (its file, its size), or failing
type picMsg struct {
	key, url string // (url: as signed)
	file     string
	w, h     int
	err      bool
}

// fetchPics: fetches the images asked for (see picLines)
func fetchPics() tea.Cmd {
	if !pics.on || len(pics.wanted) == 0 {
		return nil
	}
	var cmds []tea.Cmd
	for key, url := range pics.wanted {
		pics.byURL[key] = &pic{err: true, tried: url} // (under way: shown as a link meanwhile)
		cmds = append(cmds, func() tea.Msg { return fetchPic(key, url) })
	}
	clear(pics.wanted)
	return tea.Batch(cmds...)
}

var picClient = &http.Client{Timeout: 20 * time.Second}

// picRequest: an image's request: GitHub's attachments (a private
// repository's) mine to see, with my token (github.com's alone: off it, a
// redirect to S3's, the client drops it)
func picRequest(url string) (*http.Request, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err == nil && req.URL.Host == "github.com" {
		if token := ghToken(); token != "" {
			req.Header.Set("Authorization", "token "+token)
		}
	}
	return req, err
}

// ghToken: my GitHub token, as gh has it, read once ("": none)
var ghToken = sync.OnceValue(func() string {
	out, err := exec.Command("gh", "auth", "token").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
})

// fetchPic: an image, as a PNG file (as kitty reads it, see sendPic) in
// imagesDir
func fetchPic(key, url string) tea.Msg {
	fail := picMsg{key: key, url: url, err: true}
	req, err := picRequest(url)
	if err != nil {
		return fail
	}
	resp, err := picClient.Do(req)
	if err != nil {
		return fail
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fail
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return fail
	}
	img, format, err := decodePic(body)
	if err != nil {
		return fail
	}
	sum := sha256.Sum256([]byte(key))
	dir := imagesDir()
	if os.MkdirAll(dir, 0o700) != nil {
		return fail
	}
	file := filepath.Join(dir, "shown-"+hex.EncodeToString(sum[:8])+".png")
	if format != "png" {
		var buf bytes.Buffer
		if png.Encode(&buf, img) != nil {
			return fail
		}
		body = buf.Bytes()
	}
	if os.WriteFile(file, body, 0o600) != nil {
		return fail
	}
	b := img.Bounds()
	return picMsg{key: key, file: file, w: b.Dx(), h: b.Dy()}
}

// An image's bounds, to decode it: a few KB of PNG can claim 20000×20000
// pixels, which decoding would fill (gigabytes); a screenshot's well
// within (8K: 33M)
const (
	picMaxSide   = 16384
	picMaxPixels = 50_000_000
)

// decodePic: an image's pixels, once its header (read first) tells a size
// within bounds (see picMaxPixels)
func decodePic(body []byte) (image.Image, string, error) {
	c, _, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	if c.Width <= 0 || c.Height <= 0 || c.Width > picMaxSide || c.Height > picMaxSide || c.Width*c.Height > picMaxPixels {
		return nil, "", fmt.Errorf("image too large: %d×%d", c.Width, c.Height)
	}
	return image.Decode(bytes.NewReader(body))
}

// gotPic: an image fetched, given to kitty (its file read at once: kept,
// for it read it there), the renders that showed its link forgotten
func gotPic(msg picMsg) {
	if !pics.on {
		return
	}
	if msg.err || msg.w == 0 || msg.h == 0 {
		pics.byURL[msg.key] = &pic{err: true, tried: msg.url}
		return
	}
	pics.nextID = pics.nextID%255 + 1
	p := &pic{id: pics.nextID, w: msg.w, h: msg.h}
	pics.byURL[msg.key] = p
	for k, o := range pics.byURL { // (its id reused: the image it had, a link again)
		if o != p && o.id == p.id {
			delete(pics.byURL, k)
		}
	}
	sendPic(p.id, msg.file)
	forgetRenders()
}

// graphics: kitty's commands, written before the next frame (see
// cursorOutput: Bubble Tea writes from its own goroutine)
var graphics struct {
	sync.Mutex
	pending []string
	given   map[int][2]string // the images given to kitty, by id: what gave each, what placed it
}

// sendPic: an image's file given to kitty, as id
func sendPic(id int, file string) {
	give := fmt.Sprintf("\x1b_Ga=t,t=f,f=100,i=%d,q=2;%s\x1b\\", id, base64.StdEncoding.EncodeToString([]byte(file)))
	graphics.Lock()
	defer graphics.Unlock()
	if graphics.given == nil {
		graphics.given = map[int][2]string{}
	}
	graphics.given[id] = [2]string{give}
	graphics.pending = append(graphics.pending, give)
}

// placePic: image id placed (virtually: see placeholders), cols by rows
func placePic(id, cols, rows int) {
	place := fmt.Sprintf("\x1b_Ga=p,U=1,i=%d,c=%d,r=%d,C=1,q=2\x1b\\", id, cols, rows)
	graphics.Lock()
	defer graphics.Unlock()
	if g, ok := graphics.given[id]; ok {
		graphics.given[id] = [2]string{g[0], place}
	}
	graphics.pending = append(graphics.pending, place)
}

// flushGraphics: kitty's commands pending, written to out; on leaving the
// alternate screen, the images freed instead, pending again for when it's
// back (neovim over, see lend.go; deck quitting: never)
func flushGraphics(out io.Writer, leaving bool) {
	graphics.Lock()
	defer graphics.Unlock()
	if leaving {
		graphics.pending = nil
		for _, id := range slices.Sorted(maps.Keys(graphics.given)) {
			_, _ = fmt.Fprintf(out, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id)
			for _, cmd := range graphics.given[id] {
				if cmd != "" {
					graphics.pending = append(graphics.pending, cmd)
				}
			}
		}
		return
	}
	for _, c := range graphics.pending {
		_, _ = io.WriteString(out, c)
	}
	graphics.pending = nil
}

// picMark: zero cells wide (an APC nothing reads, as cursorMark), before an
// image's line: its link, its width; the frame drawn, where it is noted,
// the mark dropped (see notePics)
func picMark(url string, width int) string {
	return fmt.Sprintf("\x1b_deck-pic;%d;%s\x1b\\", width, url)
}

// picSpot: an image's line on screen, a link's, its columns (from x, to
// before end)
type picSpot struct {
	y, x, end int
	url       string
}

// notePics: the frame without its images' marks (see picMark), where
// they were
func notePics(frame string) (string, []picSpot) {
	if !strings.Contains(frame, "\x1b_deck-pic;") {
		return frame, nil
	}
	var spots []picSpot
	lines := strings.Split(frame, "\n")
	for y, l := range lines {
		for {
			i := strings.Index(l, "\x1b_deck-pic;")
			if i < 0 {
				break
			}
			end := strings.Index(l[i:], "\x1b\\")
			if end < 0 {
				break
			}
			width, url, _ := strings.Cut(l[i+len("\x1b_deck-pic;"):i+end], ";")
			n, _ := strconv.Atoi(width)
			x := ansi.StringWidth(l[:i])
			spots = append(spots, picSpot{y, x, x + n, url})
			l = l[:i] + l[i+end+2:]
		}
		lines[y] = l
	}
	return strings.Join(lines, "\n"), spots
}

// noteLinks: where the frame's hyperlinks are (OSC 8, see hyperlink), each
// line's: a plain click opens them as shift+click does (the mouse is
// deck's: see clickLink)
func noteLinks(frame string) []picSpot {
	if !strings.Contains(frame, "\x1b]8;;") {
		return nil
	}
	var spots []picSpot
	for y, l := range strings.Split(frame, "\n") {
		for {
			i := strings.Index(l, "\x1b]8;;")
			if i < 0 {
				break
			}
			end := strings.Index(l[i:], "\x1b\\")
			if end < 0 {
				break
			}
			url, rest := l[i+len("\x1b]8;;"):i+end], l[i+end+2:]
			x := ansi.StringWidth(l[:i])
			text, after, _ := strings.Cut(rest, "\x1b]8;;\x1b\\") // (cut off: to the line's end)
			if url != "" {
				spots = append(spots, picSpot{y, x, x + ansi.StringWidth(text), url})
			}
			l = l[:i] + text + after
		}
	}
	return spots
}
