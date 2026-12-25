package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// A picker: a list to pick from, filtered by what's typed (each word in
// the item, any case; space typed as any letter). One item (enter: it), or
// several (multi: tab toggles the one under the cursor; enter: those
// checked, once they're not those checked at first). esc cancels
type picker struct {
	about string // the row it's about (its syncKey; "": none): closed once it's gone (see dropStale)
	// Opened on a list kept, or partial, read again behind: its list
	// (kind/team, see readBehind), and how it's opened again on it once
	// read (see refill)
	list   string
	reopen func(lines []string)
	title  string // styled
	items  []pickItem
	multi  bool
	filter textinput.Model
	sel    int      // in shown()
	was    []bool   // each item checked, at first (see changed)
	search []string // each item's label and note, lowered (filtered on each key: some hundred labels)
	// Its size, of all its items (see size): the same as it filters, so
	// that it stays put, centered
	natural, body int
	onDone        func(chosen []pickItem) tea.Cmd
	// Small: a few choices, fixed (see fixedChoices), all in sight at
	// once: no filter, j, k moving its cursor, each numbered (its digit,
	// bépo's unshifted too, picking it at once: see pickDigits)
	small bool
	// Where it was drawn last, for the mouse (see pickerMouse): its box's
	// top line on screen, the item each of its lines shows (in shown(),
	// -1: none)
	top, left, wide int
	hits            []int
	from            int // its first item in sight (in shown()): moved only to keep the cursor in sight
}

type pickItem struct {
	label   string
	glyph   string // drawn before its label, styled, its two cells (see faceGlyph; not filtered on)
	value   string // what it stands for (an id), else its label
	dir     string // dimmed, in italics, after it (cut first: a file's directory)
	note    string // dimmed after it (after dir)
	find    string // matched as typed too, not shown (a team's slug, the same as its name)
	group   string // its header (none: no header); a group's items together, as the first of them came
	checked bool
	rare    bool // shown only once something's typed (or checked)
	off     bool // not to pick now: dimmed, its note telling why (said when picked, the picker kept)
}

func newPicker(about *board.Row, title string, items []pickItem, multi bool, onDone func([]pickItem) tea.Cmd) *picker {
	f := textinput.New()
	f.Prompt = ""
	f.Placeholder = "filter"
	f.Cursor.SetMode(cursor.CursorHide)
	f.Focus()
	was := make([]bool, len(items))
	for i, it := range items {
		was[i] = it.checked
	}
	search := make([]string, len(items))
	for i, it := range items {
		search[i] = lower(it.label + " " + it.note + " " + it.find)
	}
	p := &picker{about: rowKey(about), title: title, items: items, multi: multi, filter: f, was: was, search: search, onDone: onDone}
	p.size()
	return p
}

// fixedChoices: p a few choices, fixed (a state, a verdict, not people,
// files): small, no filter to type in, all of them showing at once
// (pickerRows at most, none rare); more: as any. p, for chaining
func (p *picker) fixedChoices() *picker {
	p.small = len(p.items) <= len(pickDigits) && !slices.ContainsFunc(p.items, func(it pickItem) bool { return it.rare })
	p.size() // (its numbers' room)
	return p
}

// pickDigits: a small picker's items' keys, by item: its digit (1 the
// first; 9 at most, no 0 among the glyphs), the key bépo's number row
// gives unshifted, the glyph telling it (see TestGlyphsPinned)
var pickDigits = []pickDigitKey{
	{"1", `"`, "󰬺"}, // md numeric 1
	{"2", "«", "󰬻"}, // md numeric 2
	{"3", "»", "󰬼"}, // md numeric 3
	{"4", "(", "󰬽"}, // md numeric 4
	{"5", ")", "󰬾"}, // md numeric 5
	{"6", "@", "󰬿"}, // md numeric 6
	{"7", "+", "󰭀"}, // md numeric 7
	{"8", "-", "󰭁"}, // md numeric 8
	{"9", "/", "󰭂"}, // md numeric 9
}

type pickDigitKey struct{ digit, bepo, glyph string }

// pickDigit: the item key k picks in a small picker (-1: none)
func pickDigit(k string) int {
	return slices.IndexFunc(pickDigits, func(d pickDigitKey) bool { return k == d.digit || k == d.bepo })
}

// pickerMax: the widest a picker gets (its items' text past it cut)
const pickerMax = 100

// pickerMin: the narrowest a picker gets (its items short: as wide still,
// the window allowing)
const pickerMin = 50

// pickerRows: the items a picker shows at once
const pickerRows = 10

// size: the picker's natural width, its widest line of all it may show,
// whatever's typed (its title, its items, its notes), and its
// body's height, the most lines its items take (headers, the lines under
// them told): fixed, it stays as it opened as it filters
func (p *picker) size() {
	n := max(w(p.title), w(" "+gTelescope+"  "+p.count(len(p.items))+" "), w("  Nothing matches"))
	var groups []string
	rare := 0
	for _, it := range p.items {
		line := 2 + w(it.glyph) + w(it.label) // (its box, else its hexagon)
		if p.small {
			line += 3 // (its number's glyph, two cells wide, a space)
		}
		if it.dir != "" {
			line += 1 + w(it.dir)
		}
		if it.note != "" {
			line += 2 + w(it.note)
		}
		n = max(n, line, w(it.group))
		if it.group != "" && !slices.Contains(groups, it.group) {
			groups = append(groups, it.group)
		}
		if it.rare {
			rare++
		}
	}
	rows := max(min(len(p.items), pickerRows), 1) // ("Nothing matches": a row)
	if g := len(groups); g > 0 {
		rows += 2*min(g, pickerRows) - 1 // (a header each, a blank line between)
	}
	if len(p.items) > pickerRows {
		rows++
		n = max(n, w(fmt.Sprintf("  %d more below", len(p.items))))
	}
	if rare > 0 {
		rows++
		n = max(n, w("  type to find "+plural(rare, "other")))
	}
	p.natural, p.body = n, rows
}

// count: the bar's count, n of its items matching ("n / all", a space
// before it); none when they all fit at once (no scrolling: see
// pickerRows)
func (p *picker) count(n int) string {
	if len(p.items) <= pickerRows {
		return ""
	}
	return fmt.Sprintf(" %d / %d", n, len(p.items))
}

// id: what an item stands for, to find it again in a list read since
func (it pickItem) id() string { return cmp.Or(it.value, it.label) }

// refillOn: the picker open, opened on the list kind/team as it was
// (kept, partial), opened again (reopen) once it's read behind
func (m *model) refillOn(kind, team string, reopen func(lines []string)) {
	if m.picker != nil {
		m.picker.list, m.picker.reopen = kind+"/"+team, reopen
	}
}

// refill: the picker open on list, opened again on its lines read since,
// as it was: what's checked, unchecked meanwhile, what's typed, the item
// under the cursor (its size: the new list's, see size)
func (m *model) refill(list string, lines []string) {
	old := m.picker
	if old == nil || old.list != list || old.reopen == nil {
		return
	}
	old.reopen(lines)
	p := m.picker
	if p == nil || p == old {
		m.picker = old
		return
	}
	p.list, p.reopen = old.list, old.reopen
	toggled := map[string]bool{}
	for i, it := range old.items {
		if it.checked != old.was[i] {
			toggled[it.id()] = it.checked
		}
	}
	for i := range p.items {
		if checked, ok := toggled[p.items[i].id()]; ok {
			p.items[i].checked = checked
		}
	}
	p.filter.SetValue(old.filter.Value())
	p.filter.CursorEnd()
	if shown := old.shown(); old.sel < len(shown) {
		at := old.items[shown[old.sel]].id()
		for k, i := range p.shown() {
			if p.items[i].id() == at {
				p.sel = k
			}
		}
	}
}

// changed: some item checked, or unchecked, since the picker opened
func (p *picker) changed() bool {
	for i, it := range p.items {
		if it.checked != p.was[i] {
			return true
		}
	}
	return false
}

// shown: the items matching the filter, in order, by group (see
// pickItem.group), the checked first in each, in a multi picker's; the
// rare ones only filtered
func (p *picker) shown() []int {
	words := strings.Fields(lower(p.filter.Value()))
	var groups []string
	checked, rest := map[string][]int{}, map[string][]int{}
	for i, it := range p.items {
		ok := true
		for _, w := range words {
			if !strings.Contains(p.search[i], w) {
				ok = false
				break
			}
		}
		g := it.group
		if !slices.Contains(groups, g) {
			groups = append(groups, g)
		}
		switch {
		case !ok:
		case p.multi && it.checked:
			checked[g] = append(checked[g], i)
		case it.rare && len(words) == 0:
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

// rare: how many rare items are out of sight, nothing typed
func (p *picker) rare() int {
	n := 0
	for _, it := range p.items {
		if it.rare && !(p.multi && it.checked) {
			n++
		}
	}
	return n
}

func (m *model) pickerKey(msg tea.KeyMsg) tea.Cmd {
	p := m.picker
	shown := p.shown()
	switch msg.String() {
	case "esc":
		m.picker = nil
		return nil
	case "down", "ctrl+n":
		p.sel = min(p.sel+1, max(len(shown)-1, 0))
		return nil
	case "up", "ctrl+p":
		p.sel = max(p.sel-1, 0)
		return nil
	case "j", "k", "q":
		if p.small { // (nothing typed in it: as ↓, ↑, esc)
			return m.pickerKey(tea.KeyMsg{Type: map[string]tea.KeyType{"j": tea.KeyDown, "k": tea.KeyUp, "q": tea.KeyEsc}[msg.String()]})
		}
	case "tab": // (space: typed, as any letter)
		if p.multi {
			if p.sel < len(shown) {
				it := &p.items[shown[p.sel]]
				it.checked = !it.checked
			}
			return nil
		}

	case "enter":
		var chosen []pickItem
		if p.multi {
			if !p.changed() {
				return nil // (nothing to apply)
			}
			for _, it := range p.items {
				if it.checked {
					chosen = append(chosen, it)
				}
			}
		} else if p.sel < len(shown) {
			if it := p.items[shown[p.sel]]; it.off { // (not now: why said)
				m.say("%s", it.note)
				return nil
			}
			chosen = []pickItem{p.items[shown[p.sel]]}
		} else {
			return nil // nothing to pick
		}
		m.picker = nil
		return p.onDone(chosen)
	}
	if p.small { // (no filter: nothing typed; a digit: its item at once)
		if i := pickDigit(msg.String()); i >= 0 && i < len(shown) {
			p.sel = i
			return m.pickHere()
		}
		return nil
	}
	var cmd tea.Cmd
	p.filter, cmd = p.filter.Update(msg)
	p.sel = min(p.sel, max(len(p.shown())-1, 0))
	return cmd
}

// pickHere: the item the cursor's on, picked (a multi's: checked, or not)
func (m *model) pickHere() tea.Cmd {
	if m.picker.multi {
		return m.pickerKey(tea.KeyMsg{Type: tea.KeyTab})
	}
	return m.pickerKey(tea.KeyMsg{Type: tea.KeyEnter})
}

// viewPicker: the filter in a bar 3 lines high (the bottom line's dark
// block's, its ink: a telescope, what's typed, nothing told when empty), how many items match of all at its right (too many to show at once: see count); its title right
// under it, centered, dimmed (its bold parts bold still); then the items in sight (10, the cursor's
// among them), under their group's header, each checked or not in a multi
// picker (its box before it; one to pick: a hexagon, filled on the
// cursor's; several: a hexagon, checked ones gHexagonChecked, shaded as
// the cursor's), its directory dimmed in italics, its note after it, the
// cursor's row shaded as the list's. As wide as its widest (see size;
// pickerMin at least), as high as it opened, on the panel's background
// (prompt's): drawn over deck (see overPicker), it stays put as it
// filters. Where its items are drawn kept, for the mouse (see
// pickerMouse). A few fixed choices (small, see fixedChoices): no bar,
// its title atop
func (m *model) viewPicker(width int) string {
	p := m.picker
	inner := max(min(max(p.natural, pickerMin), pickerMax, width-8), 1)
	shown := p.shown()
	count := p.count(len(shown))
	t := barTones
	bar := lipgloss.NewStyle().Foreground(lipgloss.Color(t.ink)).Background(lipgloss.Color(t.dark))
	value := typedIn(p.filter.Value(), p.filter.Position(), inner-6-w(count))
	head := " " + gTelescope + "  " + value
	if count != "" {
		head += strings.Repeat(" ", max(inner+1-w(head)-w(count), 0)) + count
	}
	title := cut(p.title, inner)
	title = strings.Repeat(" ", (inner-w(title))/2) + title // (centered; styled, see headed)
	lines := []string{head, title}
	top := len(lines)
	p.hits = p.hits[:0]
	hit := func(k int) { // (lines[len(lines)-1]: item k's)
		for len(p.hits) < len(lines)-1 {
			p.hits = append(p.hits, -1)
		}
		p.hits = append(p.hits, k)
	}
	if len(shown) == 0 {
		lines = append(lines, dim.Render("  Nothing matches “"+cut(p.filter.Value(), max(inner-20, 1))+"”"))
	}
	from := min(max(p.from, p.sel-(pickerRows-1), 0), p.sel) // (a click above: it stays put)
	from = max(min(from, len(shown)-pickerRows), 0)
	p.from = from
	group := "" // (the header last drawn)
	for k := from; k < min(len(shown), from+pickerRows); k++ {
		it := p.items[shown[k]]
		if it.group != "" && (k == from || it.group != group) {
			if k > from {
				lines = append(lines, "")
			}
			lines = append(lines, dim.Bold(true).Render(it.group))
		}
		group = it.group
		head := dim.Render(gHexagon + " ") // (one to pick: filled, the cursor's; several: checked, gHexagonChecked)
		switch {
		case p.multi && it.checked:
			head = accent.Render(gHexagonChecked + " ")
		case !p.multi && k == p.sel:
			head = accent.Render(gHexagonOn + " ")
		}
		if p.small { // (its key, before its hexagon)
			head = dim.Render(pickDigits[k].glyph+" ") + head // (two cells wide: its space styled with it)
		}
		if it.off { // (not to pick now: dimmed, its glyph too)
			head += dim.Render(ansi.Strip(it.glyph))
		} else {
			head += it.glyph
		}
		// Its label whole if it can, its directory cut first, then its
		// note, 10 cells of it kept at least (a time, a state: whole); a
		// line wrapped, the cursor's glyph would be left on its own, broken
		note := ""
		if it.note != "" {
			n := min(w(it.note), max(inner-w(head)-w(it.label)-2, 10))
			note = "  " + dim.Render(cut(it.note, n))
		}
		dir := ""
		if room := inner - w(head) - w(it.label) - w(note) - 1; it.dir != "" && room > 1 {
			dir = " " + dim.Italic(true).Render(cut(it.dir, room))
		}
		label := cut(it.label, max(inner-w(head)-w(note), 1))
		switch {
		case it.off:
			label = dim.Render(label)
		case k == p.sel:
			label = accent.Render(label)
		}
		line := head + label + dir + note
		if k == p.sel || p.multi && it.checked { // (shaded, as the list's: checked ones too, a block)
			line = shade(line, inner, cursorRow)
		}
		lines = append(lines, line)
		hit(k)
	}
	if more := len(shown) - min(len(shown), from+pickerRows); more > 0 {
		lines = append(lines, dim.Render(fmt.Sprintf("  %d more below", more)))
	}
	if rare := p.rare(); rare > 0 && p.filter.Value() == "" {
		lines = append(lines, dim.Render("  type to find "+plural(rare, "other")))
	}
	for len(lines) < top+p.body { // (its room kept: it stays as it opened)
		lines = append(lines, "")
	}
	if p.small { // (a line under its last, as over its title)
		lines = append(lines, "")
	}
	for i, l := range lines[1:] { // (the panel's: a cell of it each side)
		lines[i+1] = shade(pad(" "+l, inner+2), inner+2, prompt) // (padded: no theme, no shade)
	}
	if p.small { // (no filter: no bar, its title atop, a line over it)
		lines[0] = shade(strings.Repeat(" ", inner+2), inner+2, prompt) // (in the filter's place: its hits as they are)
		return strings.Join(lines, "\n")
	}
	lines[0] = shade(pad(lines[0], inner+2), inner+2, bar)
	p.hits = append([]int{-1, -1}, p.hits...)                  // (the bar's lines over its own)
	blank := shade(strings.Repeat(" ", inner+2), inner+2, bar) // (the bar 3 lines high, its text in the middle)
	return strings.Join(append([]string{blank, lines[0], blank}, lines[1:]...), "\n")
}

// typedIn: value as typed, the cursor's mark at its rune at, in room cells:
// too long, its end in sight (cut before it), else from the cursor on
func typedIn(value string, at, room int) string {
	r := []rune(value)
	at = min(at, len(r))
	if w(value) <= room {
		return string(r[:at]) + cursorMark + string(r[at:])
	}
	from := 0
	for from < at && w(string(r[from:])) > room-1 { // (…: a cell)
		from++
	}
	lead := ""
	if from > 0 {
		lead = "…"
	}
	return lead + string(r[from:at]) + cursorMark + cut(string(r[at:]), max(room-w(lead)-w(string(r[from:at])), 1))
}

// pickerMouse: the mouse on a picker: the wheel moving its cursor (as ↓,
// ↑: its items in sight follow it), an item clicked picked (a multi
// picker's: checked, unchecked, as tab), a right click closing it (as
// esc); the rest of deck: nothing, under it
func (m *model) pickerMouse(msg tea.MouseMsg) tea.Cmd {
	p := m.picker
	if msg.Action != tea.MouseActionPress {
		return nil
	}
	switch msg.Button {
	case tea.MouseButtonWheelDown:
		return m.pickerKey(tea.KeyMsg{Type: tea.KeyDown})
	case tea.MouseButtonWheelUp:
		return m.pickerKey(tea.KeyMsg{Type: tea.KeyUp})
	case tea.MouseButtonRight:
		return m.pickerKey(tea.KeyMsg{Type: tea.KeyEsc})
	case tea.MouseButtonLeft:
		line := msg.Y - p.top
		if msg.X < p.left || msg.X >= p.left+p.wide || line < 0 || line >= len(p.hits) || p.hits[line] < 0 {
			return nil
		}
		p.sel = p.hits[line]
		return m.pickHere()
	}
	return nil
}
