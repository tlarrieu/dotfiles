package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"

	"deck/transcript"
)

// An Agent tab's tools: folded to a line; h unfolds them: each call whole,
// what an edit changes, what it returned (its first lines; a failure whole)

const (
	resultLines = 12
	outputLines = 20
)

// toolsHint: after a failure, or lines left out, folded: the key unfolding them
const toolsHint = " · h to show"

// hintTools: toolsHint, dimmer than the line it ends (faint in soft: a
// plain faint, softened takes off)
func hintTools() string { return soft.Faint(true).Render(toolsHint) }

func (m *model) toggleTools() {
	m.toolsOpen = !m.toolsOpen
	m.search.open = "" // the run it unfolded: as the others
}

func toolCall(e transcript.Entry) (r *agentRequest, what string) {
	r = toolInput(e.Name, json.RawMessage(e.Input))
	return r, cmp.Or(toolAsk(r), e.Text)
}

func untabbed(text string) []string {
	return strings.Split(strings.ReplaceAll(text, "\t", "    "), "\n")
}

// toolBar: down a call's lines, from its bullet to its result, and on to the next one's
const toolBar = "│  "

// toolTied: whether entries[i], a call or a result, has a result under it
func toolTied(entries []transcript.Entry, i int) bool {
	return i+1 < len(entries) && entries[i+1].Kind == transcript.Result
}

func toolLead(tied bool) string {
	if tied {
		return green.Render(gBulletTie + " ")
	}
	return green.Render(gBullet + " ")
}

func toolRest(tied bool) string {
	if tied {
		return green.Render(toolBar)
	}
	return "   "
}

// resultLead: a result's first line's, its others': calls made at once have
// their results in a row, one line down them all
func resultLead(entries []transcript.Entry, i int) (first, rest string) {
	if toolTied(entries, i) {
		return green.Render(gLinkTee + " "), green.Render(toolBar)
	}
	return green.Render(gLinkLast + " "), "   "
}

// resultGap: the line between a result and what follows
func resultGap(entries []transcript.Entry, i int) string {
	if toolTied(entries, i) {
		return green.Render(toolBar)
	}
	return ""
}

func openTool(e transcript.Entry, tied bool, width int) []string {
	r, what := toolCall(e)
	lines := untabbed(what)
	out := []string{toolLead(tied) + bold.Render(e.Name) + " " + cutCopied(lines[0], max(width-3-w(e.Name), 1), dim)}
	for _, l := range lines[1:] {
		for _, part := range wrapCopied(l, max(width-3, 1), dim) {
			out = append(out, toolRest(tied)+part)
		}
	}
	more, _ := restAsked(r, max(width-3, 1), false)
	change, _ := changeAsked(r, max(width-3, 1), false)
	for _, l := range append(more, change...) {
		if l != "" {
			out = append(out, toolRest(tied)+l)
		}
	}
	return out
}

// foldLines: text's lines, most of them, how many more told (all: whole)
func foldLines(text string, most int, all bool) []string {
	if strings.TrimSpace(text) == "" {
		return []string{"(nothing)"}
	}
	lines := untabbed(text)
	if all || len(lines) <= most+1 {
		return lines
	}
	return append(lines[:most:most], fmt.Sprintf("… +%d lines", len(lines)-most))
}
