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
	keyed         bool // a digit picks its item at once (1: the first), as its glyph tells
	// Where it was drawn last, for the mouse (see pickerMouse): its box's
	// top line on screen, the item each of its lines shows (in shown(),
	// -1: none)
	top  int
	hits []int
	from int // its first item in sight (in shown()): moved only to keep the cursor in sight
}

type pickItem struct {
	label   string
	glyph   string // drawn before its label, styled, its two cells (see faceGlyph; not filtered on)
	value   string // what it stands for (an id), else its label
	note    string // dimmed after it
	find    string // matched as typed too, not shown (a team's slug, the same as its name)
	group   string // its header (none: no header); a group's items together, as the first of them came
	checked bool
	rare    bool // shown only once something's typed (or checked)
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

// pickerMax: the widest a picker gets (its items' text past it cut)
const pickerMax = 100

// pickerRows: the items a picker shows at once
const pickerRows = 10

// size: the picker's natural width, its widest line of all it may show,
// whatever's typed (its title, its items, its notes), and its
// body's height, the most lines its items take (headers, the lines under
// them told): fixed, it stays as it opened as it filters
func (p *picker) size() {
	n := max(w(p.title), w("❯ type to filter"), w("  Nothing matches"))
	var groups []string
	rare := 0
	for _, it := range p.items {
		line := w(it.glyph) + w(it.label)
		if p.multi {
			line += 2 // (its box)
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
	case "tab": // (space: typed, as any letter)
		if p.multi {
			if p.sel < len(shown) {
				it := &p.items[shown[p.sel]]
				it.checked = !it.checked
			}
			return nil
		}
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		if i := int(msg.String()[0] - '1'); p.keyed && i < len(p.items) {
			m.picker = nil
			return p.onDone([]pickItem{p.items[i]})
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
			chosen = []pickItem{p.items[shown[p.sel]]}
		} else {
			return nil // nothing to pick
		}
		m.picker = nil
		return p.onDone(chosen)
	}
	var cmd tea.Cmd
	p.filter, cmd = p.filter.Update(msg)
	p.sel = min(p.sel, max(len(p.shown())-1, 0))
	return cmd
}

// viewPicker: its title, the filter, then the items in sight (10, the
// cursor's among them), under their group's header, each checked or not in
// a multi picker (its box before it), the cursor's row shaded as the
// list's (one to pick: nothing before it). As wide as its widest (see
// size), as high as it opened: centered, it stays put as it filters. Where
// its items are drawn kept, for the mouse (see pickerMouse)
func (m *model) viewPicker(width int) string {
	p := m.picker
	inner := max(min(p.natural, pickerMax, width-8), 1)
	value := p.filter.Value()
	if over := w(value) - (inner - 2); over > 0 { // (its end in sight, as typed)
		value = ansi.TruncateLeft(value, over+1, "…")
	}
	if value == "" {
		value = dim.Render("type to filter")
	}
	lines := []string{cut(p.title, inner), "", accent.Render("❯ ") + value, ""}
	top := len(lines)
	p.hits = p.hits[:0]
	hit := func(k int) { // (lines[len(lines)-1]: item k's)
		for len(p.hits) < len(lines)-1 {
			p.hits = append(p.hits, -1)
		}
		p.hits = append(p.hits, k)
	}
	shown := p.shown()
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
		head := "" // (one to pick: its row shaded alone tells the cursor)
		if p.multi {
			head = dim.Render(gUnchecked + " ")
			if it.checked {
				head = accent.Render(gChecked + " ")
			}
		}
		head += it.glyph
		// Its label whole if it can, its note cut first, 10 cells of it
		// kept at least (a time, a state: whole); a line wrapped, the
		// cursor's glyph would be left on its own, broken
		note := ""
		if it.note != "" {
			n := min(w(it.note), max(inner-w(head)-w(it.label)-2, 10))
			note = "  " + dim.Render(cut(it.note, n))
		}
		label := cut(it.label, max(inner-w(head)-w(note), 1))
		if k == p.sel {
			label = accent.Render(label)
		}
		line := head + label + note
		if k == p.sel { // (shaded, as the list's)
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
	return lipgloss.NewStyle().Padding(1, 3).Width(inner + 6).Render(strings.Join(lines, "\n"))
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
		line := msg.Y - p.top - 1 // (its padding's line)
		if line < 0 || line >= len(p.hits) || p.hits[line] < 0 {
			return nil
		}
		p.sel = p.hits[line]
		if p.multi {
			return m.pickerKey(tea.KeyMsg{Type: tea.KeyTab})
		}
		return m.pickerKey(tea.KeyMsg{Type: tea.KeyEnter})
	}
	return nil
}
