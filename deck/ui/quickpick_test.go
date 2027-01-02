package ui

import (
	"fmt"
	"strings"
	"testing"

	"deck/theme"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/muesli/termenv"
)

// A quick picker: gg its first, G its last, another key between two g's
// undoing the first; up to 10 items. With a filter: typed
func TestPickerEnds(t *testing.T) {
	pick := func(n int) *Picker {
		var items []PickItem
		for i := range n {
			items = append(items, PickItem{Label: fmt.Sprint("g", i)})
		}
		return NewPicker("t", items, false, func([]PickItem) tea.Cmd { return nil }).FixedChoices()
	}
	keys := func(p *Picker, s string) {
		for _, r := range s {
			p.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
	}
	p := pick(10)
	for _, c := range []struct {
		keys string
		at   int
	}{{"G", 9}, {"g", 9}, {"kg", 8}, {"g", 0}, {"jjg", 2}, {"jg", 3}, {"g", 0}, {"G", 9}} {
		if keys(p, c.keys); p.Sel != c.at || p.Filter.Value() != "" {
			t.Errorf("%s: on %d, want %d (%q)", c.keys, p.Sel, c.at, p.Filter.Value())
		}
	}
	p = pick(11)
	if keys(p, "jgG"); p.Filter.Value() != "jgG" {
		t.Errorf("not typed: %q", p.Filter.Value())
	}
}

// A risky one: red, the cursor on it or not
func TestPickerRisky(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	p := NewPicker("t", []PickItem{{Label: "Keep"}, {Label: "Delete", Risky: true}}, false, nil).FixedChoices()
	want := theme.Red.Render("Delete")
	for p.Sel = range p.Items {
		if v := p.View(80); !strings.Contains(v, strings.TrimSuffix(want, "\x1b[0m")) {
			t.Errorf("on %d: %q", p.Sel, v)
		}
	}
}
