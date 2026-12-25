package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"

	"deck/transcript"
)

// An Agent tab's tools, folded to a line (see toolsSummary), or, h pressed,
// unfolded: each call whole, what an edit changes, what it returned (its
// first lines; a failure whole)

const (
	resultLines = 12 // what a tool returned, unfolded: its first lines
	outputLines = 20 // what a command of mine printed: its first ones, folded
)

// toolsHint: after a failure, or lines left out, folded: the key unfolding them
const toolsHint = " · h to show"

// hintTools: toolsHint, dimmer than the line it ends (faint in soft: a
// plain faint, softened takes off)
func hintTools() string { return soft.Faint(true).Render(toolsHint) }

// toggleTools: the Agent tabs' tools unfolded, or folded again
func (m *model) toggleTools() {
	m.toolsOpen = !m.toolsOpen
	m.search.open = "" // (the run it unfolded: as the others)
}

// toolCall: a call's input, what it asks for, told
func toolCall(e transcript.Entry) (r *agentRequest, what string) {
	r = toolInput(e.Name, json.RawMessage(e.Input))
	return r, cmp.Or(toolAsk(r), e.Text)
}

// openTool: a call, unfolded: its command whole, what it changes
func openTool(e transcript.Entry, width int) []string {
	r, what := toolCall(e)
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
