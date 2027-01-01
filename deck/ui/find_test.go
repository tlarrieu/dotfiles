package ui

import (
	"deck/theme"
	"strings"
	"testing"
)

func searched(width int, lines ...string) []SearchLine {
	var out []SearchLine
	for _, l := range lines {
		out = append(out, NewSearchLine(l, width))
	}
	return out
}

// Smart case, matches across wrapped lines; a card's borders never match.
func TestFindAll(t *testing.T) {
	card := CardBox(Wrap("The quick brown fox jumps over the lazy dog, the end", 20, theme.Plain()), 24)
	short := CardBox([]string{"one quick", "brown bread"}, 40)
	word := CardBox(Wrap(strings.Repeat("x", 18)+"needle", 20, theme.Plain()), 24)
	for _, c := range []struct {
		name  string
		lines []string
		q     string
		want  int
	}{
		{"any case", card, "the", 3},
		{"its case, a capital in it", card, "The", 1},
		{"several words", card, "quick brown", 1},
		{"wrapped", card, "brown fox jumps over", 1},
		{"all of it", card, "The quick brown fox jumps over the lazy dog, the end", 1},
		{"two lines, not one wrapped", short, "quick brown", 0},
		{"a word cut", word, "needle", 1},
		{"a border", card, "│", 0},
		{"none over another", []string{"aaaa"}, "aa", 2},
		{"accents", []string{"L'ÉTÉ dernier"}, "été", 1},
		{"styled", []string{theme.Bold.Render("ne") + theme.Dim.Render("edle")}, "needle", 1},
		{"nothing", card, "zzz", 0},
		{"no query", card, "", 0},
	} {
		if got := FindAll(searched(24, c.lines...), c.q); len(got) != c.want {
			t.Errorf("%s: %d, not %d: %v\n%s", c.name, len(got), c.want, got, plainText(c.lines))
		}
	}
}
