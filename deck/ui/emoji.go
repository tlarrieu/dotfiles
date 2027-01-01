package ui

import (
	"bufio"
	"cmp"
	_ "embed"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// GitHub's emoji shortcodes. Light skin tone where it takes one (:+1:
// being toneless).

// Emoji: one of GitHub's (light: its light skin tone variant, "" none)
type Emoji struct{ Name, Glyph, Light string }

func (e Emoji) Insert() string { return cmp.Or(e.Light, e.Glyph) }

// emojiTSV: a line each: name, emoji, light skin tone variant (-: none).
//
//go:embed emoji.tsv
var emojiTSV string

var emojiData struct {
	once  sync.Once
	list  []Emoji
	named map[string]Emoji
}

func Emojis() ([]Emoji, map[string]Emoji) {
	emojiData.once.Do(func() {
		emojiData.named = map[string]Emoji{}
		lines := bufio.NewScanner(strings.NewReader(emojiTSV))
		for lines.Scan() {
			fields := strings.Split(lines.Text(), "\t")
			if len(fields) != 3 {
				continue
			}
			e := Emoji{fields[0], fields[1], fields[2]}
			if e.Light == "-" {
				e.Light = ""
			}
			emojiData.list = append(emojiData.list, e)
			emojiData.named[e.Name] = e
		}
	})
	return emojiData.list, emojiData.named
}

// keycaps (3️⃣), and the emoji lipgloss counts a cell, toned or not (✌🏻)
var wideEmoji = regexp.MustCompile(`[0-9#*]\x{FE0F}\x{20E3}?|` +
	`[\x{261D}\x{26F9}\x{270C}\x{270D}\x{1F3CB}\x{1F3CC}\x{1F574}\x{1F575}\x{1F590}][\x{FE0E}\x{FE0F}]?[\x{1F3FB}-\x{1F3FF}]?\x{FE0F}?(?:\x{200D}[\x{203C}-\x{1FAFF}]\x{FE0F}?)*`)

// wideMarks: one is in all that wideEmoji matches: looking for them first
// spares the regexp, slow over a whole frame
var wideMarks = []string{"\ufe0f", "\u261d", "\u26f9", "\u270c", "\u270d", "\U0001f3cb", "\U0001f3cc", "\U0001f574", "\U0001f575", "\U0001f590"}

// Narrowed: a frame, those kitty draws on two cells as their base alone (3,
// ✌ as text), on one for both: a line ending past the terminal's edge wraps,
// and scrolls all the others
func Narrowed(frame string) string {
	if !slices.ContainsFunc(wideMarks, func(s string) bool { return strings.Contains(frame, s) }) {
		return frame
	}
	return wideEmoji.ReplaceAllStringFunc(frame, func(s string) string {
		if Width(s) != 1 {
			return s
		}
		base, _ := utf8.DecodeRuneInString(s)
		if base < utf8.RuneSelf {
			return string(base)
		}
		return string(base) + "\ufe0e"
	})
}

func EmojiRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '+' || r == '-'
}

// emojiCode: the :name: s starts with, its length; 0: none. Not in a word,
// as GitHub takes them (10:30:45, a:b:c).
func emojiCode(s string, before byte) (string, int) {
	if len(s) < 3 || s[0] != ':' || isWordByte(before) {
		return "", 0
	}
	end := strings.IndexByte(s[1:], ':')
	if end < 1 {
		return "", 0
	}
	name := s[1 : 1+end]
	for _, r := range name {
		if !EmojiRune(r) {
			return "", 0
		}
	}
	if 2+end < len(s) && isWordByte(s[2+end]) {
		return "", 0
	}
	e, ok := EmojiNamed(name)
	if !ok {
		return "", 0
	}
	return e.Glyph, 2 + end
}

func EmojiNamed(name string) (Emoji, bool) {
	_, named := Emojis()
	e, ok := named[name]
	return e, ok
}

func EmojiMatching(q string) []Emoji {
	list, _ := Emojis()
	type hit struct {
		e     Emoji
		score int
	}
	var hits []hit
	for _, e := range list {
		score := -1
		switch {
		case strings.HasPrefix(e.Name, q):
			score = 0
		case WordPrefix(e.Name, q):
			score = 1
		case strings.Contains(e.Name, q):
			score = 2
		}
		if score >= 0 {
			hits = append(hits, hit{e, score})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int {
		return cmp.Or(a.score-b.score, len(a.e.Name)-len(b.e.Name), strings.Compare(a.e.Name, b.e.Name))
	})
	out := make([]Emoji, len(hits))
	for i, h := range hits {
		out[i] = h.e
	}
	return out
}
