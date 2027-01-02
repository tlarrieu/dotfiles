package ui

import (
	"deck/theme"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Cards: boxes of lines, their rules, cells, edges; a window of a longer whole

const CardCell = "\x00cell"

// CardRule: a line across the card; what follows it, if any, its label
const CardRule = "\x00rule"

func CardBox(lines []string, width int) []string { return CardBoxIn(lines, width, theme.CardLine) }

// CardBoxIn: its border in line's style, faint too if it is (lipgloss's
// borders take a color alone)
func CardBoxIn(lines []string, width int, line lipgloss.Style) []string {
	inner := max(width-2, 1)
	rules := map[int]string{}
	cells := map[int][]int{}
	padded := make([]string, len(lines))
	for i, l := range lines {
		if label, ok := strings.CutPrefix(l, CardRule); ok {
			rules[i], l = label, ""
		}
		if parts := strings.Split(l, CardCell); len(parts) > 1 {
			// Its edges' columns, from the right: a space each side of
			// each cell's text
			ats := make([]int, len(parts)-1)
			end := inner
			for j := len(parts) - 1; j > 0; j-- {
				ats[j-1] = max(end-Width(parts[j])-3, 2*j)
				end = ats[j-1]
			}
			cells[i] = ats
			row := Pad(Cut(" "+parts[0], ats[0]-1), ats[0])
			for j, at := range ats {
				next := inner
				if j+1 < len(ats) {
					next = ats[j+1]
				}
				row += line.Render("│") + Pad(" "+parts[j+1], next-at-1)
			}
			padded[i] = row
			continue
		}
		padded[i] = Pad(Cut(" "+l, inner), inner)
	}
	edge := func(left, join, right string, ats []int) string {
		b := []rune(strings.Repeat("─", inner))
		for _, at := range ats {
			if at >= 0 && at < inner {
				b[at] = []rune(join)[0]
			}
		}
		return line.Render(left + string(b) + right)
	}
	out := []string{edge("╭", "", "╮", nil)}
	for _, l := range padded {
		out = append(out, line.Render("│")+l+line.Render("│"))
	}
	out = append(out, edge("╰", "", "╯", nil))
	for i, label := range rules {
		if label = Cut(label, inner-2); label != "" {
			out[i+1] = line.Render("├─") + label + line.Render(strings.Repeat("─", inner-1-Width(label))+"┤")
			continue
		}
		out[i+1] = line.Render("├" + strings.Repeat("─", inner) + "┤")
	}
	for i, at := range cells {
		switch {
		case i == 0:
			out[0] = edge("╭", "┬", "╮", at)
		case lines[i-1] == CardRule:
			out[i] = edge("├", "┬", "┤", at)
		}
		switch {
		case i == len(lines)-1:
			out[i+2] = edge("╰", "┴", "╯", at)
		case lines[i+1] == CardRule:
			out[i+2] = edge("├", "┴", "┤", at)
		}
	}
	return out
}

func SideBySide(left, right []string, lw, rw int) []string {
	out := make([]string, max(len(left), len(right)))
	for i := range out {
		var l, r string
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		out[i] = Pad(l, lw) + CardCell + Pad(r, rw)
	}
	return out
}

func Empty(glyph, text, hint string, width, h int) []string {
	center := func(s string) string {
		return strings.Repeat(" ", max((width-Width(s))/2, 0)) + s
	}
	out := []string{center(theme.Accent.Render(glyph + " ")), "", center(theme.Dim.Render(text))}
	top := make([]string, max((h-len(out))/2, 0))
	if hint != "" {
		out = append(out, center(theme.Dim.Faint(true).Render(hint)))
	}
	return append(top, out...)
}

// EmptyCard: an empty state in a card, centered
func EmptyCard(glyph, text string, width int) []string {
	s := theme.Dim.Render(glyph + "  " + text)
	return CardBox([]string{strings.Repeat(" ", max((width-4-Width(s))/2, 0)) + s}, width)
}

func HeadBottom(joined bool, width int) string {
	inner := strings.Repeat("─", max(width-2, 0))
	if joined {
		return theme.CardLine.Render("├" + inner + "┤")
	}
	return theme.CardLine.Render("╰" + inner + "╯")
}

// Joint: the line's cell at col becomes r, where a rule across meets one
// down; as is where there's no border (cut, or a label over it).
func Joint(line string, col int, r string) string {
	if cells := []rune(ansi.Strip(line)); col >= len(cells) || !strings.ContainsRune("─┄", cells[col]) {
		return line
	}
	return ansi.Cut(line, 0, col) + theme.CardLine.Render(r) + ansi.Cut(line, col+1, Width(line))
}

// Torn: a window of a longer whole, its edges telling how many lines are
// hidden: a dashed card border, or out of a card a centered line. Under 3
// lines: as is.
func Torn(lines []string, above, below, width int) []string {
	if above == 0 && below == 0 || len(lines) < 3 {
		return lines
	}
	lines = append([]string{}, lines...)
	edge := func(l string, n int, up bool) string {
		arrow := map[bool]string{true: "↑", false: "↓"}[up]
		s := ansi.Strip(l)
		switch {
		case strings.HasPrefix(s, "╭") || up && !strings.HasPrefix(s, "╰") && InCard(l):
			return DashedIn("╭", "╮", Hidden(arrow, n), width, EdgeLine(l))
		case strings.HasPrefix(s, "╰") || !up && InCard(l):
			return DashedIn("╰", "╯", Hidden(arrow, n), width, EdgeLine(l))
		}
		label := Hidden(arrow, n)
		return strings.Repeat(" ", max((width-Width(label))/2, 0)) + label
	}
	if above > 0 {
		lines[0] = CellJoined(edge(lines[0], above+1, true), lines[0], '┬')
	}
	if below > 0 {
		lines[len(lines)-1] = CellJoined(edge(lines[len(lines)-1], below+1, false), lines[len(lines)-1], '┴')
	}
	return lines
}

func Hidden(arrow string, n int) string {
	return theme.Dim.Render(arrow + " " + Plural(n, "line"))
}

// CellJoined: border drawn over was, its joins kept where it has a dash, not
// its label. join: ┬ for a cell's edge under it, ┴ over it.
func CellJoined(border, was string, join rune) string {
	line := EdgeLine(was)
	plain, old := []rune(ansi.Strip(border)), []rune(ansi.Strip(was))
	for at := 1; at < min(len(plain), len(old))-1; at++ {
		if old[at] == join && (plain[at] == '┄' || plain[at] == '─') {
			border = ansi.Cut(border, 0, at) + line.Render(string(join)) + ansi.Cut(border, at+1, len(plain))
		}
	}
	return border
}

func InCard(line string) bool {
	l := unstyled(line)
	return strings.HasPrefix(l, "│") || strings.HasPrefix(l, "├") || strings.HasPrefix(l, "╰")
}

// unstyled: line from its first character on, for what it starts with: a long
// turn's lines are asked by the thousand
func unstyled(line string) string {
	for n := EscapeLen(line); n > 0; n = EscapeLen(line) {
		line = line[n:]
	}
	return line
}

func Dashed(left, right, label string, width int) string {
	return DashedIn(left, right, label, width, theme.CardLine)
}

// EdgeLine: the style of the border a card's drawn line starts with
func EdgeLine(l string) lipgloss.Style {
	for _, line := range []lipgloss.Style{theme.Green.Faint(true), theme.Accent.Faint(true)} {
		if set := SGR(line); set != "" && strings.HasPrefix(l, set) {
			return line
		}
	}
	return theme.CardLine
}

func DashedIn(left, right, label string, width int, line lipgloss.Style) string {
	n := max(width-2, 0)
	if Width(label)+4 > n {
		return line.Render(left + strings.Repeat("┄", n) + right)
	}
	side := (n - Width(label) - 2) / 2
	return line.Render(left+strings.Repeat("┄", side)+" ") + label + line.Render(" "+strings.Repeat("┄", n-side-Width(label)-2)+right)
}

// StickyCard: the card full[start] is in, scrolled past its top: its top and
// bottom border lines; ok false: none, between cards.
func StickyCard(full []string, start int) (top, bottom int, ok bool) {
	if start <= 0 || start >= len(full) {
		return 0, 0, false
	}
	top = -1
	for i := start; i >= 0; i-- {
		if strings.HasPrefix(unstyled(full[i]), "╭") {
			top = i
			break
		}
		if !InCard(full[i]) {
			return 0, 0, false
		}
	}
	if top < 0 || top >= start || top+1 >= len(full) {
		return 0, 0, false
	}
	bottom = top + 1
	for bottom < len(full)-1 && !strings.HasPrefix(unstyled(full[bottom]), "╰") {
		bottom++
	}
	return top, bottom, true
}

// StickyContent: the last content row of a card in a window room tall,
// before its bottom border and the window's last line; its pinned head takes
// the 3 rows above it.
func StickyContent(full []string, start, bottom, room int) int {
	return min(bottom-1-start, room-1-B2i(start+room < len(full)))
}

// SnapSticky: the scroll where a pinned head has no content left under it:
// on to the next card's top (down), else back to where its content showed
// (its own top, for a card too short).
func SnapSticky(full []string, start, room int, down bool) int {
	top, bottom, ok := StickyCard(full, start)
	if !ok || room-1-B2i(start+room < len(full)) < 4 || StickyContent(full, start, bottom, room) >= 3 {
		return start
	}
	if down {
		return bottom + 1
	}
	if up := bottom - 4; up > top && StickyContent(full, up, bottom, room) >= 3 {
		return up
	}
	return top
}

// Dimmed: s faint throughout, its styled parts too. They reset it as they
// end, so set again after each. No colors: as it is.
func Dimmed(s string) string {
	set := SGR(theme.Dim)
	if set == "" {
		return s
	}
	return set + strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+set) + "\x1b[0m"
}

// Fitting: label without its last parts, as long as it's too wide
func Fitting(label string, room int) string {
	for i := strings.LastIndex(label, " · "); i > 0 && Width(label) > room; i = strings.LastIndex(label, " · ") {
		label = label[:i]
	}
	return label
}

func CardFoot(label string, width int) string {
	return theme.CardLine.Render("╰─ ") + label + theme.CardLine.Render(" "+strings.Repeat("─", max(width-5-Width(label), 0))+"╯")
}

func CardLabel(label string, width int) string {
	label = " " + label + " "
	return theme.CardLine.Render("╭─") + theme.Dim.Render(label) + theme.CardLine.Render(strings.Repeat("─", max(width-3-Width(label), 0))+"╮")
}

func DashedBox(box []string) []string {
	out := make([]string, len(box))
	dash := strings.NewReplacer("─", "┄", "│", "┆")
	for i, l := range box {
		width := Width(l)
		if plain := ansi.Strip(l); strings.HasPrefix(plain, "╭") || strings.HasPrefix(plain, "╰") || IsRule(plain) {
			out[i] = dash.Replace(l)
			continue
		}
		out[i] = dash.Replace(ansi.Cut(l, 0, 1)) + ansi.Cut(l, 1, width-1) + dash.Replace(ansi.Cut(l, width-1, width))
	}
	return out
}

func Clipped(lines []string, n int) []string {
	if len(lines) <= n {
		return lines
	}
	return append(lines[:n:n], theme.Dim.Render("…"))
}

func IsRule(cols string) bool {
	plain := ansi.Strip(cols)
	return strings.HasPrefix(plain, "├") && strings.HasSuffix(plain, "┤") && strings.Trim(plain, "├─┄┤") == "" // ┄: a draft's, not sent
}

func AccentCols(line string, from, to int) string {
	width := Width(line)
	to = min(to, width)
	if from >= to {
		return line
	}
	return CutCols(line, 0, from) + "\x1b[0m" + theme.FrameLit.Render(ansi.Strip(CutCols(line, from, to))) + CutCols(line, to, width)
}

func DashedCard(body func(inner int) []string, width int, bar lipgloss.Style) []string {
	card := max(width-2, 6)
	inner := card - 4
	lead := bar.Render("▎") + " "
	rule := lead + theme.Dim.Render("├"+strings.Repeat("┄", card-2)+"┤")
	row := func(l string) string {
		return lead + theme.Dim.Render("┆") + " " + Pad(Cut(l, inner), inner) + " " + theme.Dim.Render("┆")
	}
	out := []string{lead + theme.Dim.Render("╭"+strings.Repeat("┄", card-2)+"╮")}
	for _, l := range body(inner) {
		if l == CardRule {
			out = append(out, rule)
			continue
		}
		out = append(out, row(l))
	}
	return append(out, lead+theme.Dim.Render("╰"+strings.Repeat("┄", card-2)+"╯"))
}

func FootCard(lines []string, width int) []string {
	for i, l := range lines {
		lines[i] = strings.TrimPrefix(l, " ") // CardBox's own margin
	}
	return CardBox(lines, width)
}
