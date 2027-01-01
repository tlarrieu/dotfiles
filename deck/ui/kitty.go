package ui

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"maps"
	"net/http"
	"os"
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
// markdown, fetched once, shown as Unicode placeholders (U+10EEEE, a virtual
// placement, U=1), so text scrolls and clips with them. Elsewhere, a link

// pic: an image fetched, by its URL (its query left out: Linear signs its
// uploads' links for minutes)
type pic struct {
	id     int // kitty's (1-255: a 256-color foreground holds it)
	w, h   int // in pixels
	placed [2]int
	err    bool
	tried  string // failing (or under way): the link it was, signed
}

// Pics: the images, while kitty shows them (nil: it doesn't)
var Pics struct {
	On     bool
	cellW  int
	cellH  int
	byURL  map[string]*pic
	wanted map[string]string // the images to fetch: their links, signed
	nextID int
	// Wake: a frame asks for images, with no message to answer with, so this
	// fetches them at once, not on the clock's next tick (nil: the tick
	// does)
	Wake func()
}

type PicsWantedMsg struct{}

const picRows = 24

// StartPics: images shown only in kitty, not through tmux nor in a snapshot
func StartPics() {
	if os.Getenv("KITTY_WINDOW_ID") == "" || os.Getenv("TMUX") != "" {
		return
	}
	Pics.On = true
	Pics.byURL = map[string]*pic{}
	Pics.wanted = map[string]string{}
	MeasureCells()
}

// MeasureCells: a cell's size in pixels, as the terminal tells it (else a
// guess)
func MeasureCells() {
	Pics.cellW, Pics.cellH = 10, 20
	if ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ); err == nil && ws.Col > 0 && ws.Row > 0 && ws.Xpixel > 0 {
		Pics.cellW, Pics.cellH = int(ws.Xpixel)/int(ws.Col), int(ws.Ypixel)/int(ws.Row)
	}
}

func picKey(url string) string { u, _, _ := strings.Cut(url, "?"); return u }

// picLines: an image's lines, width wide at most: its placeholders, its
// placement asked of kitty at its size. nil when not shown (not in kitty,
// not fetched yet, or failing). A failing one is asked for again once its
// link is signed anew: Linear's signatures last 5 minutes, so a prefetched
// description can hold an expired one
func picLines(url string, width int) []string {
	if !Pics.On || url == "" {
		return nil
	}
	p := Pics.byURL[picKey(url)]
	if p == nil || p.err && p.tried != "" && p.tried != url {
		if len(Pics.wanted) == 0 && Pics.Wake != nil {
			go Pics.Wake() // off the frame: its program waits on it
		}
		Pics.wanted[picKey(url)] = url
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

// picSize: an image's size in cells, proportions kept.
func picSize(w, h, width int) (cols, rows int) {
	cols = max(min(width, ceilDiv(w, Pics.cellW)), 1)
	rows = max(ceilDiv(h*cols*Pics.cellW, w*Pics.cellH), 1)
	if rows > picRows {
		rows = picRows
		cols = max(min(cols, ceilDiv(w*rows*Pics.cellH, h*Pics.cellW)), 1)
	}
	return cols, min(rows, len(kittyDiacritics))
}

func ceilDiv(a, b int) int { return (a + max(b, 1) - 1) / max(b, 1) }

// placeholders: an image's cells, rows of cols: the first of each row
// carries its row and column diacritics, the rest are bare (kitty counts
// them on), in its id's color
func placeholders(id, cols, rows int) []string {
	out := make([]string, rows)
	for r := range rows {
		out[r] = fmt.Sprintf("\x1b[38;5;%dm\U0010EEEE%c%c%s\x1b[39m", id, kittyDiacritics[r], kittyDiacritics[0],
			strings.Repeat("\U0010EEEE", cols-1))
	}
	return out
}

type PicMsg struct {
	key, url string // url: as signed
	file     string
	w, h     int
	err      bool
}

func FetchPics() tea.Cmd {
	if !Pics.On || len(Pics.wanted) == 0 {
		return nil
	}
	var cmds []tea.Cmd
	for key, url := range Pics.wanted {
		Pics.byURL[key] = &pic{err: true, tried: url} // under way: shown as a link meanwhile
		cmds = append(cmds, func() tea.Msg { return fetchPic(key, url) })
	}
	clear(Pics.wanted)
	return tea.Batch(cmds...)
}

var picClient = &http.Client{Timeout: 20 * time.Second}

// picRequest: an image's request. GitHub's attachments of a private
// repository are mine to see, with my token (github.com alone: off it, the
// client drops it on a redirect to S3's)
func picRequest(url string) (*http.Request, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err == nil && req.URL.Host == "github.com" {
		if token := GhToken(); token != "" {
			req.Header.Set("Authorization", "token "+token)
		}
	}
	return req, err
}

// GhToken: my GitHub token ("": none), the app's to tell
var GhToken = func() string { return "" }

// fetchPic: an image as a PNG file, as kitty reads it, in ImagesDir
func fetchPic(key, url string) tea.Msg {
	fail := PicMsg{key: key, url: url, err: true}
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
	dir := ImagesDir()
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
	return PicMsg{key: key, file: file, w: b.Dx(), h: b.Dy()}
}

// An image's bounds, to decode it: a few KB of PNG can claim 20000×20000
// pixels, which decoding would fill (gigabytes); a screenshot's well
// within (8K: 33M)
const (
	picMaxSide   = 16384
	picMaxPixels = 50_000_000
)

// decodePic: an image's pixels, if its header (read first) tells a size
// within bounds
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

// GotPic: an image fetched, given to kitty (its file read at once, kept),
// the renders that showed its link forgotten
func GotPic(msg PicMsg) {
	if !Pics.On {
		return
	}
	if msg.err || msg.w == 0 || msg.h == 0 {
		Pics.byURL[msg.key] = &pic{err: true, tried: msg.url}
		return
	}
	Pics.nextID = Pics.nextID%255 + 1
	p := &pic{id: Pics.nextID, w: msg.w, h: msg.h}
	Pics.byURL[msg.key] = p
	for k, o := range Pics.byURL { // its id reused: the image it had, a link again
		if o != p && o.id == p.id {
			delete(Pics.byURL, k)
		}
	}
	sendPic(p.id, msg.file)
	ForgetRenders()
}

// graphics: kitty's commands, written before the next frame: Bubble Tea
// writes from its own goroutine
var graphics struct {
	sync.Mutex
	pending []string
	given   map[int][2]string // the images given to kitty, by id: what gave each, what placed it
}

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
// alternate screen the images are freed instead, pending again when it's
// back (neovim over; deck quitting: never)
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

// PicMark: zero cells wide, an APC nothing reads, before an image's line:
// its link, its width
func PicMark(url string, width int) string {
	return fmt.Sprintf("\x1b_deck-pic;%d;%s\x1b\\", width, url)
}

// PicSpot: an image's or a link's line on screen: its columns, from x to
// before end
type PicSpot struct {
	Y, X, End int
	Url       string
}

func NotePics(frame string) (string, []PicSpot) {
	if !strings.Contains(frame, "\x1b_deck-pic;") {
		return frame, nil
	}
	var spots []PicSpot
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
			spots = append(spots, PicSpot{y, x, x + n, url})
			l = l[:i] + l[i+end+2:]
		}
		lines[y] = l
	}
	return strings.Join(lines, "\n"), spots
}

// NoteLinks: where the frame's hyperlinks are (OSC 8), each line's. A plain
// click opens them, as shift+click does: deck holds the mouse
func NoteLinks(frame string) []PicSpot {
	if !strings.Contains(frame, "\x1b]8;;") {
		return nil
	}
	var spots []PicSpot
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
			text, after, _ := strings.Cut(rest, "\x1b]8;;\x1b\\") // cut off: to the line's end
			if url != "" {
				spots = append(spots, PicSpot{y, x, x + ansi.StringWidth(text), url})
			}
			l = l[:i] + text + after
		}
	}
	return spots
}
