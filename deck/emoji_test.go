package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// :name: is shown as GitHub shows it, with no skin tone added, outside code,
// words and times. Unknown names stay as typed.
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

// :word lists the names it starts; a whole :name: becomes its emoji,
// light-toned
func TestEmojiTyped(t *testing.T) {
	m, _ := demoOn(t, "pr:acme/api#4127", tabActivity)
	m.View()
	press(m, "C")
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
	press(m, "enter") // picks, as tab: never sends while listed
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

// Emoji lipgloss counts a cell and kitty draws on two: their base alone on
// screen, none past the edge; whole in what's sent
func TestEmojiNarrowed(t *testing.T) {
	list, _ := emojis()
	changed := 0
	for _, e := range list {
		for _, g := range []string{e.glyph, e.light} {
			got := narrowed("a" + g + "b")
			if g == "" || got == "a"+g+"b" {
				if strings.ContainsRune(g, '\u20e3') || g != "" && w(g) != 2 && strings.ContainsAny(g, "\ufe0f🏻") {
					t.Errorf("%s: %q as it is, %d wide", e.name, g, w(g))
				}
				continue
			}
			if changed++; w(got) != 3 || narrowed(got) != got || strings.ContainsAny(got, "\ufe0f\u20e3🏻") {
				t.Errorf("%s: %q", e.name, got)
			}
		}
	}
	if changed != 31 {
		t.Errorf("%d changed", changed)
	}
	if got := narrowed("✌ ✌️ 1️⃣"); got != "✌\ufe0e ✌️ 1" {
		t.Errorf("bare: %q", got)
	}
	if got := narrowed("👍🏻 ❤️ 🤔 👨🏻‍💻 3 #1"); got != "👍🏻 ❤️ 🤔 👨🏻‍💻 3 #1" {
		t.Errorf("the others: %q", got)
	}

	m, _ := demoOn(t, "pr:acme/api#4127", tabActivity)
	m.View()
	press(m, "C")
	typed(m, ":th")
	if v := m.View(); !strings.Contains(v, ":three:") || strings.ContainsRune(v, '\u20e3') {
		t.Errorf("listed:\n%s", ansi.Strip(v))
	}
	typed(m, "ree:")
	if v := m.ask.input.Value(); v != "3️⃣" {
		t.Errorf("written: %q", v)
	}
}

// A prompt's box is centered, the room its lists keep under it counted in:
// as many blank lines over it as under, when nothing is listed.
func TestAskCentered(t *testing.T) {
	m, _ := demoOn(t, "pr:acme/api#4127", tabActivity)
	m.View()
	press(m, "C")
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
