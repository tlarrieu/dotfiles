package main

import (
	"deck/board"
	"deck/glyphs"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// The bar's row block: a branch named for a ticket, up to it; another,
// cut at 12 characters
func TestBarRowBranch(t *testing.T) {
	for branch, want := range map[string]string{
		"tl/taxco-576/sync-teledec-statuses-on-all-declarations": " tl/taxco-576",
		"tl/inv-1234/factur-x":                 " tl/inv-1234",
		"dark-mode":                            " dark-mode",
		"refactor/money-rounding-half-to-even": " refactor/mon…",
	} {
		if got := barRow(&board.Row{Repo: "acme/api", Branch: branch}, nil); !strings.HasSuffix(got, glyphs.Branch+want) {
			t.Errorf("%s: %q, want it to end in %q", branch, got, glyphs.Branch+want)
		}
	}
}

// The filter kept, then what's told: a slant between, only with both
func TestBarSlantTold(t *testing.T) {
	m, _ := demoModel(t)
	m.filter.SetValue("dot")
	if got := ansi.Strip(m.barStrip(80, false)); got != " "+glyphs.Filter+" dot" {
		t.Errorf("the filter alone: %q", got)
	}
	m.say("None here")
	if got := ansi.Strip(m.barStrip(80, false)); got != " "+glyphs.Filter+" dot "+glyphs.SepThin+" None here" {
		t.Errorf("both: %q", got)
	}
	m.filter.SetValue("")
	if got := ansi.Strip(m.barStrip(80, false)); got != " None here" {
		t.Errorf("told alone: %q", got)
	}
	// Uncommitted lines, a refresh failed, what's told: a slant between each
	if got := ansi.Strip(m.barStrip(80, true)); got != " "+glyphs.SepThin+" None here" {
		t.Errorf("after something: %q", got)
	}
	m.width, m.height = 200, 40
	m.dirty.key, m.dirty.Files, m.dirty.Removed = m.selected().Key, 1, 6
	m.status.Failed, m.failUntil = "github", m.now.Add(time.Minute)
	mark := ansi.Strip(m.dirtyMark())
	why, failed := m.barStatus()
	if !failed {
		t.Fatal("no failure")
	}
	if got, want := ansi.Strip(m.viewBottom()), " "+mark+" "+glyphs.SepThin+" "+why+" "+glyphs.SepThin+" None here"; !strings.Contains(got, want) {
		t.Errorf("all three: %q, not %q", got, want)
	}
}
