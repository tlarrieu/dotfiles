package main

import (
	"deck/theme"
	"deck/ui"
)

// lit: selected: on the cursor's shade
func (m *model) lit(line string, selected bool) string {
	under := ""
	if selected {
		under = ui.SGR(theme.CursorRow)
	}
	return ui.Highlight(line, m.filterWords(), under)
}

func (m *model) filterWords() []string { return ui.ParseTerms(m.filter.Value()).Lit() }
