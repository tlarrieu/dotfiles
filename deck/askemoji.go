package main

import (
	"deck/theme"
	"deck/ui"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
)

// emojiAt: ok false unless two characters are typed after a : starting a
// word (not a time's, 10:30).
func (a *ask) emojiAt() (q, at string, ok bool) {
	return a.wordAt(':', ui.EmojiRune, 2)
}

// emojiPicks: none outside a comment's prompt, or once its list is closed
// with esc.
func (a *ask) emojiPicks() []ui.Emoji {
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
	found := ui.EmojiMatching(q)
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

func (a *ask) emojiWrite(n int, e ui.Emoji) {
	for range n {
		a.input, _ = a.input.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	a.input.InsertString(e.Insert())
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
	for i > 0 && ui.EmojiRune(line[i-1]) {
		i--
	}
	if i == 0 || i == col-1 || line[i-1] != ':' || i >= 2 && !unicode.IsSpace(line[i-2]) && !strings.ContainsRune("([{\"'", line[i-2]) {
		return
	}
	if e, ok := ui.EmojiNamed(string(line[i : col-1])); ok {
		a.emojiWrite(col-i+1, e)
	}
}

func (a *ask) emojiLines(found []ui.Emoji, width int) []string {
	out := []string{""}
	for i, e := range found {
		name := ":" + e.Name + ":"
		if i == a.emojiSel {
			name = theme.Accent.Render(name)
		}
		line := ui.Pad(e.Insert(), 2) + "  " + name
		if i == a.emojiSel {
			line = ui.Shade(line, width, theme.CursorRow)
		}
		out = append(out, line)
	}
	return out
}
