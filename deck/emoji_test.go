package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The repository's emojis (see emoji-gen), not the machine's
func init() { emojiPath = func() string { return "../scripts/lib/emoji.tsv" } }

// :name: shown as GitHub shows it (no tone added), outside code, words and
// times; unknown names as typed
func TestEmojiShown(t *testing.T) {
	for in, want := range map[string]string{
		"LGTM :+1: :tada:":        "LGTM 👍 🎉",
		"(:thumbsup:)":            "(👍)",
		"`:+1:` stays":            ":+1: stays",
		"at 10:30:45":             "at 10:30:45",
		"a:b:c":                   "a:b:c",
		":not_an_emoji: :heart:":  ":not_an_emoji: ❤️",
		"done :man_technologist:": "done 👨‍💻",
	} {
		var got strings.Builder
		for _, sp := range mdInline(in, plain()) {
			got.WriteString(sp.text)
		}
		if got.String() != want {
			t.Errorf("%q: %q, want %q", in, got.String(), want)
		}
	}
}

// In a comment's prompt: :word listed (the names it starts first), tab
// (enter) writes the one picked, light-toned; a :name: typed whole, its emoji;
// esc closes the list, the prompt open still
func TestEmojiTyped(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	press(m, "c", "ctrl+p") // (a new comment)
	typed(m, "Nice :thumbs")
	view := ansi.Strip(m.viewAsk(120, 40))
	if !strings.Contains(view, ":thumbsup:") || !strings.Contains(view, "👍🏻") {
		t.Fatalf("list:\n%s", view)
	}
	if found := m.ask.emojiPicks(); found[0].name != "thumbsdown" && found[0].name != "thumbsup" {
		t.Fatalf("not those it starts first: %+v", found)
	}
	for m.ask.emojiPicks()[m.ask.emojiSel].name != "thumbsup" {
		press(m, "ctrl+n")
	}
	press(m, "tab")
	if v := m.ask.input.Value(); v != "Nice 👍🏻" {
		t.Fatalf("written: %q", v)
	}
	typed(m, " :tada: :+1: at 10:30:")
	if v := m.ask.input.Value(); v != "Nice 👍🏻 🎉 👍🏻 at 10:30:" {
		t.Fatalf("typed whole: %q", v)
	}
	typed(m, " :roc")
	press(m, "enter") // (picks, as tab: never sends while listed)
	if m.ask == nil || !strings.HasPrefix(m.ask.input.Value(), "Nice 👍🏻 🎉 👍🏻 at 10:30: ") || strings.HasSuffix(m.ask.input.Value(), ":roc") {
		t.Fatalf("sent, or not written: %+v", m.ask)
	}
	typed(m, " :roc")
	press(m, "esc")
	if m.ask == nil || len(m.ask.emojiPicks()) != 0 {
		t.Fatal("esc: the prompt closed, or the list not")
	}
	typed(m, "k")
	if len(m.ask.emojiPicks()) != 0 {
		t.Error("closed, open again typing on")
	}
}

// A prompt's box centered, not the box and the room its lists keep under
// it: as many blank lines over it as under it, nothing listed
func TestAskCentered(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	press(m, "c", "ctrl+p") // (a new comment)
	lines := strings.Split(ansi.Strip(m.viewAsk(120, 40)), "\n")
	top, bottom := -1, -1
	for i, l := range lines {
		if strings.Contains(l, "╭") && top < 0 {
			top = i
		}
		if strings.Contains(l, "╰") {
			bottom = i
		}
	}
	if top < 0 || bottom < 0 {
		t.Fatalf("no box:\n%s", strings.Join(lines, "\n"))
	}
	if over, under := top, len(lines)-1-bottom; over != under || over < 3 {
		t.Fatalf("%d lines over the box, %d under:\n%s", over, under, strings.Join(lines, "\n"))
	}
}
