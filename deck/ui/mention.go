package ui

import (
	"deck/theme"
	"sort"
	"strconv"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
)

// What a prompt lists as it's typed: the people an @word can mention, the
// emojis a :word names. esc closes the list, the prompt stays open.

// Person: Rank: the lowest listed first. Icon, Note: told of them, before and
// after
type Person struct {
	Handle string // what's typed after @
	Name   string
	Insert string // what's written once picked
	Rank   int
	Icon   string
	Note   string
}

// ListShown: as many at once
const ListShown = 8

// Matching: people q matches, any case, by rank
func Matching(people []Person, q string) []Person {
	q = strings.ToLower(q)
	type hit struct {
		p     Person
		score int
	}
	var hits []hit
	for _, p := range people {
		handle, name := strings.ToLower(p.Handle), strings.ToLower(p.Name)
		score := -1
		switch {
		case strings.HasPrefix(handle, q) || WordPrefix(name, q) || WordPrefix(handle, q):
			score = 0
		case strings.Contains(handle, q) || strings.Contains(name, q):
			score = 1
		}
		if score >= 0 {
			hits = append(hits, hit{p, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.p.Rank != b.p.Rank {
			return a.p.Rank < b.p.Rank
		}
		if a.score != b.score {
			return a.score < b.score
		}
		return strings.ToLower(a.p.Handle) < strings.ToLower(b.p.Handle)
	})
	out := make([]Person, len(hits))
	for i, h := range hits {
		out[i] = h.p
	}
	return out
}

// ListKey: a key while a list is open: moves in it, picks or closes it; false:
// not its own
func (b *Prompt) ListKey(msg tea.KeyMsg) bool { return b.mentionKey(msg) || b.emojiKey(msg) }

// List: the one open, width wide (nil: none)
func (b *Prompt) List(width int) []string {
	if found := b.Mentioned(); len(found) > 0 {
		return b.mentionLines(found, width)
	}
	return b.emojiLines(b.Emojis(), width)
}

func mentionRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '-' || r == '_'
}

// mentionAt: the @word the cursor ends, its position as "line:column" in
// runes. The @ must start a word: not an email's.
func (b *Prompt) mentionAt() (q, at string, ok bool) {
	return b.wordAt('@', mentionRune, 0)
}

func (b *Prompt) cursorLine() (line []rune, col int) {
	lines := strings.Split(b.Input.Value(), "\n")
	row := b.Input.Line()
	if row >= len(lines) {
		return nil, 0
	}
	li := b.Input.LineInfo()
	line = []rune(lines[row])
	return line, min(li.StartColumn+li.ColumnOffset, len(line))
}

// wordAt: the word the cursor ends, after sigil (@, :), as mentionAt. The
// sigil starts a word: after a space, an opening bracket or quote; not an
// email's @, a time's :.
func (b *Prompt) wordAt(sigil rune, part func(rune) bool, least int) (q, at string, ok bool) {
	line, col := b.cursorLine()
	i := col
	for i > 0 && part(line[i-1]) {
		i--
	}
	if col-i < least || i == 0 || line[i-1] != sigil || i >= 2 && !unicode.IsSpace(line[i-2]) && !strings.ContainsRune("([{\"'", line[i-2]) {
		return "", "", false
	}
	return string(line[i:col]), strconv.Itoa(b.Input.Line()) + ":" + strconv.Itoa(i-1), true
}

// Mentioned: people matching the @word the cursor ends. The pick goes back to
// the first when the word changes.
func (b *Prompt) Mentioned() []Person {
	if b.People == nil {
		return nil
	}
	q, at, ok := b.mentionAt()
	if !ok || at != b.mentionShut { // esc's word is forgotten once left or gone
		b.mentionShut = ""
	}
	if !ok || at == b.mentionShut {
		return nil
	}
	if len(b.folks) == 0 {
		b.folks = b.People()
	}
	if at+q != b.mentionQ {
		b.mentionQ, b.mentionSel = at+q, 0
	}
	found := Matching(b.folks, q)
	found = found[:min(len(found), ListShown)]
	b.mentionSel = min(b.mentionSel, max(len(found)-1, 0))
	return found
}

// mentionKey: keys with the list open: moving, picking, closing. Reports
// whether handled.
func (b *Prompt) mentionKey(msg tea.KeyMsg) bool {
	found := b.Mentioned()
	if len(found) == 0 {
		return false
	}
	switch msg.String() {
	case "ctrl+n", "down":
		b.mentionSel = min(b.mentionSel+1, len(found)-1)
	case "ctrl+p", "up":
		b.mentionSel = max(b.mentionSel-1, 0)
	case "tab", "enter": // enter picks, never sends, while listed
		b.mention(found[b.mentionSel])
	case "esc":
		_, b.mentionShut, _ = b.mentionAt()
	default:
		return false
	}
	return true
}

func (b *Prompt) mention(p Person) {
	q, _, _ := b.mentionAt()
	for range len([]rune(q)) + 1 {
		b.Input, _ = b.Input.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	b.Input.InsertString(p.Insert + " ")
	b.Fit()
}

func (b *Prompt) mentionLines(found []Person, width int) []string {
	longest := 0
	for _, p := range found {
		longest = max(longest, Width(p.Handle)+1)
	}
	var out []string
	for i, p := range found {
		handle := Pad("@"+p.Handle, longest)
		if i == b.mentionSel {
			handle = theme.Accent.Render(handle)
		}
		handle = theme.Dim.Render(p.Icon+" ") + handle
		about := p.Name
		if p.Note != "" {
			about = strings.TrimPrefix(about+" · "+p.Note, " · ")
		}
		line := handle + "  " + theme.Dim.Render(Cut(about, max(width-longest-4, 1)))
		if i == b.mentionSel {
			line = Shade(line, width, theme.CursorRow)
		}
		out = append(out, line)
	}
	return out
}

// emojiAt: ok false unless two characters are typed after a : starting a
// word (not a time's, 10:30).
func (b *Prompt) emojiAt() (q, at string, ok bool) {
	return b.wordAt(':', EmojiRune, 2)
}

// Emojis: those the :word the cursor ends names; none once their list is
// closed with esc
func (b *Prompt) Emojis() []Emoji {
	if b.People == nil {
		return nil
	}
	q, at, ok := b.emojiAt()
	if !ok || at != b.emojiShut { // left, or gone: forget the one esc closed
		b.emojiShut = ""
	}
	if !ok || at == b.emojiShut {
		return nil
	}
	if at+q != b.emojiQ {
		b.emojiQ, b.EmojiSel = at+q, 0
	}
	found := EmojiMatching(q)
	found = found[:min(len(found), ListShown)]
	b.EmojiSel = min(b.EmojiSel, max(len(found)-1, 0))
	return found
}

// emojiKey: moves, picks or closes the open list; false: msg not handled.
func (b *Prompt) emojiKey(msg tea.KeyMsg) bool {
	found := b.Emojis()
	if len(found) == 0 {
		return false
	}
	switch msg.String() {
	case "ctrl+n", "down":
		b.EmojiSel = min(b.EmojiSel+1, len(found)-1)
	case "ctrl+p", "up":
		b.EmojiSel = max(b.EmojiSel-1, 0)
	case "tab", "enter": // enter: picks, never sends while listed
		q, _, _ := b.emojiAt()
		b.emojiWrite(len([]rune(q))+1, found[b.EmojiSel])
	case "esc":
		_, b.emojiShut, _ = b.emojiAt()
	default:
		return false
	}
	return true
}

func (b *Prompt) emojiWrite(n int, e Emoji) {
	for range n {
		b.Input, _ = b.Input.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	b.Input.InsertString(e.Insert())
	b.Fit()
}

// emojiClosed: a :name: just typed whole becomes its emoji
func (b *Prompt) emojiClosed() {
	if b.People == nil {
		return
	}
	line, col := b.cursorLine()
	if col < 3 || line[col-1] != ':' {
		return
	}
	i := col - 1
	for i > 0 && EmojiRune(line[i-1]) {
		i--
	}
	if i == 0 || i == col-1 || line[i-1] != ':' || i >= 2 && !unicode.IsSpace(line[i-2]) && !strings.ContainsRune("([{\"'", line[i-2]) {
		return
	}
	if e, ok := EmojiNamed(string(line[i : col-1])); ok {
		b.emojiWrite(col-i+1, e)
	}
}

func (b *Prompt) emojiLines(found []Emoji, width int) []string {
	var out []string
	for i, e := range found {
		name := ":" + e.Name + ":"
		if i == b.EmojiSel {
			name = theme.Accent.Render(name)
		}
		line := Pad(e.Insert(), 2) + "  " + name
		if i == b.EmojiSel {
			line = Shade(line, width, theme.CursorRow)
		}
		out = append(out, line)
	}
	return out
}
