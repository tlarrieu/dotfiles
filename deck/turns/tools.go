package turns

import (
	"deck/glyphs"
	"deck/theme"
	"deck/transcript"
	"deck/ui"
	"fmt"
	"strings"
)

const (
	resultLines = 12 // a result's shown, tools unfolded (a failure: whole)
	outputLines = 20 // a command's of mine
)

// toolsHint: after a failure, or lines left out, folded: the key unfolding them
const toolsHint = " · h to show"

// hintTools: toolsHint, dimmer than the line it ends (faint in soft: a
// plain faint, softened takes off)
func hintTools() string { return theme.Soft.Faint(true).Render(toolsHint) }

type toolVerb struct{ verb, one, many string }

var toolVerbs = map[string]toolVerb{
	"Bash":         {"ran", "command", "commands"},
	"Read":         {"read", "file", "files"},
	"Edit":         {"edited", "file", "files"},
	"MultiEdit":    {"edited", "file", "files"},
	"Write":        {"wrote", "file", "files"},
	"NotebookEdit": {"edited", "notebook", "notebooks"},
	"Grep":         {"searched for", "pattern", "patterns"},
	"Glob":         {"searched for", "pattern", "patterns"},
	"WebFetch":     {"fetched", "page", "pages"},
	"WebSearch":    {"searched the web", "time", "times"},
	"Task":         {"ran", "agent", "agents"},
	"Agent":        {"ran", "agent", "agents"},
}

// toolsSummary: the line as Claude Code folds them, "Ran 3 commands, read 2
// files", and how many failed; "" for fewer than two tools.
func toolsSummary(run []transcript.Entry) (line string, failed int) {
	var order []toolVerb
	counts := map[toolVerb]int{}
	tools := 0
	for _, e := range run {
		switch e.Kind {
		case transcript.Tool:
			tools++
			v, ok := toolVerbs[e.Name]
			if !ok {
				v = toolVerb{"used", "tool", "tools"}
			}
			if counts[v] == 0 {
				order = append(order, v)
			}
			counts[v]++
		case transcript.Result:
			if e.Error {
				failed++
			}
		}
	}
	if tools < 2 {
		return "", 0
	}
	var parts []string
	for _, v := range order {
		noun := v.many
		if counts[v] == 1 {
			noun = v.one
		}
		parts = append(parts, fmt.Sprintf("%s %d %s", v.verb, counts[v], noun))
	}
	line = strings.Join(parts, ", ")
	return strings.ToUpper(line[:1]) + line[1:], failed
}

// toolTied: whether entries[i], a call or a result, has a result under it
func toolTied(entries []transcript.Entry, i int) bool {
	return i+1 < len(entries) && entries[i+1].Kind == transcript.Result
}

func toolLead(tied bool) string {
	if tied {
		return theme.Green.Render(glyphs.BulletTie + " ")
	}
	return theme.Green.Render(glyphs.Bullet + " ")
}

func toolRest(tied bool) string {
	if tied {
		return theme.Green.Render(ui.ToolBar)
	}
	return "   "
}

// resultLead: a result's first line's, its others': calls made at once have
// their results in a row, one line down them all
func resultLead(entries []transcript.Entry, i int) (first, rest string) {
	if toolTied(entries, i) {
		return theme.Green.Render(glyphs.LinkTee + " "), theme.Green.Render(ui.ToolBar)
	}
	return theme.Green.Render(glyphs.LinkLast + " "), "   "
}

// resultGap: the line between a result and what follows
func resultGap(entries []transcript.Entry, i int) string {
	if toolTied(entries, i) {
		return theme.Green.Render(ui.ToolBar)
	}
	return ""
}

func openTool(e transcript.Entry, tied bool, width int) []string {
	c, what := callOf(e)
	lines := untabbed(what)
	out := []string{toolLead(tied) + theme.Bold.Render(e.Name) + " " + ui.CutCopied(lines[0], max(width-3-ui.Width(e.Name), 1), theme.Dim)}
	for _, l := range lines[1:] {
		for _, part := range ui.WrapCopied(l, max(width-3, 1), theme.Dim) {
			out = append(out, toolRest(tied)+part)
		}
	}
	more, _ := c.Rest(max(width-3, 1), false)
	change, _ := c.Change(max(width-3, 1), false)
	for _, l := range append(more, change...) {
		if l != "" {
			out = append(out, toolRest(tied)+l)
		}
	}
	return out
}

func untabbed(text string) []string {
	return strings.Split(strings.ReplaceAll(text, "\t", "    "), "\n")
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
