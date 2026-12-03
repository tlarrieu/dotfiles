package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// fakeImageClipboard: an xclip first in PATH, its clipboard holding a PNG;
// images saved in a temporary directory
func fakeImageClipboard(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	script := `#!/bin/sh
case "$*" in
  *TARGETS*) printf 'TARGETS\nimage/png\n' ;;
  *image/png*) printf 'PNGDATA' ;;
  *) printf 'text' ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "xclip"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TMPDIR", t.TempDir())
	imageSettle = 0
}

func pasteKey(m *model) {
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlV})
	drain(m, cmd)
}

// To an agent at work: the text pasted around each image, given as pasting
// one does (agent_paste_image), then Enter
func TestPasteImageLive(t *testing.T) {
	fakeImageClipboard(t)
	m, s := demoModel(t)
	pick(t, m, "api") // its agent
	press(m, "s")
	typed(m, "look at ")
	pasteKey(m)
	typed(m, " please")
	if got := m.ask.input.Value(); got != "look at [Image #1] please" {
		t.Fatalf("prompt %q", got)
	}
	path := m.ask.images[0]
	if data, err := os.ReadFile(path); err != nil || string(data) != "PNGDATA" {
		t.Fatalf("image not saved: %q %v", data, err)
	}
	if !strings.HasPrefix(path, imagesDir()) || !strings.HasSuffix(path, ".png") {
		t.Fatalf("saved at %s", path)
	}
	press(m, "enter")
	want := []string{"agent_paste 1 look at ", "agent_paste_image 1 " + path, "agent_send 1  please"}
	got := s.called[len(s.called)-3:]
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("called %q, want %q", got, want)
	}
}

// In a new agent's first prompt: "(image: <path>)"
func TestPasteImageFirstPrompt(t *testing.T) {
	fakeImageClipboard(t)
	m, s := demoModel(t)
	s.replies["pr_spawning_now"] = "!no"
	pick(t, m, "#4133")
	press(m, "s")
	pasteKey(m)
	typed(m, " fails on Safari")
	path := m.ask.images[0]
	press(m, "enter")
	if want := "agent-pr --prompt (image: " + path + ") fails on Safari fix acme/api 4133"; s.last(s.ran) != want {
		t.Fatalf("ran %q, want %q", s.last(s.ran), want)
	}
}

// Without images, the prompt goes as the command's argument
func TestFirstPromptNoImage(t *testing.T) {
	m, s := demoModel(t)
	s.replies["pr_spawning_now"] = "!no"
	pick(t, m, "#4133")
	press(m, "s")
	typed(m, "fails on Safari")
	press(m, "enter")
	if want := "agent-pr --prompt fails on Safari fix acme/api 4133"; s.last(s.ran) != want {
		t.Fatalf("ran %q, want %q", s.last(s.ran), want)
	}
}

// Images a day old go, as new ones come
func TestSweepImages(t *testing.T) {
	dir := t.TempDir()
	old, fresh := filepath.Join(dir, "old.png"), filepath.Join(dir, "fresh.png")
	for _, p := range []string{old, fresh} {
		os.WriteFile(p, []byte("x"), 0o600)
	}
	past := time.Now().Add(-imagesKept - time.Hour)
	os.Chtimes(old, past, past)
	sweepImages(dir)
	if _, err := os.Stat(old); err == nil {
		t.Error("old image kept")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error("fresh image gone")
	}
}
