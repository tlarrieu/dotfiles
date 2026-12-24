package main

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// What the filter (ctrl+f) kept rows for, shown in them: each of its words,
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
	text, _ := shownRunes(line)
	marks := make([]lighting, len(text))
	for i, ok := range matched(text, words) {
		if ok {
			marks[i] = litMatch
		}
	}
	return light(line, marks, under)
}

// lighting: how a rune shown is lit: the filter's match, the search's, the
// search's I'm on (as my vim's Search, CurSearch: see palette's found)
type lighting uint8

const (
	litMatch lighting = iota + 1
	litFound
	litHere
)

// shownRunes: line's runes shown, escapes apart, and where each sits in it
func shownRunes(line string) (text []rune, at []int) {
	for i := 0; i < len(line); {
		if n := escapeLen(line[i:]); n > 0 {
			i += n
			continue
		}
		r, size := utf8.DecodeRuneInString(line[i:])
		text, at = append(text, r), append(at, i)
		i += size
	}
	return text, at
}

// lightings: what sets each lighting: the filter's its background alone;
// the search's its text's color too, none of it dimmed (nor bold). No
// theme: reversed, the one I'm on underlined
func lightings() [litHere + 1]string {
	on := [...]string{litMatch: sgrOf(match), litFound: sgrOf(found), litHere: sgrOf(foundHere)}
	for l, bare := range [...]string{litMatch: "\x1b[7m", litFound: "\x1b[7m", litHere: "\x1b[7;4m"} {
		if l > 0 && on[l] == "" {
			on[l] = bare
		} else if lighting(l) > litMatch {
			on[l] = "\x1b[22m" + on[l]
		}
	}
	return on
}

// light: line (styled), its runes shown lit as marks tell; after them, its
// styles back as they were, over under (its row's background)
func light(line string, marks []lighting, under string) string {
	on := lightings()
	var b strings.Builder
	styles := ""                            // (those its text is in, since the last reset)
	k, lit, styled := 0, lighting(0), false // (styled: a style set since the match's, over it)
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
				case "", "0": // (a reset: what it sets after alone)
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
