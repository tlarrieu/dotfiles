package main

import (
	"cmp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What the filter (é) kept rows for, shown in them: each of its words,
// wherever a row's line shows it (any case), on the band's color (see
// palette's match), as it's typed

// lit: a row's line, what the filter matched in it shown (selected: on
// the cursor's shade)
func (m *model) lit(line string, selected bool) string {
	under := ""
	if selected {
		under = sgrOf(cursorRow)
	}
	return highlight(line, m.filterWords(), under)
}

// filterWords: the filter's words, lowered (none: no filter)
func (m *model) filterWords() []string { return strings.Fields(lower(m.filter.Value())) }

// matched: which of text's runes the words show (any case), each word's
// every occurrence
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

// highlight: line (styled), the words shown in it on match's background;
// after each, the background back to under (its row's: the cursor's
// shade, "" the terminal's)
func highlight(line string, words []string, under string) string {
	if len(words) == 0 {
		return line
	}
	on := sgrOf(match)
	if on == "" {
		on = "\x1b[7m" // (no theme: reversed)
	}
	off := cmp.Or(under, "\x1b[49m")
	if on == "\x1b[7m" {
		off = "\x1b[27m"
	}
	// The line's runes shown, and where each sits in it: escapes apart
	var text []rune
	var at []int
	for i := 0; i < len(line); {
		if n := escapeLen(line[i:]); n > 0 {
			i += n
			continue
		}
		r, size := utf8.DecodeRuneInString(line[i:])
		text, at = append(text, r), append(at, i)
		i += size
	}
	marks := matched(text, words)
	var b strings.Builder
	k, lit, styled := 0, false, false // (styled: a style set since the match's, over it)
	for i := 0; i < len(line); {
		if n := escapeLen(line[i:]); n > 0 {
			b.WriteString(line[i : i+n])
			styled = styled || strings.HasSuffix(line[i:i+n], "m")
			i += n
			continue
		}
		if k < len(marks) && at[k] == i {
			switch {
			case marks[k] && (!lit || styled):
				b.WriteString(on)
			case !marks[k] && lit:
				b.WriteString(off)
			}
			lit, styled = marks[k], false
			k++
		}
		_, size := utf8.DecodeRuneInString(line[i:])
		b.WriteString(line[i : i+size])
		i += size
	}
	if lit {
		b.WriteString(off)
	}
	return b.String()
}

// escapeLen: the length of the escape sequence s starts with (CSI, OSC),
// 0 for none
func escapeLen(s string) int {
	if len(s) < 2 || s[0] != '\x1b' {
		return 0
	}
	switch s[1] {
	case '[': // CSI: parameters, then a final byte @ to ~
		for j := 2; j < len(s); j++ {
			if s[j] >= 0x40 && s[j] <= 0x7e {
				return j + 1
			}
		}
	case ']', '_': // OSC, APC: up to BEL or ST
		for j := 2; j < len(s); j++ {
			if s[j] == '\a' {
				return j + 1
			}
			if s[j] == '\x1b' && j+1 < len(s) && s[j+1] == '\\' {
				return j + 2
			}
		}
	}
	return len(s) // (cut short: the rest of it)
}

// sgrOf: the escape a style sets (its prefix, before what it renders), ""
// none (no colors)
func sgrOf(style interface{ Render(...string) string }) string {
	on := style.Render(" ")
	if i := strings.Index(on, " "); i > 0 {
		return on[:i]
	}
	return ""
}

// slide: title, its match in sight in room cells: past what cut keeps,
// from a little before its first match on ("…" before it), else as is
func slide(title string, words []string, room int) string {
	if len(words) == 0 || w(title) <= room {
		return title
	}
	text := []rune(title)
	marks := matched(text, words)
	first := -1
	for i, ok := range marks {
		if ok {
			first = i
			break
		}
	}
	if first < 0 || w(string(text[:first+1])) < room-1 { // (none, or in sight already)
		return title
	}
	from := max(first-room/3, 0)
	return "…" + string(text[from:])
}
