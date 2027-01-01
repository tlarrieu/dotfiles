package ui

import (
	"deck/theme"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// Every match is highlighted, in any case, through the line's styles; the
// text stays as it was.
func TestHighlight(t *testing.T) {
	line := theme.Bold.Render("Round") + " totals, " + theme.Dim.Render("round again")
	got := Highlight(line, []string{"round"}, "")
	if ansi.Strip(got) != ansi.Strip(line) {
		t.Fatalf("its text changed: %q", ansi.Strip(got))
	}
	on := SGR(theme.Match)
	if on == "" {
		on = "\x1b[7m"
	}
	if n := strings.Count(got, on); n < 2 {
		t.Errorf("%d matches lit: %q", n, got)
	}
	if Highlight(line, nil, "") != line {
		t.Error("no filter: changed")
	}
}

// A title too long, its match past the cut, slides to a little before the
// match; a match already in sight, or none, leaves it as is.
func TestSlide(t *testing.T) {
	title := "A long title about many things, then at last the needle"
	got := Slide(title, []string{"needle"}, 20)
	if !strings.HasPrefix(got, "…") || !strings.Contains(Cut(got, 20), "needle") {
		t.Errorf("not slid to it: %q (%q)", got, Cut(got, 20))
	}
	if Slide(title, []string{"long"}, 20) != title || Slide(title, []string{"zzz"}, 20) != title {
		t.Error("slid with the match in sight, or none")
	}
}

// A match is lit over its styles, which come back after it.
func TestLight(t *testing.T) {
	line := "\x1b[31mx\x1b[0m\x1b[48;2;1;2;3mab\x1b[1mcd\x1b[0mef"
	got := Light(line, []Lighting{0, 0, LitHere, LitHere, 0, LitFound, 0}, "<under>")
	on := lightings()
	want := "\x1b[31mx\x1b[0m\x1b[48;2;1;2;3ma" + on[LitHere] + "b\x1b[1m" + on[LitHere] + "c" +
		"\x1b[0m<under>\x1b[48;2;1;2;3m\x1b[1md\x1b[0m" + on[LitFound] + "e\x1b[0m<under>f"
	if got != want {
		t.Errorf("lit as\n%q\nwant\n%q", got, want)
	}
}
