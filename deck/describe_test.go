package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/settings"
)

// neovimWrites: m's neovim stubbed: the file it's given, as it was (seen),
// written over with text ("": left as it was, quit unwritten)
func neovimWrites(m *model, text string, seen *string) {
	m.exec = func(c *exec.Cmd, done tea.ExecCallback) tea.Cmd {
		file := c.Args[len(c.Args)-1]
		data, _ := os.ReadFile(file)
		*seen = string(data)
		if text != "" {
			_ = os.WriteFile(file, []byte(text), 0o600)
		}
		return func() tea.Msg { return done(nil) }
	}
}

// What neovim's file holds: the title, a blank line, the description; back:
// its first line the title, the rest the description
func TestDescribeText(t *testing.T) {
	text := describeText(" Round half to even ", "## Why\n\nBanks do\n")
	if text != "Round half to even\n\n## Why\n\nBanks do\n" {
		t.Errorf("%q", text)
	}
	if title, body := describedText(text); title != "Round half to even" || body != "## Why\n\nBanks do" {
		t.Errorf("%q %q", title, body)
	}
	if title, body := describedText("\nOnly a title\n"); title != "Only a title" || body != "" {
		t.Errorf("%q %q", title, body)
	}
}

// enter on my pull request's Description tab: its title and description in
// neovim; written: both saved, shown at once; unwritten: nothing
func TestDescribePR(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDescription)
	m.View()
	pr := detailRow(m.selected())
	was := pr.Title
	var seen string
	neovimWrites(m, "", &seen)
	press(m, "enter")
	if !strings.HasPrefix(seen, was+"\n\n") || !strings.Contains(seen, "Round in the currency") {
		t.Fatalf("neovim given %q", seen)
	}
	if strings.HasPrefix(s.last(s.called), "github_edit_pr") || m.note != "Unchanged: nothing saved" {
		t.Fatalf("quit unwritten: %q, %q", s.last(s.called), m.note)
	}
	neovimWrites(m, "Round totals half to even\n\nBanks do it this way.\n", &seen)
	press(m, "enter")
	if got := s.last(s.called); got != "github_edit_pr acme/api 4127 Round totals half to even Banks do it this way." {
		t.Fatalf("saved: %q", got)
	}
	if pr.Title != "Round totals half to even" || m.details["pr:acme/api#4127"].Description != "Banks do it this way." {
		t.Fatalf("not shown at once: %q", pr.Title)
	}
	s.replies["github_edit_pr"] = "!Resource not accessible"
	neovimWrites(m, "Another title\n\nAnother body\n", &seen)
	press(m, "enter")
	if pr.Title != "Round totals half to even" || !m.noteFailed {
		t.Fatalf("refused: %q, %q", pr.Title, m.note)
	}
}

// Another's pull request: not mine to edit, neovim not opened
func TestDescribeNotMine(t *testing.T) {
	m, _ := demoModel(t)
	for _, r := range m.visible {
		if prRow(r) && detailRow(r).Group == board.Review {
			pickKey(t, m, r.Key)
			break
		}
	}
	if r := m.selected(); r == nil || !prRow(r) {
		t.Skip("no pull request to review in the demo")
	}
	showTab(m, tabDescription)
	m.View()
	var seen string
	neovimWrites(m, "x\n", &seen)
	press(m, "enter")
	if seen != "" || !strings.Contains(m.note, "Not mine") {
		t.Fatalf("another's: %q, %q", seen, m.note)
	}
}

// enter on a ticket's Ticket tab: its title, its description; only what
// changed saved
func TestDescribeTicket(t *testing.T) {
	m, s := demoModel(t)
	id := ""
	for _, r := range m.visible { // (one fetched: the demo's others still coming, failing)
		if r.Ticket == nil {
			continue
		}
		if d := m.tickets[r.Ticket.ID]; d != nil && d.err == "" && (d.static || !d.at.IsZero()) {
			id = r.Ticket.ID
			pickKey(t, m, r.Key)
			break
		}
	}
	if id == "" {
		t.Fatal("no ticket fetched in the demo")
	}
	showTab(m, tabChecks)
	m.View()
	r := m.selected()
	d := m.tickets[r.Ticket.ID]
	title := cmpOr(d.Issue.Title, r.Ticket.Title)
	var seen string
	neovimWrites(m, title+"\n\nWhat it's about, written anew.\n", &seen)
	press(m, "enter")
	if !strings.HasPrefix(seen, title+"\n\n") {
		t.Fatalf("neovim given %q (%q, tab %d)", seen, m.note, m.shownTab())
	}
	if got := s.last(s.called); got != `linear_save `+id+` {"description":"What it's about, written anew."}` {
		t.Fatalf("saved: %q", got)
	}
	if d.Issue.Description != "What it's about, written anew." {
		t.Fatal("not shown at once")
	}
}

// ctrl+, (alt+, as kitty sends it in deck): the settings in neovim, created
// when missing; deck back once it quits
func TestEditSettings(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, _ := demoModel(t)
	var file string
	m.exec = func(c *exec.Cmd, done tea.ExecCallback) tea.Cmd {
		file = c.Args[len(c.Args)-1]
		if !m.reviewing {
			t.Error("not told neovim has the terminal")
		}
		return func() tea.Msg { return done(nil) }
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{','}, Alt: true}) // (alt+,)
	drain(m, cmd)
	if file != settings.File() || missing(file) {
		t.Fatalf("not the settings: %q", file)
	}
	if m.reviewing {
		t.Error("neovim over, still told reviewing")
	}
}

// missing: whether file is not there
func missing(file string) bool {
	_, err := os.Stat(file)
	return err != nil
}
