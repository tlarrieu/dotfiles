package turns

import (
	"cmp"
	"deck/clean"
	"deck/theme"
	"deck/transcript"
	"deck/ui"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Call: a tool's, its input as the agent gave it: done, or asking me to
type Call struct {
	Tool  string          `json:"tool"`
	Input json.RawMessage `json:"input"`
}

func callOf(e transcript.Entry) (c Call, what string) {
	data, _ := json.Marshal(Call{e.Name, json.RawMessage(e.Input)})
	if clean.Unmarshal(data, &c) != nil { // others' text, maybe
		c = Call{Tool: e.Name}
	}
	return c, cmp.Or(c.Ask(), e.Text)
}

// changeLines: how many lines of a change its request shows, per side, until
// h unfolds it.
const changeLines = 20

type askedEdit struct {
	Old string `json:"old_string"`
	New string `json:"new_string"`
	All bool   `json:"replace_all"`
}

func (c Call) edits() []askedEdit {
	var in struct {
		askedEdit
		Edits   []askedEdit
		Content string
	}
	_ = json.Unmarshal(c.Input, &in)
	edits := in.Edits
	switch c.Tool {
	case "Edit":
		edits = []askedEdit{in.askedEdit}
	case "Write":
		edits = []askedEdit{{New: in.Content}}
	case "MultiEdit":
	default:
		return nil
	}
	return edits
}

// lines: what it changes, whole, signed
func (c Call) lines() []string {
	var out []string
	for _, e := range c.edits() {
		for _, side := range []struct{ text, sign string }{{e.Old, "- "}, {e.New, "+ "}} {
			if side.text == "" {
				continue
			}
			for _, l := range untabbed(strings.TrimSuffix(side.text, "\n")) {
				out = append(out, side.sign+l)
			}
		}
	}
	return out
}

// Change: what it changes. whole: all of it, long lines wrapped; else short
// tells whether some is left out
func (c Call) Change(width int, whole bool) (out []string, short bool) {
	side := func(text, sign string, style lipgloss.Style) {
		if text == "" {
			return
		}
		lines := untabbed(strings.TrimSuffix(text, "\n"))
		for i, l := range lines {
			if whole {
				for _, part := range strings.Split(ansi.Hardwrap(sign+" "+l, width, true), "\n") {
					out = append(out, style.Render(part))
				}
				continue
			}
			if i == changeLines && len(lines) > changeLines+1 {
				out, short = append(out, theme.Dim.Render(fmt.Sprintf("  … +%d lines", len(lines)-i))), true
				break
			}
			short = short || ui.Width(sign+" "+l) > width
			out = append(out, style.Render(ui.Cut(sign+" "+l, width)))
		}
	}
	for _, e := range c.edits() {
		out = append(out, "")
		if e.All {
			out = append(out, theme.Yellow.Render("every occurrence:"))
		}
		side(e.Old, "-", theme.Red)
		side(e.New, "+", theme.Green)
	}
	return out, short
}

// Ask: what it does, as its terminal tells it; else its input, compact.
func (c Call) Ask() string {
	in, k := c.fields()
	if k == "" {
		return string(c.Input)
	}
	s := in[k].(string)
	if d, ok := in["description"].(string); ok && d != "" {
		return s + "\n" + d
	}
	return s
}

// fields: main: the field telling the most ("": none)
func (c Call) fields() (in map[string]any, main string) {
	_ = json.Unmarshal(c.Input, &in)
	for _, k := range []string{"command", "file_path", "url", "pattern", "path"} {
		if s, ok := in[k].(string); ok && s != "" {
			return in, k
		}
	}
	return in, ""
}

// Rest: the fields Ask and Change don't tell: what I allow may hang on one
// (out of the sandbox, a method, a body). whole, short: as Change's
func (c Call) Rest(width int, whole bool) (out []string, short bool) {
	in, main := c.fields()
	if main == "" {
		return nil, false
	}
	told := []string{main}
	if d, ok := in["description"].(string); ok && d != "" {
		told = append(told, "description")
	}
	switch c.Tool {
	case "Edit":
		told = append(told, "old_string", "new_string", "replace_all")
	case "MultiEdit":
		told = append(told, "edits")
	case "Write":
		told = append(told, "content")
	}
	for _, k := range slices.Sorted(maps.Keys(in)) {
		v := in[k]
		// Claude's own tools: false is as if not given; another's may mean it
		if slices.Contains(told, k) || v == nil || v == false && !strings.HasPrefix(c.Tool, "mcp__") {
			continue
		}
		s, ok := v.(string)
		if !ok {
			b, _ := json.Marshal(v)
			s = string(b)
		}
		lines := strings.Split(ansi.Hardwrap(strings.Join(untabbed(k+": "+s), "\n"), width, true), "\n")
		if !whole && len(lines) > changeLines+1 {
			lines, short = append(lines[:changeLines:changeLines], fmt.Sprintf("  … +%d lines", len(lines)-changeLines)), true
		}
		for _, l := range lines {
			out = append(out, theme.Dim.Render(l))
		}
	}
	return out, short
}
