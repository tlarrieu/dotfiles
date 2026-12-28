package main

import (
	"cmp"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/settings"
)

// neovimWrites: neovim stubbed; the file it's given is seen, then written
// over with text ("": left as it was, quit unwritten).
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

// neovim's file: the title, a blank line, the description; read back the
// same way.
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

// Written, both saved and shown at once; unwritten, nothing.
func TestDescribePR(t *testing.T) {
	m, s := demoOn(t, "pr:acme/api#4127", tabMain)
	m.View()
	pr := detailRow(m.selected())
	was, wasBody := pr.Title, m.details["pr:acme/api#4127"].Description
	var seen string
	neovimWrites(m, "", &seen)
	press(m, "c")
	if !strings.HasPrefix(seen, was+"\n\n") || !strings.Contains(seen, "Round in the currency") {
		t.Fatalf("neovim given %q", seen)
	}
	if strings.HasPrefix(s.last(s.called), "github_edit_pr") || m.note != "" || len(s.failed) > 0 {
		t.Fatalf("quit unwritten: %q, %q", s.last(s.called), m.note)
	}
	neovimWrites(m, "Round totals half to even\n\nBanks do it this way.\n", &seen)
	press(m, "c")
	if got := s.last(s.called); got != "github_edit_pr acme/api 4127 Round totals half to even Banks do it this way. "+wasBody {
		t.Fatalf("saved: %q", got)
	}
	if pr.Title != "Round totals half to even" || m.details["pr:acme/api#4127"].Description != "Banks do it this way." {
		t.Fatalf("not shown at once: %q", pr.Title)
	}
	s.replies["github_edit_pr"] = "!Resource not accessible"
	neovimWrites(m, "Another title\n\nAnother body\n", &seen)
	press(m, "c")
	if pr.Title != "Round totals half to even" || len(s.failed) == 0 {
		t.Fatalf("refused: %q, %q", pr.Title, s.last(s.failed))
	}
}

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
	showTab(m, tabMain)
	m.View()
	var seen string
	neovimWrites(m, "x\n", &seen)
	press(m, "c")
	if seen != "" || !strings.Contains(m.note, "Not mine") {
		t.Fatalf("another's: %q, %q", seen, m.note)
	}
}

// Only what changed is saved.
func TestDescribeTicket(t *testing.T) {
	m, s := demoModel(t)
	id := ""
	for _, r := range m.visible {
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
	showTab(m, tabMain)
	m.View()
	r := m.selected()
	d := m.tickets[r.Ticket.ID]
	wasBody := d.Issue.Description
	title := cmp.Or(d.Issue.Title, r.Ticket.Title)
	var seen string
	neovimWrites(m, title+"\n\nWhat it's about, written anew.\n", &seen)
	press(m, "c")
	if !strings.HasPrefix(seen, title+"\n\n") {
		t.Fatalf("neovim given %q (%q, tab %d)", seen, m.note, m.shownTab())
	}
	if got := s.last(s.called); got != `linear_describe `+id+` {"description":"What it's about, written anew."} `+wasBody {
		t.Fatalf("saved: %q", got)
	}
	if d.Issue.Description != "What it's about, written anew." {
		t.Fatal("not shown at once")
	}
}

// ctrl+, (alt+, as kitty sends it in deck) opens the settings in neovim,
// created when missing. Suspended, it goes back to that one, no row's.
func TestEditSettings(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, _, ran, over := jobsModel(t)
	run, opened := m.job, ""
	m.job = func(j *nvimJob, done func(bool, error) tea.Msg) tea.Cmd {
		if !m.nvimUp {
			t.Error("not told neovim has the terminal")
		}
		opened = strings.Join(j.open, "|")
		return run(j, done)
	}
	edit := func() {
		_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{','}, Alt: true})
		drain(m, cmd)
	}
	edit()
	first := (*ran)[0]
	if !slices.Contains(first.cmd.Args, settings.File()) || missing(settings.File()) {
		t.Fatalf("not the settings: %q", first.cmd.Args)
	}
	if m.nvimUp || len(m.nvims) != 1 || !strings.Contains(m.note, "suspended in deck's settings · ctrl+,") {
		t.Fatalf("suspended: up %v, %d kept, told %q", m.nvimUp, len(m.nvims), m.note)
	}
	if lost := m.unsaved(); len(lost) != 1 || lost[0] != "neovim suspended in deck's settings" {
		t.Errorf("quitting: told %q", lost)
	}
	for _, r := range m.visible {
		if m.suspendedOn(r) != nil {
			t.Errorf("the settings' on row %s", r.Key)
		}
	}
	ready(m, "/w/one")
	if (*ran)[1] == first || len(m.nvims) != 2 {
		t.Errorf("t elsewhere: the settings' own %v, %d kept", (*ran)[1] == first, len(m.nvims))
	}
	*over = true
	edit()
	if (*ran)[2] != first || opened != "drop "+vimEscape(settings.File()) || m.nvimUp || len(m.nvims) != 1 {
		t.Errorf("back: the same %v, on %q, up %v, %d kept", (*ran)[2] == first, opened, m.nvimUp, len(m.nvims))
	}
	edit()
	if (*ran)[3] == first {
		t.Error("over, run again")
	}
}

func missing(file string) bool {
	_, err := os.Stat(file)
	return err != nil
}

// Not saved, c brings the text back: :q keeps it, :wq saves it as it is.
// Changed by someone meanwhile: theirs beside it.
func TestDescribeKept(t *testing.T) {
	m, s := demoOn(t, "pr:acme/api#4127", tabMain)
	m.View()
	d := m.details["pr:acme/api#4127"]
	d.static = true
	title := detailRow(m.selected()).Title
	var seen string
	const mine = "An hour of writing"
	s.replies["github_edit_pr"] = "!timed out"
	neovimWrites(m, title+"\n\n"+mine+"\n", &seen)
	press(m, "c")
	if d.Description == mine || !strings.Contains(s.last(s.failed), "c again: back to it") {
		t.Fatalf("shown %q, told %q", d.Description, s.last(s.failed))
	}
	delete(s.replies, "github_edit_pr")
	neovimWrites(m, "", &seen)
	calls := s.times("github_edit_pr")
	press(m, "c")
	if !strings.Contains(seen, mine) || s.times("github_edit_pr") != calls || len(m.undescribed) != 1 {
		t.Fatalf(":q: given %q, called %q, %d kept", seen, s.called, len(m.undescribed))
	}
	d.Description = "Theirs"
	var files []string
	m.exec = func(c *exec.Cmd, done tea.ExecCallback) tea.Cmd {
		files = c.Args[1:]
		for i, f := range files[1:] {
			data, _ := os.ReadFile(f)
			if want := []string{mine, "Theirs"}[i]; !strings.Contains(string(data), want) {
				t.Errorf("%s: %q, want %q", f, data, want)
			}
		}
		data, _ := os.ReadFile(files[1])
		_ = os.WriteFile(files[1], data, 0o600) // :wq, unchanged
		return func() tea.Msg { return done(nil) }
	}
	press(m, "c")
	if len(files) != 3 || files[0] != "-d" || !missing(files[1]) || !missing(files[2]) {
		t.Fatalf("not compared, or left there: %q", files)
	}
	if d.Description != mine || len(m.undescribed) != 0 || !strings.HasSuffix(s.lastOf("github_edit_pr"), mine+" Theirs") {
		t.Errorf("not saved: %q, %q, %d kept", d.Description, s.lastOf("github_edit_pr"), len(m.undescribed))
	}
	neovimWrites(m, "\n", &seen)
	press(m, "c")
	if len(m.undescribed) != 0 {
		t.Error("emptied: kept")
	}
}
