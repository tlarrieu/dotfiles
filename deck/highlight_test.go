package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The words shown, any case, each time, through the line's styles; its
// text as it was
func TestHighlight(t *testing.T) {
	line := bold.Render("Round") + " totals, " + dim.Render("round again")
	got := highlight(line, []string{"round"}, "")
	if ansi.Strip(got) != ansi.Strip(line) {
		t.Fatalf("its text changed: %q", ansi.Strip(got))
	}
	on := sgrOf(match)
	if on == "" {
		on = "\x1b[7m"
	}
	if n := strings.Count(got, on); n < 2 {
		t.Errorf("%d matches lit: %q", n, got)
	}
	if highlight(line, nil, "") != line {
		t.Error("no filter: changed")
	}
}

// A title too long, its match past the cut: from a little before it, the
// match in sight; in sight already, or none: as is
func TestSlide(t *testing.T) {
	title := "A long title about many things, then at last the needle"
	got := slide(title, []string{"needle"}, 20)
	if !strings.HasPrefix(got, "…") || !strings.Contains(cut(got, 20), "needle") {
		t.Errorf("not slid to it: %q (%q)", got, cut(got, 20))
	}
	if slide(title, []string{"long"}, 20) != title || slide(title, []string{"zzz"}, 20) != title {
		t.Error("slid with the match in sight, or none")
	}
}

// Live: the rows kept, their matches lit as it's typed; gone with the
// filter
func TestFilterLit(t *testing.T) {
	m, _ := demoModel(t)
	on := sgrOf(match)
	if on == "" {
		on = "\x1b[7m"
	}
	press(m, "ctrl+f")
	typed(m, "round")
	if v := m.viewList(160); !strings.Contains(v, on) {
		t.Fatalf("nothing lit:\n%s", ansi.Strip(v))
	}
	press(m, "esc")
	if v := m.viewList(160); strings.Contains(v, on) {
		t.Error("lit, the filter gone")
	}
}
