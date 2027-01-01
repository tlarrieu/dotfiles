package main

import "deck/ui"

// lit: selected: on the cursor's shade
func (m *model) lit(line string, selected bool) string {
	under := ""
	if selected {
		under = ui.SGR(ui.CursorRow)
	}
	return ui.Highlight(line, m.filterWords(), under)
}

func (m *model) filterWords() []string { return ui.ParseTerms(m.filter.Value()).Lit() }
