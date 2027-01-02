package ui

import (
	"cmp"
	"deck/glyphs"
	"deck/theme"
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Picker: filtered by what's typed, a space as any letter. enter picks;
// multi: tab toggles, enter takes those checked.
type Picker struct {
	About string // what it's about, for its app to close it once that's gone; "": nothing
	// List: the one its items are from, when it's read again behind. reopen
	// opens the picker on it once read.
	List   string
	Reopen func(lines []string)
	Title  string
	Items  []PickItem
	Multi  bool
	Filter textinput.Model
	Sel    int      // index into shown()
	was    []bool   // each item checked at first
	search []string // each item's label, note and find, lowered, a line each
	// Fixed as it filters, so that it stays put, centered.
	natural, body int
	OnDone        func(chosen []PickItem) tea.Cmd
	// Small: no filter; a digit picks its item at once.
	small bool
	g     bool      // small: a g typed, gg once another is
	Cal   *calendar // a day picked instead of an item; nil: none
	// Where it was drawn last, for the mouse. hits: the item each line shows
	// (-1: none).
	Top, Left, Wide int
	hits            []int
	from            int // moved only to keep the cursor in sight
}

// Outcome: what a key or a click came to. Closed: the picker's over, to let
// go of before Do, which may open another. Why: nothing picked, and why
type Outcome struct {
	Closed bool
	Why    string
	Do     func() tea.Cmd // nil: nothing
}

type PickItem struct {
	Label   string
	Glyph   string // styled, two cells wide
	Value   string // what it stands for (an id), else its label
	Dir     string // dimmed, in italics; cut first.
	Note    string
	Find    string // matched as typed too, not shown (a team's slug); a line each
	Group   string // its header; "" for none. A group's items stay together, at the first's place.
	Checked bool
	Rare    bool // shown only once something's typed (or checked)
	Risky   bool // red, under the cursor too
	Off     bool // not to pick now: dimmed; picking says why, and the picker stays open.
}

func NewPicker(title string, items []PickItem, multi bool, onDone func([]PickItem) tea.Cmd) *Picker {
	f := textinput.New()
	f.Prompt = ""
	f.Placeholder = "filter"
	f.Cursor.SetMode(cursor.CursorHide)
	f.Focus()
	was := make([]bool, len(items))
	for i, it := range items {
		was[i] = it.Checked
	}
	search := make([]string, len(items))
	for i, it := range items {
		search[i] = strings.ToLower(it.Label + "\n" + it.Note + "\n" + it.Find)
	}
	p := &Picker{Title: title, Items: items, Multi: multi, Filter: f, was: was, search: search, OnDone: onDone}
	p.size()
	return p
}

// FixedChoices: small, for fixed choices (a state, a verdict), not people or
// files. All in sight, the tenth without a digit
func (p *Picker) FixedChoices() *Picker {
	p.small = len(p.Items) <= PickerRows && !slices.ContainsFunc(p.Items, func(it PickItem) bool { return it.Rare })
	p.size()
	return p
}

// PickDigits: keys of a small picker: the digit, bépo's unshifted number
// row. At most 9, no 0 among the glyphs.
var PickDigits = []PickDigitKey{
	{"1", `"`, glyphs.Digits[0]},
	{"2", "«", glyphs.Digits[1]},
	{"3", "»", glyphs.Digits[2]},
	{"4", "(", glyphs.Digits[3]},
	{"5", ")", glyphs.Digits[4]},
	{"6", "@", glyphs.Digits[5]},
	{"7", "+", glyphs.Digits[6]},
	{"8", "-", glyphs.Digits[7]},
	{"9", "/", glyphs.Digits[8]},
}

type PickDigitKey struct{ Digit, Bepo, Glyph string }

// PickDigit: the digit k picks in a small picker; -1: none.
func PickDigit(k string) int {
	return slices.IndexFunc(PickDigits, func(d PickDigitKey) bool { return k == d.Digit || k == d.Bepo })
}

// PickNumber: before the k-th item (two cells wide: its space styled with it)
func PickNumber(k int) string {
	if k >= len(PickDigits) {
		return "  "
	}
	return theme.Dim.Render(PickDigits[k].Glyph + " ")
}

// PickMark: an item's hexagon; on: under the cursor
func PickMark(multi, checked, on bool) string {
	switch {
	case multi && checked:
		return theme.Accent.Render(glyphs.HexagonChecked + " ")
	case !multi && on:
		return theme.Accent.Render(glyphs.HexagonOn + " ")
	}
	return theme.Dim.Render(glyphs.Hexagon + " ")
}

// PickSeveral: tells a multi choice from a single one, which has none
func PickSeveral(style lipgloss.Style) string { return style.Bold(true).Render("pick several") }

// several: after a multi picker's title
func (p *Picker) several() string {
	if !p.Multi {
		return ""
	}
	return theme.Dim.Render(" · ") + PickSeveral(theme.BoxLit)
}

const pickerMax = 100

const PickerMin = 50

const PickerRows = 10

func (p *Picker) size() {
	n := max(Width(p.Title)+Width(p.several()), Width(PromptLead(glyphs.Telescope)+p.count(len(p.Items))+" "), Width("  Nothing matches"))
	var groups []string
	rare := 0
	for _, it := range p.Items {
		line := 2 + Width(it.Glyph) + Width(it.Label)
		if p.small {
			line += 3 // its number's glyph, two cells wide, and a space
		}
		if it.Dir != "" {
			line += 1 + Width(it.Dir)
		}
		if it.Note != "" {
			line += 2 + Width(it.Note)
		}
		n = max(n, line, Width(it.Group))
		if it.Group != "" && !slices.Contains(groups, it.Group) {
			groups = append(groups, it.Group)
		}
		if it.Rare {
			rare++
		}
	}
	rows := max(min(len(p.Items), PickerRows), 1) // "Nothing matches" takes a row.
	if g := len(groups); g > 0 {
		rows += 2*min(g, PickerRows) - 1 // a header each, a blank line between
	}
	if len(p.Items) > PickerRows {
		rows++
		n = max(n, Width(fmt.Sprintf("  %d more below", len(p.Items))))
	}
	if rare > 0 {
		rows++
		n = max(n, Width("  type to find "+Plural(rare, "other")))
	}
	p.natural, p.body = n, rows
}

// count: "n / all" in the bar; "" when all fit in PickerRows.
func (p *Picker) count(n int) string {
	if len(p.Items) <= PickerRows {
		return ""
	}
	return fmt.Sprintf(" %d / %d", n, len(p.Items))
}

// id: value, else label; finds the item again in a re-read list.
func (it PickItem) id() string { return cmp.Or(it.Value, it.Label) }

// Take: in old's place, its list read again: what was toggled, typed, and
// the item under its cursor kept
func (p *Picker) Take(old *Picker) {
	p.List, p.Reopen = old.List, old.Reopen
	toggled := map[string]bool{}
	for i, it := range old.Items {
		if it.Checked != old.was[i] {
			toggled[it.id()] = it.Checked
		}
	}
	for i := range p.Items {
		if checked, ok := toggled[p.Items[i].id()]; ok {
			p.Items[i].Checked = checked
		}
	}
	p.Filter.SetValue(old.Filter.Value())
	p.Filter.CursorEnd()
	if shown := old.Shown(); old.Sel < len(shown) {
		at := old.Items[shown[old.Sel]].id()
		for k, i := range p.Shown() {
			if p.Items[i].id() == at {
				p.Sel = k
			}
		}
	}
}

func (p *Picker) changed() bool {
	for i, it := range p.Items {
		if it.Checked != p.was[i] {
			return true
		}
	}
	return false
}

func (p *Picker) Shown() []int {
	typed := ParseTerms(p.Filter.Value())
	var groups []string
	checked, rest := map[string][]int{}, map[string][]int{}
	for i, it := range p.Items {
		g := it.Group
		if !slices.Contains(groups, g) {
			groups = append(groups, g)
		}
		switch {
		case !typed.Match(p.search[i]):
		case p.Multi && it.Checked:
			checked[g] = append(checked[g], i)
		case it.Rare && len(typed.with) == 0:
		default:
			rest[g] = append(rest[g], i)
		}
	}
	var out []int
	for _, g := range groups {
		out = append(append(out, checked[g]...), rest[g]...)
	}
	return out
}

func (p *Picker) rare() int {
	n := 0
	for _, it := range p.Items {
		if it.Rare && !(p.Multi && it.Checked) {
			n++
		}
	}
	return n
}

// Key: what a key does to it, for its app to follow (see Outcome)
func (p *Picker) Key(msg tea.KeyMsg) Outcome {
	if p.Cal != nil {
		return p.Cal.key(msg)
	}
	shown := p.Shown()
	g := p.g
	p.g = p.small && !g && msg.String() == "g"
	switch msg.String() {
	case "esc":
		return Outcome{Closed: true}
	case "down", "ctrl+n":
		p.Sel = min(p.Sel+1, max(len(shown)-1, 0))
		return Outcome{}
	case "up", "ctrl+p":
		p.Sel = max(p.Sel-1, 0)
		return Outcome{}
	case "j", "k", "q":
		if p.small {
			return p.Key(tea.KeyMsg{Type: map[string]tea.KeyType{"j": tea.KeyDown, "k": tea.KeyUp, "q": tea.KeyEsc}[msg.String()]})
		}
	case "g", "G": // gg: the first; G: the last
		if p.small {
			if msg.String() == "G" {
				p.Sel = max(len(shown)-1, 0)
			} else if g {
				p.Sel = 0
			}
			return Outcome{}
		}
	case "tab": // space types as any letter
		if p.Multi {
			if p.Sel < len(shown) {
				it := &p.Items[shown[p.Sel]]
				it.Checked = !it.Checked
			}
			return Outcome{}
		}

	case "enter":
		var chosen []PickItem
		if p.Multi {
			if !p.changed() {
				return Outcome{}
			}
			for _, it := range p.Items {
				if it.Checked {
					chosen = append(chosen, it)
				}
			}
		} else if p.Sel < len(shown) {
			if it := p.Items[shown[p.Sel]]; it.Off { // off: says why instead
				return Outcome{Why: it.Note}
			}
			chosen = []PickItem{p.Items[shown[p.Sel]]}
		} else {
			return Outcome{}
		}
		return Outcome{Closed: true, Do: func() tea.Cmd { return p.OnDone(chosen) }}
	}
	if p.small {
		if i := PickDigit(msg.String()); i >= 0 && i < len(shown) {
			p.Sel = i
			return p.pickHere()
		}
		return Outcome{}
	}
	var cmd tea.Cmd
	p.Filter, cmd = p.Filter.Update(msg)
	p.Sel = min(p.Sel, max(len(p.Shown())-1, 0))
	return Outcome{Do: func() tea.Cmd { return cmd }}
}

func (p *Picker) pickHere() Outcome {
	if p.Multi {
		return p.Key(tea.KeyMsg{Type: tea.KeyTab})
	}
	return p.Key(tea.KeyMsg{Type: tea.KeyEnter})
}

// View: a panel to draw over the app, width wide: as wide as its widest and
// as high as it opened
func (p *Picker) View(width int) string {
	if p.Cal != nil {
		return p.viewCalendar(width)
	}
	inner := max(min(max(p.natural, PickerMin), pickerMax, width-8), 1)
	shown := p.Shown()
	count := p.count(len(shown))
	t := theme.Bar
	bar := theme.Tones(t.Ink, t.Dark)
	lead := PromptLead(glyphs.Telescope)
	head := lead + TypedTerms(p.Filter.Value(), p.Filter.Position(), max(inner-Width(lead)-Width(count)-2, 1))
	if count != "" {
		head += strings.Repeat(" ", max(inner+1-Width(head)-Width(count), 0)) + count
	}
	several := p.several()
	title := Cut(p.Title, max(inner-Width(several), 1)) + several
	title = strings.Repeat(" ", (inner-Width(title))/2) + title
	lines := []string{head, "", title, ""}
	if p.small { // no filter: its line is the blank one
		lines = []string{"", title, ""}
	}
	top := len(lines)
	p.hits = p.hits[:0]
	hit := func(k int) {
		for len(p.hits) < len(lines)-1 {
			p.hits = append(p.hits, -1)
		}
		p.hits = append(p.hits, k)
	}
	if len(shown) == 0 {
		lines = append(lines, theme.Dim.Render("  Nothing matches “"+Cut(p.Filter.Value(), max(inner-20, 1))+"”"))
	}
	from := min(max(p.from, p.Sel-(PickerRows-1), 0), p.Sel)
	from = max(min(from, len(shown)-PickerRows), 0)
	p.from = from
	group := ""
	for k := from; k < min(len(shown), from+PickerRows); k++ {
		it := p.Items[shown[k]]
		if it.Group != "" && (k == from || it.Group != group) {
			if k > from {
				lines = append(lines, "")
			}
			lines = append(lines, theme.Dim.Bold(true).Render(it.Group))
		}
		group = it.Group
		head := PickMark(p.Multi, it.Checked, k == p.Sel)
		if p.small {
			head = PickNumber(k) + head
		}
		if it.Off {
			head += theme.Dim.Render(ansi.Strip(it.Glyph))
		} else {
			head += it.Glyph
		}
		// Cut: the directory first, then the note (10 cells kept at least),
		// so a wrap never leaves the glyph alone.
		note := ""
		if it.Note != "" {
			n := min(Width(it.Note), max(inner-Width(head)-Width(it.Label)-2, 10))
			note = "  " + theme.Dim.Render(Cut(it.Note, n))
		}
		dir := ""
		if room := inner - Width(head) - Width(it.Label) - Width(note) - 1; it.Dir != "" && room > 1 {
			dir = " " + theme.Dim.Italic(true).Render(Cut(it.Dir, room))
		}
		label := Cut(it.Label, max(inner-Width(head)-Width(note), 1))
		switch {
		case it.Off:
			label = theme.Dim.Render(label)
		case it.Risky:
			label = theme.Red.Render(label)
		case k == p.Sel:
			label = theme.Accent.Render(label)
		}
		line := head + label + dir + note
		if k == p.Sel || p.Multi && it.Checked {
			line = Shade(line, inner, theme.CursorRow)
		}
		lines = append(lines, line)
		hit(k)
	}
	if more := len(shown) - min(len(shown), from+PickerRows); more > 0 {
		lines = append(lines, theme.Dim.Render(fmt.Sprintf("  %d more below", more)))
	}
	if rare := p.rare(); rare > 0 && p.Filter.Value() == "" {
		lines = append(lines, theme.Dim.Render("  type to find "+Plural(rare, "other")))
	}
	for len(lines) < top+p.body { // its room kept, as it opened
		lines = append(lines, "")
	}
	if p.small {
		lines = append(lines, "")
	}
	for i, l := range lines[1:] {
		lines[i+1] = Shade(Pad(" "+l, inner+2), inner+2, theme.Prompt)
	}
	if p.small {
		lines[0] = Shade(strings.Repeat(" ", inner+2), inner+2, theme.Prompt)
		return strings.Join(lines, "\n")
	}
	lines[0] = Shade(Pad(lines[0], inner+2), inner+2, bar)
	p.hits = append([]int{-1, -1}, p.hits...)
	blank := Shade(strings.Repeat(" ", inner+2), inner+2, bar)
	return strings.Join(append([]string{blank, lines[0], blank}, lines[1:]...), "\n")
}

// PromptLead: a prompt's glyph, off its box's border, before what's typed
func PromptLead(glyph string) string { return "  " + glyph + "  " }

const TermsHint = "!not  ^start  end$"

// TypedTerms: TypedIn for a filter; empty, how to anchor or negate its words.
func TypedTerms(value string, at, room int) string {
	if value == "" && Width(TermsHint) < room {
		return TypedIn("", 0, room) + " " + theme.Dim.Render(TermsHint)
	}
	return TypedIn(value, at, room)
}

// TypedIn: too long, its end stays in sight.
func TypedIn(value string, at, room int) string {
	r := []rune(value)
	at = min(at, len(r))
	if Width(value) <= room {
		return string(r[:at]) + CursorMark + string(r[at:])
	}
	from := 0
	for from < at && Width(string(r[from:])) > room-1 {
		from++
	}
	lead := ""
	if from > 0 {
		lead = "…"
	}
	return lead + string(r[from:at]) + CursorMark + Cut(string(r[at:]), max(room-Width(lead)-Width(string(r[from:at])), 1))
}

// Mouse: a right click closes it, as esc. Clicks elsewhere do nothing.
func (p *Picker) Mouse(msg tea.MouseMsg) Outcome {
	if msg.Action != tea.MouseActionPress {
		return Outcome{}
	}
	switch msg.Button {
	case tea.MouseButtonWheelDown:
		return p.Key(tea.KeyMsg{Type: tea.KeyDown})
	case tea.MouseButtonWheelUp:
		return p.Key(tea.KeyMsg{Type: tea.KeyUp})
	case tea.MouseButtonRight:
		return p.Key(tea.KeyMsg{Type: tea.KeyEsc})
	case tea.MouseButtonLeft:
		line := msg.Y - p.Top
		if p.Cal != nil {
			return p.Cal.click(msg.X-p.Left, line)
		}
		if msg.X < p.Left || msg.X >= p.Left+p.Wide || line < 0 || line >= len(p.hits) || p.hits[line] < 0 {
			return Outcome{}
		}
		p.Sel = p.hits[line]
		return p.pickHere()
	}
	return Outcome{}
}
