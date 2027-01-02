package turns

import (
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// PromptAlone: a turn of a prompt, nothing come of it yet
func PromptAlone(turn []string) bool {
	return len(turn) > 0 && strings.HasPrefix(ansi.Strip(turn[0]), glyphs.Prompt+" ") && !slices.Contains(turn, ui.CardRule)
}

// OpensPrompt: a card's first line, of a prompt of mine, waiting maybe
func OpensPrompt(line string) bool {
	l := ansi.Strip(line)
	return strings.HasPrefix(l, "│ "+glyphs.Prompt+" ") || strings.HasPrefix(l, "│ "+glyphs.PromptQueued+" ")
}

// PinnedLines: lines of a pinned prompt shown; the last one ends with
// … past them.
const PinnedLines = 3

// PinPrompt: pins the topmost card's prompt once it's scrolled out of
// sight (its card too tall for the window): at most PinnedLines of it.
//
// pinned: which lines its first rows are of (-1: none's)
func PinPrompt(full []string, start int, lines []string, width int) (out []string, pinned []int) {
	top, bottom, ok := ui.StickyCard(full, start)
	if !ok || !OpensPrompt(full[top+1]) {
		return lines, nil
	}
	rule := top + 1
	var prompt []string
	pinned = []int{-1}
	for ; rule < bottom && !strings.HasPrefix(ansi.Strip(full[rule]), "├"); rule++ {
		if strings.Trim(ansi.Strip(full[rule]), "│ ") != "" {
			prompt, pinned = append(prompt, full[rule]), append(pinned, rule)
		}
	}
	if rule == bottom {
		return lines, nil
	}
	if len(prompt) > PinnedLines {
		text := func(l string) string { return strings.TrimRight(strings.Trim(ansi.Strip(l), "│"), " ") }
		tail, last := "", text(prompt[len(prompt)-1])
		if strings.HasSuffix(last, cancelled) || strings.TrimSpace(last) == cancelledAlone {
			tail = theme.Dim.Render(cancelled)
		}
		cutLine := prompt[PinnedLines-1]
		inner := max(width-2, 1)
		keep := min(ui.Width(text(cutLine)), max(inner-2-ui.Width(tail), 0))
		prompt = append(prompt[:PinnedLines-1:PinnedLines-1],
			theme.CardLine.Render("│")+ui.Pad(ansi.Truncate(ansi.Cut(cutLine, 1, 1+inner), keep+1, "…")+tail, inner)+theme.CardLine.Render("│"))
	}
	head := len(prompt) + 2
	if start+head <= rule { // a long one's last lines in sight still
		return lines, nil
	}
	if start+head >= bottom || len(lines)-ui.B2i(start+len(lines) < len(full)) <= head {
		return lines, nil
	}
	out = append([]string{ui.Dashed("╭", "╮", ui.Hidden("↑", start), width)}, prompt...)
	return append(append(out, full[rule]), lines[head:]...), append(pinned[:len(prompt)+1:len(prompt)+1], -1)
}
