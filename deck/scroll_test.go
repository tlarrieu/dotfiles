package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Back at the top (G, then g): the first section's header and its first
// subsection's in sight, the cursor's row under them
func TestScrollBackToHeaders(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 16})
	press(m, "G")
	m.View() // scrolled down (the offset moves as the list draws)
	press(m, "g")
	lines := strings.Split(ansi.Strip(m.viewList(120)), "\n")
	if !strings.Contains(lines[0], "Plan") || !strings.Contains(lines[2], "E-invoicing") ||
		!strings.Contains(lines[3], "Export invoices as Factur-X") {
		t.Errorf("top:\n%s", strings.Join(lines[:5], "\n"))
	}
}
