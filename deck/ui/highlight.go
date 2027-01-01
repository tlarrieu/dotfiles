package ui

import (
	"deck/theme"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The filter's words (ctrl+f) lit in the rows, any case, as typed; on the
// band's color

func matched(text []rune, words []string) []bool {
	low := make([]rune, len(text))
	for i, r := range text {
		low[i] = unicode.ToLower(r)
	}
	marks := make([]bool, len(text))
	for _, w := range words {
		word := []rune(w)
		if len(word) == 0 {
			continue
		}
		for i := 0; i+len(word) <= len(low); i++ {
			if string(low[i:i+len(word)]) == w {
				for k := range word {
					marks[i+k] = true
				}
			}
		}
	}
	return marks
}

// Highlight: line (styled), with the words on match's background; after
// each, the background back to under (the row's: the cursor's shade, "" the
// terminal's)
func Highlight(line string, words []string, under string) string {
	if len(words) == 0 {
		return line
	}
	text := ShownRunes(line)
	marks := make([]Lighting, len(text))
	for i, ok := range matched(text, words) {
		if ok {
			marks[i] = litMatch
		}
	}
	return Light(line, marks, under)
}

// Lighting: how a rune is lit: the filter's match, the search's, the one I'm
// on (as nvim's Search, CurSearch)
type Lighting uint8

const (
	litMatch Lighting = iota + 1
	LitFound
	LitHere
	LitPicked // selected, to copy
)

func ShownRunes(line string) (text []rune) {
	for i := 0; i < len(line); {
		if n := EscapeLen(line[i:]); n > 0 {
			i += n
			continue
		}
		r, size := utf8.DecodeRuneInString(line[i:])
		text = append(text, r)
		i += size
	}
	return text
}

// lightings: the filter's, its background alone; the search's, its text's
// color too; the selection's, its background. No theme: reversed, the one I'm on underlined
func lightings() [LitPicked + 1]string {
	on := [...]string{litMatch: SGR(theme.Match), LitFound: SGR(theme.Found), LitHere: SGR(theme.FoundHere), LitPicked: SGR(theme.Copying)}
	for l, bare := range [...]string{litMatch: "\x1b[7m", LitFound: "\x1b[7m", LitHere: "\x1b[7;4m", LitPicked: "\x1b[7m"} {
		if l > 0 && on[l] == "" {
			on[l] = bare
		} else if l := Lighting(l); l == LitFound || l == LitHere {
			on[l] = "\x1b[22m" + on[l]
		}
	}
	return on
}

// Light: after the lit runes, its styles back as they were, over under (the
// row's background)
func Light(line string, marks []Lighting, under string) string {
	on := lightings()
	var b strings.Builder
	styles := ""
	k, lit, styled := 0, Lighting(0), false
	douse := func() {
		if lit != 0 {
			b.WriteString("\x1b[0m" + under + styles)
		}
	}
	for i := 0; i < len(line); {
		if n := EscapeLen(line[i:]); n > 0 {
			seq := line[i : i+n]
			b.WriteString(seq)
			if strings.HasPrefix(seq, "\x1b[") && strings.HasSuffix(seq, "m") {
				styled = true
				switch first, rest, _ := strings.Cut(seq[2:len(seq)-1], ";"); first {
				case "", "0":
					if styles = ""; rest != "" {
						styles = "\x1b[" + rest + "m"
					}
				default:
					styles += seq
				}
			}
			i += n
			continue
		}
		if k < len(marks) {
			if now := marks[k]; now != lit || now != 0 && styled {
				if now != lit {
					douse()
				}
				if now != 0 {
					b.WriteString(on[now])
				}
				lit = now
			}
			styled = false
			k++
		}
		_, size := utf8.DecodeRuneInString(line[i:])
		b.WriteString(line[i : i+size])
		i += size
	}
	douse()
	return b.String()
}

// EscapeLen: the length of the escape sequence s starts with; 0 for none
func EscapeLen(s string) int {
	if len(s) < 2 || s[0] != '\x1b' {
		return 0
	}
	switch s[1] {
	case '[':
		for j := 2; j < len(s); j++ {
			if s[j] >= 0x40 && s[j] <= 0x7e {
				return j + 1
			}
		}
	case ']', '_':
		for j := 2; j < len(s); j++ {
			if s[j] == '\a' {
				return j + 1
			}
			if s[j] == '\x1b' && j+1 < len(s) && s[j+1] == '\\' {
				return j + 2
			}
		}
	}
	return len(s)
}

// Slide: title cut to room cells from a little before its first match ("…"
// before it), so the match stays in sight
func Slide(title string, words []string, room int) string {
	if len(words) == 0 || Width(title) <= room {
		return title
	}
	text := []rune(title)
	marks := matched(text, words)
	first := slices.Index(marks, true)
	if first < 0 || Width(string(text[:first+1])) < room-1 {
		return title
	}
	from := max(first-room/3, 0)
	return "…" + string(text[from:])
}
