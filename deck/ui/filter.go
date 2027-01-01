package ui

import (
	"slices"
	"strings"
)

// terms: a filter as typed, for the rows (ctrl+f) and the pickers: each word
// anywhere in the text, or as fzf has them: ^word starts one of its fields
// (a line each), word$ ends one, !word is in none of them.
type terms struct{ with, without []string } // lowered, an anchor as its line's end

func ParseTerms(typed string) (t terms) {
	for _, word := range strings.Fields(strings.ToLower(typed)) {
		word, not := strings.CutPrefix(word, "!")
		word, start := strings.CutPrefix(word, "^")
		word, end := strings.CutSuffix(word, "$")
		switch {
		case word == "": // its word still to come
			continue
		case start:
			word = "\n" + word
		}
		if end {
			word += "\n"
		}
		if not {
			t.without = append(t.without, word)
		} else {
			t.with = append(t.with, word)
		}
	}
	return t
}

// Match: text: lowered, a field a line
func (t terms) Match(text string) bool {
	text = "\n" + text + "\n"
	return !slices.ContainsFunc(t.with, func(word string) bool { return !strings.Contains(text, word) }) &&
		!slices.ContainsFunc(t.without, func(word string) bool { return strings.Contains(text, word) })
}

// Lit: the words to light where they match
func (t terms) Lit() []string {
	var words []string
	for _, word := range t.with {
		words = append(words, strings.Trim(word, "\n"))
	}
	return words
}
