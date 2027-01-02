package commands

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"math"
	"os"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/tlarrieu/coloriage/colors"
)

// The cards' backgrounds, rounded: cells can't be, so they're images under the
// text, by kitty's graphics protocol. Sent once, two a card (picked or not),
// then placed by their ids with each frame laid out anew.

// shapes: the size they were sent for, a cell's in pixels; none: no images
// here, the cells painted instead
type shapes struct{ cellWide, cellHigh int }

const (
	radius   = 9.0
	line     = 2.0 // the frame's
	inset    = 5.0 // above and under, as no row parts two cards
	pickedID = 1000
)

// measure: whether there are images to send, its cells' size known or changed
func (s *shapes) measure() bool {
	if os.Getenv("TERM") != "xterm-kitty" {
		return false
	}
	w, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || w.Col == 0 || w.Row == 0 || w.Xpixel == 0 {
		return false
	}
	now := shapes{int(w.Xpixel / w.Col), int(w.Ypixel / w.Row)}
	if now == *s {
		return false
	}
	*s = now
	return true
}

func (s shapes) on() bool { return s.cellWide > 0 && s.cellHigh > 0 }

// send: all the cards' images
func (s shapes) send(all []card) string {
	var b strings.Builder
	for _, c := range all {
		p := c.palette
		b.WriteString(s.image(c.id, p.Bg.Base, p.Bg.Dimmer))
		b.WriteString(s.image(c.id+pickedID, p.Bg.Base, p.Accent.Base))
	}
	return b.String()
}

func (s shapes) image(id int, fill, edge colors.Color) string {
	w, h := cardWide*s.cellWide, cardHigh*s.cellHigh
	pixels := make([]byte, 0, w*h*4)
	// How far a point is out of the shape, rounded: negative in it
	out := func(x, y float64) float64 {
		dx := math.Abs(x-float64(w)/2) - float64(w)/2 + radius
		dy := math.Abs(y-float64(h)/2) - float64(h)/2 + inset + radius
		return math.Hypot(max(dx, 0), max(dy, 0)) + min(max(dx, dy), 0) - radius
	}
	cover := func(d float64) float64 { return min(max(0.5-d, 0), 1) }
	for y := range h {
		for x := range w {
			d := out(float64(x)+0.5, float64(y)+0.5)
			r, g, b := colors.Blend(fill, edge, float32(cover(d+line))).RGB()
			pixels = append(pixels, r, g, b, uint8(255*cover(d)))
		}
	}
	var packed bytes.Buffer
	z := zlib.NewWriter(&packed)
	_, _ = z.Write(pixels)
	_ = z.Close()

	data := base64.StdEncoding.EncodeToString(packed.Bytes())
	head := fmt.Sprintf("a=t,f=32,o=z,s=%d,v=%d,i=%d,q=2,", w, h, id)
	var b strings.Builder
	for data != "" {
		n := min(len(data), 4096)
		more := 0
		if n < len(data) {
			more = 1
		}
		fmt.Fprintf(&b, "\x1b_G%sm=%d;%s\x1b\\", head, more, data[:n])
		data, head = data[n:], ""
	}
	return b.String()
}

// place: those in sight, over the ones placed before: no cell of its own, to go
// in a line of the frame. Written again only when it changes, or all is.
func (s shapes) place(g *grid, shown []card, sel int) string {
	var b strings.Builder
	b.WriteString("\x1b7\x1b_Ga=d,d=a,q=2\x1b\\")
	for k := g.from * g.columns; k < min((g.from+g.rows)*g.columns, len(shown)); k++ {
		id := shown[k].id
		if k == sel {
			id += pickedID
		}
		fmt.Fprintf(&b, "\x1b[%d;%dH\x1b_Ga=p,i=%d,p=1,z=-1,C=1,q=2\x1b\\",
			g.top+(k/g.columns-g.from)*cardHigh+1, g.left(k/g.columns, len(shown))+k%g.columns*(cardWide+gap)+1, id)
	}
	b.WriteString("\x1b8")
	return b.String()
}
