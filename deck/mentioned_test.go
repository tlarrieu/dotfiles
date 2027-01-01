package main

import (
	"deck/board"
	"deck/glyphs"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A mention: marked, on the Activity tab; space acknowledges it, its row staying
func TestMentioned(t *testing.T) {
	for key, c := range map[string]struct{ called, rerun string }{
		"pr:acme/api#4120": {"github_acknowledge_mention c9", "review-queue"},
		"linear:INV-31":    {"linear_acknowledge INV-31 c9", "linear-issues"},
	} {
		m, s := demoModel(t)
		resize(m, 160, 50)
		pickKey(t, m, key)
		r := m.selected()
		r.Mention = "c9"
		if !talkTab(m.landTab(r)) {
			t.Errorf("%s: lands on %d", key, m.landTab(r))
		}
		if !strings.Contains(indicators(r, false, noEgg, "", false, false, "", nil, 0), glyphs.Mention) {
			t.Errorf("%s: not marked", key)
		}
		press(m, " ")
		if s.last(s.called) != c.called || s.last(s.reran) != c.rerun {
			t.Errorf("%s: called %q, reran %q", key, s.called, s.reran)
		}
		if r := m.selected(); r.Key != key || r.Asks() || r.Mention == "" {
			t.Errorf("%s: gone, or asking still: %+v", key, r)
		}
	}
}

// A ticket's pull request, under it: a pull request's row, its details its own
func TestPullUnderTicket(t *testing.T) {
	of := &board.Row{Key: "linear:X-1", Ticket: &board.Ticket{ID: "X-1", PRs: map[string]string{"o/api#1": "CLOSED"}}}
	r := &board.Row{Key: "pr:o/api#1", Group: board.Review, Child: true, Parent: of, Repo: "o/api", Number: 1, Title: "Dropped", Review: "CLOSED", Faded: true}
	m, _ := demoModel(t)
	m.rows = []*board.Row{of, r}
	if detailKey(r) != r.Key || noPR(r) || rowRef(r) != "o/api#1" || noteKey(r) != r.Key || m.sameIn(projectsMode, r) != "space:X-1" {
		t.Errorf("not its own: %q %q %q %q", detailKey(r), rowRef(r), noteKey(r), m.sameIn(projectsMode, r))
	}
	if line := ansi.Strip(m.row(r, m.measure(), 80, false)); !strings.Contains(line, faces["CLOSED"].glyph) || strings.Contains(line, " — ") {
		t.Errorf("%q", line)
	}
}
