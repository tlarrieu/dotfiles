package ui

import (
	"deck/theme"
	"slices"
	"strings"
)

// Command: a /word a prompt takes
type Command struct {
	Name, About string
	Hint        string // what goes after it: "[pr-number]" ("": not told)
	Aliases     []string
}

// CommandsFor: those the /word typed matches, the named one first
func CommandsFor(all []Command, typed string) []Command {
	if !strings.HasPrefix(typed, "/") || strings.ContainsAny(typed, " \t\n") {
		return nil
	}
	word := strings.ToLower(strings.TrimPrefix(typed, "/"))
	var out []Command
	for _, s := range all {
		if strings.Contains(strings.ToLower(s.Name), word) || slices.ContainsFunc(s.Aliases, func(n string) bool { return strings.HasPrefix(n, word) }) {
			out = append(out, s)
		}
	}
	rank := func(s Command) int {
		switch name := strings.ToLower(s.Name); {
		case name == word:
			return 0
		case slices.Contains(s.Aliases, word):
			return 1
		case strings.HasPrefix(name, word):
			return 2
		}
		return 3
	}
	slices.SortStableFunc(out, func(a, b Command) int { return rank(a) - rank(b) })
	return out
}

// Unaliased: text, its command by its own name (/new: /clear)
func Unaliased(all []Command, text string) string {
	word, args, spaced := strings.Cut(text, " ")
	name, ok := strings.CutPrefix(word, "/")
	if !ok || slices.ContainsFunc(all, func(s Command) bool { return s.Name == name }) {
		return text
	}
	i := slices.IndexFunc(all, func(s Command) bool { return slices.Contains(s.Aliases, name) })
	if i < 0 {
		return text
	}
	if spaced {
		args = " " + args
	}
	return "/" + all[i].Name + args
}

// CommandHint: what goes after the command typed, nothing yet after it
func CommandHint(all []Command, typed string) string {
	name, ok := strings.CutPrefix(strings.TrimSuffix(typed, " "), "/")
	if !ok {
		return ""
	}
	for _, s := range all {
		if s.Name == name {
			return s.Hint
		}
	}
	return ""
}

// CommandsShown: as many at once; ↓/↑ scroll to the rest
const CommandsShown = 6

// CommandLines: shown listed, CommandsShown at once, sel under the cursor (-1:
// none)
func CommandLines(shown []Command, sel, width int) []string {
	if len(shown) == 0 {
		return nil
	}
	longest := 0
	for _, s := range shown {
		longest = max(longest, Width(s.Name)+1)
	}
	var lines []string
	from := max(0, sel-(CommandsShown-1))
	for i := from; i < min(len(shown), from+CommandsShown); i++ {
		s := shown[i]
		name := Pad("/"+s.Name, longest) // no mark before it: the shaded row shows the cursor
		if i == sel {
			name = theme.Accent.Render(name)
		}
		line := name + "  " + theme.Dim.Render(Cut(s.About, max(width-longest-2, 1)))
		if i == sel {
			line = Shade(line, width, theme.CursorRow)
		}
		lines = append(lines, line)
	}
	return lines
}
