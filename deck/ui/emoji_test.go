package ui

import (
	"deck/theme"
	"strings"
	"testing"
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
		for _, sp := range mdInline(in, theme.Plain()) {
			got.WriteString(sp.Text)
		}
		if got.String() != want {
			t.Errorf("%q: %q, want %q", in, got.String(), want)
		}
	}
}
