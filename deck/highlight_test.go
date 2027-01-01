package main

import (
	"deck/ui"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestFilterLit(t *testing.T) {
	m, _ := demoModel(t)
	on := ui.SGR(ui.Match)
	if on == "" {
		on = "\x1b[7m"
	}
	press(m, "ctrl+f")
	typed(m, "round")
	if v := m.viewList(160); !strings.Contains(v, on) {
		t.Fatalf("nothing lit:\n%s", ansi.Strip(v))
	}
	press(m, "esc")
	if v := m.viewList(160); strings.Contains(v, on) {
		t.Error("lit, the filter gone")
	}
}
