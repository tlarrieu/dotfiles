package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"deck/transcript"
)

// An Agent tab's tools, folded to a line (see toolsSummary), or, h pressed,
// unfolded: each call whole, what an edit changes, what it returned

const (
	resultLines = 12 // what a tool returned, unfolded: its first lines
	outputLines = 20 // what a command of mine printed: its first ones, folded
)

// toggleTools: the Agent tabs' tools unfolded, or folded again
func (m *model) toggleTools() {
	m.toolsOpen = !m.toolsOpen
	if m.toolsOpen {
		m.say("Its tools unfolded (h: folded)")
	} else {
		m.say("Its tools folded")
	}
}

// openTool: a call, unfolded: its command whole, what it changes
func openTool(e transcript.Entry, width int) []string {
	r := toolInput(e.Name, json.RawMessage(e.Input))
	what := toolAsk(r)
	if what == "" {
		what = e.Text
	}
	lines := strings.Split(strings.ReplaceAll(what, "\t", "    "), "\n")
	out := []string{green.Render("● ") + bold.Render(e.Name) + dim.Render(" "+cut(lines[0], max(width-3-w(e.Name), 1)))}
	for _, l := range lines[1:] {
		for _, part := range wrap(l, max(width-4, 1), dim) {
			out = append(out, "    "+part)
		}
	}
	for _, l := range changeAsked(r, max(width-4, 1)) {
		if l != "" {
			out = append(out, "    "+l)
		}
	}
	return out
}

// foldLines: text's lines, most of them, how many more told (all: whole)
func foldLines(text string, most int, all bool) []string {
	if strings.TrimSpace(text) == "" {
		return []string{"(nothing)"}
	}
	lines := strings.Split(strings.ReplaceAll(text, "\t", "    "), "\n")
	if all || len(lines) <= most+1 {
		return lines
	}
	return append(lines[:most:most], fmt.Sprintf("… +%d lines", len(lines)-most))
}
