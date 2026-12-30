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

// picker: filtered by what's typed, a space as any letter. enter picks;
// multi: tab toggles, enter takes those checked.
type picker struct {
	about string // the row it's about (syncKey; "": none): closed once it's gone
	// list: kind/team, kept or partial, read again behind. reopen opens the
	// picker on it once read.
	list   string
	reopen func(lines []string)
	title  string
	items  []pickItem
	multi  bool
	filter textinput.Model
	sel    int      // index into shown()
	was    []bool   // each item checked at first
	search []string // each item's label, note and find, lowered, a line each
	// Fixed as it filters, so that it stays put, centered.
	natural, body int
	onDone        func(chosen []pickItem) tea.Cmd
	// Small: no filter; a digit picks its item at once.
	small bool
	cal   *calendar // a day picked instead of an item; nil: none
	// Where it was drawn last, for the mouse. hits: the item each line shows
	// (-1: none).
	top, left, wide int
	hits            []int
	from            int // moved only to keep the cursor in sight
}

type pickItem struct {
	label   string
	glyph   string // styled, two cells wide
	value   string // what it stands for (an id), else its label
	dir     string // dimmed, in italics; cut first.
	note    string
	find    string // matched as typed too, not shown (a team's slug); a line each
	group   string // its header; "" for none. A group's items stay together, at the first's place.
	checked bool
	rare    bool // shown only once something's typed (or checked)
	off     bool // not to pick now: dimmed; picking says why, and the picker stays open.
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
		search[i] = lower(it.label + "\n" + it.note + "\n" + it.find)
	}
	p := &picker{about: rowKey(about), title: title, items: items, multi: multi, filter: f, was: was, search: search, onDone: onDone}
	p.size()
	return p
}

// fixedChoices: small, for fixed choices (a state, a verdict), not people or
// files.
func (p *picker) fixedChoices() *picker {
	p.small = len(p.items) <= len(pickDigits) && !slices.ContainsFunc(p.items, func(it pickItem) bool { return it.rare })
	p.size()
	return p
}

// pickDigits: keys of a small picker: the digit, bépo's unshifted number
// row. At most 9, no 0 among the glyphs.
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

// pickDigit: the digit k picks in a small picker; -1: none.
func pickDigit(k string) int {
	return slices.IndexFunc(pickDigits, func(d pickDigitKey) bool { return k == d.digit || k == d.bepo })
}

// pickNumber: before the k-th item (two cells wide: its space styled with it)
func pickNumber(k int) string {
	if k >= len(pickDigits) {
		return "  "
	}
	return dim.Render(pickDigits[k].glyph + " ")
}

// pickMark: an item's hexagon; on: under the cursor
func pickMark(multi, checked, on bool) string {
	switch {
	case multi && checked:
		return accent.Render(gHexagonChecked + " ")
	case !multi && on:
		return accent.Render(gHexagonOn + " ")
	}
	return dim.Render(gHexagon + " ")
}

// pickSeveral: tells a multi choice from a single one, which has none
func pickSeveral(style lipgloss.Style) string { return style.Bold(true).Render("pick several") }

// several: after a multi picker's title
func (p *picker) several() string {
	if !p.multi {
		return ""
	}
	return dim.Render(" · ") + pickSeveral(boxLit)
}

const pickerMax = 100

const pickerMin = 50

const pickerRows = 10

func (p *picker) size() {
	n := max(w(p.title)+w(p.several()), w(promptLead(gTelescope)+p.count(len(p.items))+" "), w("  Nothing matches"))
	var groups []string
	rare := 0
	for _, it := range p.items {
		line := 2 + w(it.glyph) + w(it.label)
		if p.small {
			line += 3 // its number's glyph, two cells wide, and a space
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
	rows := max(min(len(p.items), pickerRows), 1) // "Nothing matches" takes a row.
	if g := len(groups); g > 0 {
		rows += 2*min(g, pickerRows) - 1 // a header each, a blank line between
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

// count: "n / all" in the bar; "" when all fit in pickerRows.
func (p *picker) count(n int) string {
	if len(p.items) <= pickerRows {
		return ""
	}
	return fmt.Sprintf(" %d / %d", n, len(p.items))
}

// id: value, else label; finds the item again in a re-read list.
func (it pickItem) id() string { return cmp.Or(it.value, it.label) }

func (m *model) refillOn(kind, team string, reopen func(lines []string)) {
	if m.picker != nil {
		m.picker.list, m.picker.reopen = kind+"/"+team, reopen
	}
}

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

func (p *picker) changed() bool {
	for i, it := range p.items {
		if it.checked != p.was[i] {
			return true
		}
	}
	return false
}

func (p *picker) shown() []int {
	typed := parseTerms(p.filter.Value())
	var groups []string
	checked, rest := map[string][]int{}, map[string][]int{}
	for i, it := range p.items {
		g := it.group
		if !slices.Contains(groups, g) {
			groups = append(groups, g)
		}
		switch {
		case !typed.match(p.search[i]):
		case p.multi && it.checked:
			checked[g] = append(checked[g], i)
		case it.rare && len(typed.with) == 0:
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

func (p *picker) rare() int {
	return count(p.items, func(it pickItem) bool { return it.rare && !(p.multi && it.checked) })
}

func (m *model) pickerKey(msg tea.KeyMsg) tea.Cmd {
	p := m.picker
	if p.cal != nil {
		return m.calendarKey(msg)
	}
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
		if p.small {
			return m.pickerKey(tea.KeyMsg{Type: map[string]tea.KeyType{"j": tea.KeyDown, "k": tea.KeyUp, "q": tea.KeyEsc}[msg.String()]})
		}
	case "tab": // space types as any letter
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
				return nil
			}
			for _, it := range p.items {
				if it.checked {
					chosen = append(chosen, it)
				}
			}
		} else if p.sel < len(shown) {
			if it := p.items[shown[p.sel]]; it.off { // off: says why instead
				m.say("%s", it.note)
				return nil
			}
			chosen = []pickItem{p.items[shown[p.sel]]}
		} else {
			return nil
		}
		m.picker = nil
		return p.onDone(chosen)
	}
	if p.small {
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

func (m *model) pickHere() tea.Cmd {
	if m.picker.multi {
		return m.pickerKey(tea.KeyMsg{Type: tea.KeyTab})
	}
	return m.pickerKey(tea.KeyMsg{Type: tea.KeyEnter})
}

// drawn over deck on the panel's background, as wide as its widest and as
// high as it opened
func (m *model) viewPicker(width int) string {
	p := m.picker
	if p.cal != nil {
		return m.viewCalendar(width)
	}
	inner := max(min(max(p.natural, pickerMin), pickerMax, width-8), 1)
	shown := p.shown()
	count := p.count(len(shown))
	t := barTones
	bar := fg(t.ink).Background(lipgloss.Color(t.dark))
	lead := promptLead(gTelescope)
	head := lead + typedTerms(p.filter.Value(), p.filter.Position(), max(inner-w(lead)-w(count)-2, 1))
	if count != "" {
		head += strings.Repeat(" ", max(inner+1-w(head)-w(count), 0)) + count
	}
	several := p.several()
	title := cut(p.title, max(inner-w(several), 1)) + several
	title = strings.Repeat(" ", (inner-w(title))/2) + title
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
		lines = append(lines, dim.Render("  Nothing matches “"+cut(p.filter.Value(), max(inner-20, 1))+"”"))
	}
	from := min(max(p.from, p.sel-(pickerRows-1), 0), p.sel)
	from = max(min(from, len(shown)-pickerRows), 0)
	p.from = from
	group := ""
	for k := from; k < min(len(shown), from+pickerRows); k++ {
		it := p.items[shown[k]]
		if it.group != "" && (k == from || it.group != group) {
			if k > from {
				lines = append(lines, "")
			}
			lines = append(lines, dim.Bold(true).Render(it.group))
		}
		group = it.group
		head := pickMark(p.multi, it.checked, k == p.sel)
		if p.small {
			head = pickNumber(k) + head
		}
		if it.off {
			head += dim.Render(ansi.Strip(it.glyph))
		} else {
			head += it.glyph
		}
		// Cut: the directory first, then the note (10 cells kept at least),
		// so a wrap never leaves the glyph alone.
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
		if k == p.sel || p.multi && it.checked {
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
	for len(lines) < top+p.body { // its room kept, as it opened
		lines = append(lines, "")
	}
	if p.small {
		lines = append(lines, "")
	}
	for i, l := range lines[1:] {
		lines[i+1] = shade(pad(" "+l, inner+2), inner+2, prompt)
	}
	if p.small {
		lines[0] = shade(strings.Repeat(" ", inner+2), inner+2, prompt)
		return strings.Join(lines, "\n")
	}
	lines[0] = shade(pad(lines[0], inner+2), inner+2, bar)
	p.hits = append([]int{-1, -1}, p.hits...)
	blank := shade(strings.Repeat(" ", inner+2), inner+2, bar)
	return strings.Join(append([]string{blank, lines[0], blank}, lines[1:]...), "\n")
}

// promptLead: a prompt's glyph, off its box's border, before what's typed
func promptLead(glyph string) string { return "  " + glyph + "  " }

const termsHint = "!not  ^start  end$"

// typedTerms: typedIn for a filter; empty, how to anchor or negate its words.
func typedTerms(value string, at, room int) string {
	if value == "" && w(termsHint) < room {
		return typedIn("", 0, room) + " " + dim.Render(termsHint)
	}
	return typedIn(value, at, room)
}

// typedIn: too long, its end stays in sight.
func typedIn(value string, at, room int) string {
	r := []rune(value)
	at = min(at, len(r))
	if w(value) <= room {
		return string(r[:at]) + cursorMark + string(r[at:])
	}
	from := 0
	for from < at && w(string(r[from:])) > room-1 {
		from++
	}
	lead := ""
	if from > 0 {
		lead = "…"
	}
	return lead + string(r[from:at]) + cursorMark + cut(string(r[at:]), max(room-w(lead)-w(string(r[from:at])), 1))
}

// pickerMouse: a right click closes it, as esc. Clicks elsewhere do nothing.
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
		if p.cal != nil {
			return m.calendarClick(msg.X-p.left, line)
		}
		if msg.X < p.left || msg.X >= p.left+p.wide || line < 0 || line >= len(p.hits) || p.hits[line] < 0 {
			return nil
		}
		p.sel = p.hits[line]
		return m.pickHere()
	}
	return nil
}
