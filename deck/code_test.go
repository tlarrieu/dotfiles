package main

import (
	"deck/agentd/wire"
	"deck/ui"
	"strings"
	"testing"

	"github.com/muesli/termenv"
)

// A reply being written: its code colored once its block is whole, not at each
// piece of it (a neovim each)
func TestCodeWritten(t *testing.T) {
	m, _, l := liveModel(t)
	colorsOn(t, termenv.TrueColor)
	ui.StartCode()
	t.Cleanup(func() { ui.Codes.On = false; clear(ui.MdCache) })
	asked := 0
	write := func(text string) {
		t.Helper()
		for _, r := range text {
			events(m, l, wire.Event{Kind: wire.Delta, Text: string(r)})
			if ui.FetchCode() != nil {
				asked++
				ui.GotCode(ui.CodeMsg{Keys: []ui.CodeKey{{Lang: "go", Text: "x := 1\ny := 2"}}, Lines: [][]string{{"EX", "WHY"}}})
			}
		}
	}
	events(m, l, wire.Event{Kind: wire.State, State: "running"})
	for _, open := range []string{"Look:\n\n```diff\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-x\n+y\n", "```go\nx := 1\ny := 2\n"} {
		events(m, l, wire.Event{Kind: wire.Prompt, Text: "again"}, wire.Event{Kind: wire.Delta, Text: ""})
		if write(open); asked != 0 {
			t.Fatalf("asked %d times, still being written: %q", asked, open)
		}
	}
	if v := screen(m); !strings.Contains(v, "y := 2") {
		t.Errorf("not shown meanwhile:\n%s", v)
	}
	if write("```\n\nThere, that's it"); asked != 1 {
		t.Errorf("asked %d times, once whole", asked)
	}
	if v := screen(m); !strings.Contains(v, "WHY") {
		t.Errorf("not colored:\n%s", v)
	}
}
