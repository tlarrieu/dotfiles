package main

import (
	"bufio"
	"cmp"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"deck/source"
)

// GitHub's emoji shortcodes (lib/emoji.tsv, see emoji-gen): :name: in
// what's shown (comments, descriptions) as the emoji GitHub shows (see
// mdInline). In a comment's prompt (see openComment, openReply): : and two
// letters list the emojis matching what's typed after it, under the input
// (as @ the people to mention, see mention.go); tab writes the one picked,
// a :name: typed whole (its closing : typed) written as its emoji too.
// Either way: light-toned, when it takes a skin tone (GitHub's own,
// :+1:, being toneless)

// emoji: one of GitHub's (light: its light skin tone variant, "" none)
type emoji struct{ name, glyph, light string }

// insert: what's written for it, picked
func (e emoji) insert() string { return cmp.Or(e.light, e.glyph) }

// emojiPath: where the emojis are listed (tests: the repository's)
var emojiPath = func() string { return filepath.Join(source.Scripts(), "lib", "emoji.tsv") }

// emojiData: the emojis, read once needed (none: the file missing)
var emojiData struct {
	once  sync.Once
	list  []emoji
	named map[string]emoji
}

func emojis() ([]emoji, map[string]emoji) {
	emojiData.once.Do(func() {
		emojiData.named = map[string]emoji{}
		f, err := os.Open(emojiPath())
		if err != nil {
			return
		}
		defer f.Close()
		lines := bufio.NewScanner(f)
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

// emojiRune: whether r can be in a shortcode's name
func emojiRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '+' || r == '-'
}

// emojiCode: the :name: s starts with (its length; 0: none), as GitHub
// takes them: a known name, not in a word (10:30:45, a:b:c)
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

// emojiMatching: the emojis whose name q matches: those it starts first,
// then those a word of it starts (thumbs_up: up), then those holding it;
// the shortest names first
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
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.score != b.score {
			return a.score < b.score
		}
		if len(a.e.name) != len(b.e.name) {
			return len(a.e.name) < len(b.e.name)
		}
		return a.e.name < b.e.name
	})
	out := make([]emoji, len(hits))
	for i, h := range hits {
		out[i] = h.e
	}
	return out
}

// emojiAt: the :word the cursor ends, what's typed after its :, where that
// : is (as mentionAt tells); ok: one there, two characters typed at least,
// its : starting a word (not a time's, 10:30)
func (a *ask) emojiAt() (q, at string, ok bool) {
	lines := strings.Split(a.input.Value(), "\n")
	row := a.input.Line()
	if row >= len(lines) {
		return "", "", false
	}
	li := a.input.LineInfo()
	line := []rune(lines[row])
	col := min(li.StartColumn+li.ColumnOffset, len(line))
	i := col
	for i > 0 && emojiRune(line[i-1]) {
		i--
	}
	if col-i < 2 || i == 0 || line[i-1] != ':' || i >= 2 && !unicode.IsSpace(line[i-2]) && !strings.ContainsRune("([{\"'", line[i-2]) {
		return "", "", false
	}
	return string(line[i:col]), itoa(row) + ":" + itoa(i-1), true
}

// emojiPicks: those matching the :word the cursor ends, listed (none: not
// a comment's prompt, no such word, or its list closed, esc); the pick
// back on the first, the word changed
func (a *ask) emojiPicks() []emoji {
	if a.people == nil {
		return nil
	}
	q, at, ok := a.emojiAt()
	if !ok || at != a.emojiShut { // (left, or gone: the one esc closed forgotten, as mentions')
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

// emojiKey: msg, the list open: moving in it, picking, closing it; handled
// or not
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
	case "tab":
		q, _, _ := a.emojiAt()
		a.emojiWrite(len([]rune(q))+1, found[a.emojiSel])
	case "esc":
		_, a.emojiShut, _ = a.emojiAt()
	default:
		return false
	}
	return true
}

// emojiWrite: the n runes before the cursor, e instead
func (a *ask) emojiWrite(n int, e emoji) {
	for range n {
		a.input, _ = a.input.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	a.input.InsertString(e.insert())
	a.fit()
}

// emojiClosed: a :name: just typed whole (its closing :), its emoji
// instead (light-toned, see above); a comment's prompt only
func (a *ask) emojiClosed() {
	if a.people == nil {
		return
	}
	lines := strings.Split(a.input.Value(), "\n")
	row := a.input.Line()
	if row >= len(lines) {
		return
	}
	li := a.input.LineInfo()
	line := []rune(lines[row])
	col := min(li.StartColumn+li.ColumnOffset, len(line))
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

// emojiLines: the list under the input (as mentionLines'): each match, as
// it's written, its :name:, the one picked in the accent, its row shaded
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
