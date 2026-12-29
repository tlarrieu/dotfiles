package main

import (
	"bufio"
	"cmp"
	_ "embed"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
)

// GitHub's emoji shortcodes. Light skin tone where it takes one (:+1:
// being toneless).

// emoji: one of GitHub's (light: its light skin tone variant, "" none)
type emoji struct{ name, glyph, light string }

func (e emoji) insert() string { return cmp.Or(e.light, e.glyph) }

// emojiTSV: a line each: name, emoji, light skin tone variant (-: none).
//
//go:embed emoji.tsv
var emojiTSV string

var emojiData struct {
	once  sync.Once
	list  []emoji
	named map[string]emoji
}

func emojis() ([]emoji, map[string]emoji) {
	emojiData.once.Do(func() {
		emojiData.named = map[string]emoji{}
		lines := bufio.NewScanner(strings.NewReader(emojiTSV))
		for lines.Scan() {
			fields := strings.Split(lines.Text(), "\t")
			if len(fields) != 3 {
				continue
			}
			e := emoji{fields[0], fields[1], fields[2]}
			if e.light == "-" {
				e.light = ""
			}
			emojiData.list = append(emojiData.list, e)
			emojiData.named[e.name] = e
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

// narrowed: a frame, those kitty draws on two cells as their base alone (3,
// ✌ as text), on one for both: a line ending past the terminal's edge wraps,
// and scrolls all the others
func narrowed(frame string) string {
	if !slices.ContainsFunc(wideMarks, func(s string) bool { return strings.Contains(frame, s) }) {
		return frame
	}
	return wideEmoji.ReplaceAllStringFunc(frame, func(s string) string {
		if w(s) != 1 {
			return s
		}
		base, _ := utf8.DecodeRuneInString(s)
		if base < utf8.RuneSelf {
			return string(base)
		}
		return string(base) + "\ufe0e"
	})
}

func emojiRune(r rune) bool {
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
		if !emojiRune(r) {
			return "", 0
		}
	}
	if 2+end < len(s) && isWordByte(s[2+end]) {
		return "", 0
	}
	e, ok := emojiNamed(name)
	if !ok {
		return "", 0
	}
	return e.glyph, 2 + end
}

func emojiNamed(name string) (emoji, bool) {
	_, named := emojis()
	e, ok := named[name]
	return e, ok
}

func emojiMatching(q string) []emoji {
	list, _ := emojis()
	type hit struct {
		e     emoji
		score int
	}
	var hits []hit
	for _, e := range list {
		score := -1
		switch {
		case strings.HasPrefix(e.name, q):
			score = 0
		case wordPrefix(e.name, q):
			score = 1
		case strings.Contains(e.name, q):
			score = 2
		}
		if score >= 0 {
			hits = append(hits, hit{e, score})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int {
		return cmp.Or(a.score-b.score, len(a.e.name)-len(b.e.name), strings.Compare(a.e.name, b.e.name))
	})
	out := make([]emoji, len(hits))
	for i, h := range hits {
		out[i] = h.e
	}
	return out
}

// emojiAt: ok false unless two characters are typed after a : starting a
// word (not a time's, 10:30).
func (a *ask) emojiAt() (q, at string, ok bool) {
	return a.wordAt(':', emojiRune, 2)
}

// emojiPicks: none outside a comment's prompt, or once its list is closed
// with esc.
func (a *ask) emojiPicks() []emoji {
	if a.people == nil {
		return nil
	}
	q, at, ok := a.emojiAt()
	if !ok || at != a.emojiShut { // left, or gone: forget the one esc closed
		a.emojiShut = ""
	}
	if !ok || at == a.emojiShut {
		return nil
	}
	if at+q != a.emojiQ {
		a.emojiQ, a.emojiSel = at+q, 0
	}
	found := emojiMatching(q)
	found = found[:min(len(found), mentionsShown)]
	a.emojiSel = min(a.emojiSel, max(len(found)-1, 0))
	return found
}

// emojiKey: moves, picks or closes the open list; false: msg not handled.
func (a *ask) emojiKey(msg tea.KeyMsg) bool {
	found := a.emojiPicks()
	if len(found) == 0 {
		return false
	}
	switch msg.String() {
	case "ctrl+n", "down":
		a.emojiSel = min(a.emojiSel+1, len(found)-1)
	case "ctrl+p", "up":
		a.emojiSel = max(a.emojiSel-1, 0)
	case "tab", "enter": // enter: picks, never sends while listed
		q, _, _ := a.emojiAt()
		a.emojiWrite(len([]rune(q))+1, found[a.emojiSel])
	case "esc":
		_, a.emojiShut, _ = a.emojiAt()
	default:
		return false
	}
	return true
}

func (a *ask) emojiWrite(n int, e emoji) {
	for range n {
		a.input, _ = a.input.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	a.input.InsertString(e.insert())
	a.fit()
}

// emojiClosed: a :name: just typed whole becomes its emoji, in a comment's
// prompt.
func (a *ask) emojiClosed() {
	if a.people == nil {
		return
	}
	line, col := a.cursorLine()
	if col < 3 || line[col-1] != ':' {
		return
	}
	i := col - 1
	for i > 0 && emojiRune(line[i-1]) {
		i--
	}
	if i == 0 || i == col-1 || line[i-1] != ':' || i >= 2 && !unicode.IsSpace(line[i-2]) && !strings.ContainsRune("([{\"'", line[i-2]) {
		return
	}
	if e, ok := emojiNamed(string(line[i : col-1])); ok {
		a.emojiWrite(col-i+1, e)
	}
}

func (a *ask) emojiLines(found []emoji, width int) []string {
	out := []string{""}
	for i, e := range found {
		name := ":" + e.name + ":"
		if i == a.emojiSel {
			name = accent.Render(name)
		}
		line := pad(e.insert(), 2) + "  " + name
		if i == a.emojiSel {
			line = shade(line, width, cursorRow)
		}
		out = append(out, line)
	}
	return out
}
