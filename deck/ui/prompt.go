package ui

import (
	"deck/theme"
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Prompt: a text box to write in: several lines, images pasted in it, people
// mentioned (@) and emojis (:) listed as they're typed
type Prompt struct {
	Input textarea.Model
	BoxScroll
	Images []string // pasted, as [Image #n]

	People      func() []Person // who it can mention, asked once needed (nil: no list, emojis' neither)
	folks       []Person
	mentionSel  int
	mentionQ    string
	mentionShut string // the word its esc closed the list of

	EmojiSel          int
	emojiQ, emojiShut string
}

// NewInput: a text box as wide as it's set, as tall as its text (Fit)
func NewInput(placeholder string) textarea.Model {
	// (alt+enter: what kitty can send for shift+enter)
	in := textarea.New()
	in.SetPromptFunc(2, func(line int) string {
		if line == 0 {
			return "❯ "
		}
		return "  "
	})
	in.ShowLineNumbers = false
	in.Placeholder = placeholder
	in.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("alt+enter", "shift+enter"))
	in.KeyMap.WordForward = key.NewBinding(key.WithKeys("alt+right", "ctrl+right", "alt+f"))
	in.KeyMap.WordBackward = key.NewBinding(key.WithKeys("alt+left", "ctrl+left", "alt+b"))
	in.FocusedStyle.CursorLine = lipgloss.NewStyle()
	in.FocusedStyle.Prompt = theme.Plain()
	in.FocusedStyle.Placeholder, in.BlurredStyle.Placeholder = theme.Dim, theme.Dim
	in.Cursor.SetMode(cursor.CursorStatic)
	in.Cursor.Style = theme.Plain().Transform(MarkCursor)
	in.MaxHeight = 0 // as tall as its text
	in.SetWidth(80)
	in.SetHeight(1)
	return in
}

func (b *Prompt) StyleCursor() { StyleCursor(&b.Input) }

// StyleCursor: the cursor muted, as the placeholder's first letter.
func StyleCursor(in *textarea.Model) {
	in.Cursor.Style = theme.Plain().Transform(MarkCursor)
	if in.Value() == "" {
		in.Cursor.Style = theme.Dim.Transform(MarkCursor)
	}
}

// Glyph: in front of its text, in ❯'s place
func (b *Prompt) Glyph(glyph string) {
	b.Input.SetPromptFunc(3, func(line int) string { // the glyph spans two cells, plus a space
		if line == 0 {
			return glyph + "  "
		}
		return "   "
	})
}

func (b *Prompt) Update(msg tea.Msg) tea.Cmd {
	b.Input.SetHeight(AllRows)
	var cmd tea.Cmd
	b.Input, cmd = b.Input.Update(msg)
	b.Fit()
	return cmd
}

// Type: a key's, a whole :name: become its emoji
func (b *Prompt) Type(msg tea.KeyMsg) tea.Cmd {
	cmd := b.Update(msg)
	if msg.Type == tea.KeyRunes && strings.HasSuffix(string(msg.Runes), ":") {
		b.emojiClosed()
	}
	return cmd
}

// Lines: its text as shown; hint: dimmed, after it ("": none)
func (b *Prompt) Lines(hint string) []string {
	lines := b.BoxScroll.Shown(&b.Input)
	if hint == "" {
		return lines
	}
	wide, typed := Width(lines[0]), strings.TrimSuffix(b.Input.Value(), " ")+" "
	at := wide - b.Input.Width() + Width(typed)
	if at < wide {
		lines[0] = Pad(ansi.Truncate(lines[0], at, "")+theme.Dim.Render(Cut(hint, wide-at)), wide)
	}
	return lines
}

func (b *Prompt) Fit() { Fit(&b.Input) }

// Fit: as tall as its text
func Fit(in *textarea.Model) {
	room := max(in.Width(), 1)
	rows := 0
	for _, l := range strings.Split(in.Value(), "\n") {
		rows += wrappedRows(l, room)
	}
	in.SetHeight(max(rows, 1))
}

// wrappedRows: as the textarea wraps it. A line filling its last row takes one
// more, for the cursor.
func wrappedRows(line string, width int) int {
	rows, row, word, spaces := 1, 0, 0, 0
	for _, r := range line {
		if unicode.IsSpace(r) {
			spaces++
		} else {
			word += Width(string(r))
		}
		switch {
		case spaces > 0:
			if row+word+spaces > width {
				rows++
				row = 0
			}
			row, word, spaces = row+word+spaces, 0, 0
		case word > 0 && word+Width(string(r)) > width:
			if row > 0 {
				rows++
			}
			row, word = word, 0
		}
	}
	if row+word+spaces >= width {
		rows++
	}
	return rows
}

func (b *Prompt) AddImage(path string) {
	b.Images = append(b.Images, path)
	b.Input.InsertString(fmt.Sprintf("[Image #%d]", len(b.Images)))
	b.Fit()
}

// imagePath: the path of [Image #n]. "": none such.
func (b *Prompt) imagePath(ref string) string {
	m := ImageRef.FindStringSubmatch(ref)
	if m == nil {
		return ""
	}
	var n int
	fmt.Sscanf(m[1], "%d", &n)
	if n < 1 || n > len(b.Images) {
		return ""
	}
	return b.Images[n-1]
}

// Inline: the prompt with its images as "(image: <path>)", for a first
// prompt.
func (b *Prompt) Inline(text string) string {
	return ImageRef.ReplaceAllStringFunc(text, func(ref string) string {
		if p := b.imagePath(ref); p != "" {
			return "(image: " + p + ")"
		}
		return ref
	})
}

// Pieces: text cut at its images
func (b *Prompt) Pieces(text string) []Piece {
	var out []Piece
	at := 0
	for _, loc := range ImageRef.FindAllStringIndex(text, -1) {
		p := b.imagePath(text[loc[0]:loc[1]])
		if p == "" {
			continue
		}
		if at < loc[0] {
			out = append(out, Piece{Text: text[at:loc[0]]})
		}
		out = append(out, Piece{Text: p, Image: true})
		at = loc[1]
	}
	if at < len(text) {
		out = append(out, Piece{Text: text[at:]})
	}
	return out
}

// Piece: an image is its path
type Piece struct {
	Text  string
	Image bool
}
