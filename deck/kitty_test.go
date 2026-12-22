package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// picsOn: images shown as in kitty, cells 10×20, until the test's end
func picsOn(t *testing.T) {
	t.Helper()
	old := pics
	pics.on, pics.cellW, pics.cellH = true, 10, 20
	pics.byURL, pics.wanted, pics.nextID = map[string]*pic{}, map[string]string{}, 0
	forgetRenders()
	t.Cleanup(func() {
		pics = old
		forgetRenders()
		graphics.Lock()
		graphics.pending, graphics.given = nil, nil
		graphics.Unlock()
	})
}

// An image's size in cells: as wide as it is, the width at most, its
// proportions kept, picRows high at most
func TestPicSize(t *testing.T) {
	picsOn(t)
	for _, c := range []struct{ w, h, width, cols, rows int }{
		{200, 100, 80, 20, 5},    // its own size
		{2000, 1000, 80, 80, 20}, // cut to the width
		{100, 2000, 80, 3, 24},   // picRows high at most, narrowed
	} {
		if cols, rows := picSize(c.w, c.h, c.width); cols != c.cols || rows != c.rows {
			t.Errorf("%dx%d in %d: %dx%d, want %dx%d", c.w, c.h, c.width, cols, rows, c.cols, c.rows)
		}
	}
}

// Its placeholders: a row each, cols wide, in its id's color, the first
// cell its row's and column's diacritics
func TestPlaceholders(t *testing.T) {
	lines := placeholders(7, 3, 2)
	if len(lines) != 2 || lipgloss.Width(lines[1]) != 3 {
		t.Fatalf("%q", lines)
	}
	if want := "\x1b[38;5;7m\U0010EEEE̍̅\U0010EEEE\U0010EEEE\x1b[39m"; lines[1] != want {
		t.Errorf("row 1: %q, want %q", lines[1], want)
	}
}

// Markdown's image alone on its line: a link, asked for; fetched, its
// placeholders, marked as its (its placement sent first); out of
// kitty: a link, nothing asked
func TestPicInMarkdown(t *testing.T) {
	const md = "Before\n\n![shot.png](https://uploads.example.com/a?signature=x)\n\nAfter"
	if lines := markdown(md, 40, plain()); strings.Contains(strings.Join(lines, ""), "\U0010EEEE") {
		t.Fatalf("not in kitty: %q", lines)
	}
	picsOn(t)
	lines := ansi.Strip(strings.Join(markdown(md, 40, plain()), "\n"))
	if !strings.Contains(lines, "shot.png") || pics.wanted["https://uploads.example.com/a"] == "" {
		t.Fatalf("not asked for: %q, %v", lines, pics.wanted)
	}
	clear(pics.wanted)
	gotPic(picMsg{key: "https://uploads.example.com/a", file: "/tmp/x.png", w: 100, h: 40})
	got := markdown(md, 40, plain())
	link := func(l string) string { return picMark("https://uploads.example.com/a?signature=x", 10) + l }
	if len(got) != 6 || got[2] != link(placeholders(1, 10, 2)[0]) || got[3] != link(placeholders(1, 10, 2)[1]) ||
		strings.Contains(ansi.Strip(strings.Join(got, "")), "shot.png") {
		t.Errorf("shown:\n%q", got)
	}
	var out bytes.Buffer
	flushGraphics(&out, false)
	if s := out.String(); !strings.HasPrefix(s, "\x1b_Ga=t,t=f,f=100,i=1,q=2;L3RtcC94LnBuZw==\x1b\\") ||
		!strings.HasSuffix(s, "\x1b_Ga=p,U=1,i=1,c=10,r=2,C=1,q=2\x1b\\") {
		t.Errorf("sent: %q", s)
	}
	out.Reset()
	flushGraphics(&out, true)
	if out.String() != "\x1b_Ga=d,d=I,i=1,q=2\x1b\\" {
		t.Errorf("on leaving: %q", out.String())
	}
	// Back (neovim over): given, placed again
	out.Reset()
	flushGraphics(&out, false)
	if out.String() != "\x1b_Ga=t,t=f,f=100,i=1,q=2;L3RtcC94LnBuZw==\x1b\\\x1b_Ga=p,U=1,i=1,c=10,r=2,C=1,q=2\x1b\\" {
		t.Errorf("back: %q", out.String())
	}
	// Linear's node in a description, in its tags: shown
	node := `<linear-image>{"type":"image","attrs":{"src":"https://uploads.example.com/a?signature=y","title":"CleanShot.png","width":100}}</linear-image>`
	if got := markdown(node, 40, plain()); len(got) != 2 || got[0] != picMark("https://uploads.example.com/a?signature=y", 10)+placeholders(1, 10, 2)[0] {
		t.Errorf("Linear's node:\n%q", got)
	}
	// Failing (a signature expired): a link, not asked for again; signed
	// anew (the ticket fetched again), asked for again
	const expired = "![shot.png](https://uploads.example.com/b?signature=old)"
	markdown(expired, 40, plain())
	fetchPics()
	gotPic(picMsg{key: "https://uploads.example.com/b", url: "https://uploads.example.com/b?signature=old", err: true})
	forgetRenders()
	if markdown(expired, 40, plain()); len(pics.wanted) != 0 {
		t.Errorf("asked for again, as signed: %v", pics.wanted)
	}
	markdown("![shot.png](https://uploads.example.com/b?signature=new)", 40, plain())
	if pics.wanted["https://uploads.example.com/b"] != "https://uploads.example.com/b?signature=new" {
		t.Errorf("signed anew, not asked for: %v", pics.wanted)
	}
	clear(pics.wanted)
	// Inline in a sentence: a link still
	if l := markdown("see ![shot](https://uploads.example.com/a) here", 40, plain()); len(l) != 1 {
		t.Errorf("inline: %q", l)
	}
}

// An image fetched: decoded, kept as a PNG (a JPEG converted), its size;
// failing: so
func TestFetchPic(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	img := image.NewRGBA(image.Rect(0, 0, 30, 12))
	img.Set(1, 1, color.White)
	var jpg bytes.Buffer
	_ = jpeg.Encode(&jpg, img, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write(jpg.Bytes())
	}))
	defer srv.Close()
	msg := fetchPic("k", srv.URL+"/a.jpg").(picMsg)
	if msg.err || msg.w != 30 || msg.h != 12 {
		t.Fatalf("%+v", msg)
	}
	if b, err := os.ReadFile(msg.file); err != nil || !bytes.HasPrefix(b, []byte("\x89PNG")) {
		t.Errorf("not a PNG: %v", err)
	}
	if msg := fetchPic("k", srv.URL+"/gone").(picMsg); !msg.err {
		t.Errorf("401: %+v", msg)
	}
}

// The frame drawn: its images' marks dropped, where they were noted; a
// click there opens the image, elsewhere not
func TestClickPic(t *testing.T) {
	frame := "top\n  " + picMark("https://x.y/a.png", 3) + "\x1b[38;5;1mabc\x1b[39m  rest"
	out, spots := notePics(frame)
	if out != "top\n  \x1b[38;5;1mabc\x1b[39m  rest" || len(spots) != 1 || spots[0] != (picSpot{1, 2, 5, "https://x.y/a.png"}) {
		t.Fatalf("%q, %+v", out, spots)
	}
	m, _ := demoModel(t)
	var opened []string
	m.act = func(_ []string, name string, args ...string) (<-chan error, error) {
		opened = append(opened, name+" "+strings.Join(args, " "))
		return nil, nil
	}
	m.focus = func(string) bool { return false }
	m.picSpots = spots
	click := func(x, y int) tea.Cmd {
		return m.clickPic(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	}
	if cmd := click(5, 1); cmd != nil {
		t.Error("past it: opened")
	}
	cmd := click(3, 1)
	if cmd == nil {
		t.Fatal("on it: not opened")
	}
	cmd()
	if len(opened) != 1 || opened[0] != "browser-kiosk https://x.y/a.png" {
		t.Errorf("opened %q", opened)
	}
}

// GitHub's attachments fetched with my token, github.com's alone
func TestPicRequest(t *testing.T) {
	old := ghToken
	ghToken = func() string { return "tok" }
	defer func() { ghToken = old }()
	for url, want := range map[string]string{"https://github.com/user-attachments/assets/a": "token tok",
		"https://uploads.linear.app/a": "", "https://github.com.evil.example/a": ""} {
		req, err := picRequest(url)
		if err != nil || req.Header.Get("Authorization") != want {
			t.Errorf("%s: %q, %v", url, req.Header.Get("Authorization"), err)
		}
	}
}

// An image as HTML (GitHub's editor's), alone on its line: shown as an
// image is; in a table's cell: a link
func TestImageTag(t *testing.T) {
	if got := imageTag(`<img width="1834" alt="step 1" src="https://github.com/user-attachments/assets/b" />`); got != "![step 1](https://github.com/user-attachments/assets/b)" {
		t.Errorf("%q", got)
	}
	picsOn(t)
	gotPic(picMsg{key: "https://github.com/user-attachments/assets/b", file: "/tmp/b.png", w: 100, h: 40})
	got := markdown(`<img width="400" src="https://github.com/user-attachments/assets/b" />`, 40, plain())
	if len(got) != 2 || !strings.HasSuffix(got[0], placeholders(1, 10, 2)[0]) {
		t.Errorf("alone: %q", got)
	}
}

// The frame's links noted: their columns on their line (their text's,
// styled), one cut off to the line's end; a click there opens it
func TestNoteLinks(t *testing.T) {
	frame := "top\n  " + hyperlink("\x1b[4mdocs\x1b[0m", "https://x.y/docs") + " and " + hyperlink("here", "https://x.y/h") +
		"\n" + "\x1b]8;;https://x.y/cut\x1b\\cut off"
	spots := noteLinks(frame)
	want := []picSpot{{1, 2, 6, "https://x.y/docs"}, {1, 11, 15, "https://x.y/h"}, {2, 0, 7, "https://x.y/cut"}}
	if len(spots) != len(want) {
		t.Fatalf("%+v", spots)
	}
	for i := range want {
		if spots[i] != want[i] {
			t.Errorf("%d: %+v, want %+v", i, spots[i], want[i])
		}
	}
}

// A link in the details, drawn: a plain click on it opens it
func TestClickLink(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	var opened []string
	m.act = func(_ []string, name string, args ...string) (<-chan error, error) {
		opened = append(opened, name+" "+strings.Join(args, " "))
		return nil, nil
	}
	m.focus = func(string) bool { return false }
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	m.View()
	const url = "https://en.wikipedia.org/wiki/ISO_4217"
	for _, s := range m.picSpots {
		if s.url == url {
			cmd := m.clickPic(tea.MouseMsg{X: s.x, Y: s.y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
			if cmd == nil {
				t.Fatal("not opened")
			}
			cmd()
			if len(opened) != 1 || opened[0] != "browser-kiosk "+url {
				t.Errorf("opened %q", opened)
			}
			return
		}
	}
	t.Errorf("no link noted: %+v", m.picSpots)
}

// An image a frame asks for: deck woken at once to fetch it (not on the
// clock's next tick), once for those asked together
func TestPicsWake(t *testing.T) {
	picsOn(t)
	woke := make(chan struct{}, 4)
	pics.wake = func() { woke <- struct{}{} }
	picLines("https://example.com/a.png", 40)
	picLines("https://example.com/b.png", 40)
	select {
	case <-woke:
	case <-time.After(time.Second):
		t.Fatal("not woken")
	}
	select {
	case <-woke:
		t.Error("woken twice")
	case <-time.After(50 * time.Millisecond):
	}
	if len(pics.wanted) != 2 || fetchPics() == nil {
		t.Errorf("not wanted: %v", pics.wanted)
	}
}
