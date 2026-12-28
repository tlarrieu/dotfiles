package main

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The filter's words (ctrl+f) lit in the rows, any case, as typed; on the
// band's color

// lit: selected: on the cursor's shade
func (m *model) lit(line string, selected bool) string {
	under := ""
	if selected {
		under = sgrOf(cursorRow)
	}
	return highlight(line, m.filterWords(), under)
}

func (m *model) filterWords() []string { return parseTerms(m.filter.Value()).lit() }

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

// highlight: line (styled), with the words on match's background; after
// each, the background back to under (the row's: the cursor's shade, "" the
// terminal's)
func highlight(line string, words []string, under string) string {
	if len(words) == 0 {
		return line
	}
	text := shownRunes(line)
	marks := make([]lighting, len(text))
	for i, ok := range matched(text, words) {
		if ok {
			marks[i] = litMatch
		}
	}
	return light(line, marks, under)
}

// lighting: how a rune is lit: the filter's match, the search's, the one I'm
// on (as nvim's Search, CurSearch)
type lighting uint8

const (
	litMatch lighting = iota + 1
	litFound
	litHere
	litPicked // selected, to copy
)

func shownRunes(line string) (text []rune) {
	for i := 0; i < len(line); {
		if n := escapeLen(line[i:]); n > 0 {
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
func lightings() [litPicked + 1]string {
	on := [...]string{litMatch: sgrOf(match), litFound: sgrOf(found), litHere: sgrOf(foundHere), litPicked: sgrOf(copying)}
	for l, bare := range [...]string{litMatch: "\x1b[7m", litFound: "\x1b[7m", litHere: "\x1b[7;4m", litPicked: "\x1b[7m"} {
		if l > 0 && on[l] == "" {
			on[l] = bare
		} else if l := lighting(l); l == litFound || l == litHere {
			on[l] = "\x1b[22m" + on[l]
		}
	}
	return on
}

// light: after the lit runes, its styles back as they were, over under (the
// row's background)
func light(line string, marks []lighting, under string) string {
	on := lightings()
	var b strings.Builder
	styles := ""
	k, lit, styled := 0, lighting(0), false
	douse := func() {
		if lit != 0 {
			b.WriteString("\x1b[0m" + under + styles)
		}
	}
	for i := 0; i < len(line); {
		if n := escapeLen(line[i:]); n > 0 {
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

// escapeLen: the length of the escape sequence s starts with; 0 for none
func escapeLen(s string) int {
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

// sgrOf: the escape a style sets; "" for none (no colors)
func sgrOf(style interface{ Render(...string) string }) string {
	on := style.Render(" ")
	if i := strings.Index(on, " "); i > 0 {
		return on[:i]
	}
	return ""
}

// slide: title cut to room cells from a little before its first match ("…"
// before it), so the match stays in sight
func slide(title string, words []string, room int) string {
	if len(words) == 0 || w(title) <= room {
		return title
	}
	text := []rune(title)
	marks := matched(text, words)
	first := slices.Index(marks, true)
	if first < 0 || w(string(text[:first+1])) < room-1 {
		return title
	}
	from := max(first-room/3, 0)
	return "…" + string(text[from:])
}
