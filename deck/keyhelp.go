package main

import (
	"deck/theme"
	"deck/ui"
	"regexp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// keyRows: the help page's keys, a row each, broad to specific. A group key
// opens a mode where pressed; the mode's keys are only those within it.
var keyRows = []struct {
	name   string
	groups []keyGroup
}{
	{"Anywhere", []keyGroup{
		{"Move", [][2]string{{"j/k", "next / prev row"}, {"ctrl+d/u", "half page down / up"}, {"gg/G", "top / bottom"},
			{"zz", "center"}, {"þ/ß", "next / prev needing you"}, {"Þ/ẞ", "next / prev section"}}, nil},
		{"Search", [][2]string{{"é/?", "search pane down / up"}, {"n/N", "next / prev match"}, {"ctrl+f", "filter"},
			{"esc", "clear search, filter"}}, nil},
		{"Views", [][2]string{{"gb", "projects"}, {"gu", "focus"}, {"ç", "worktrees"},
			{"ge", "archived, snoozed"}, {"za", "show / hide done"}, {"zt", "show / hide trash"}}, nil},
		{"Duty", [][2]string{{"gd", "on / off duty"}, {"gD", "duty projects"}}, nil},
		{"General", [][2]string{{"r", "refresh"}, {"L", "MCP login"}, {"gs", "service incident page"},
			{"ctrl+b", "agent in a project"}, {"ctrl+,", "settings"}, {"ctrl+c/z", "discard / restore box"}, {"g?", "help"}, {"q/à", "quit"}}, nil},
	}},
	{"On a row", []keyGroup{
		{"Actions", [][2]string{{"t", "nvim (ctrl+z: suspend)"}, {"ctrl+s", "git status"}, {"o", "open in browser"}, {"yy", "copy link"},
			{"A", "my note"}, {"e", "archive / back"}, {"b", "snooze"}, {"space", "mark handled, code seen"},
			{"p", "push (no PR)"}, {"x", "delete backup branch"}}, nil},
		{agentGroup, [][2]string{{"I", "new (anywhere)"}, {"f", "start"}, {"i", "prompt"}, {"x", "close"}, {"T", "take over"},
			{"x", "Jobs: stop, then clear"}, {"m/M/E", "model / mode / effort"}, {"R", "restart"}}, nil},
		{"GitHub", [][2]string{{"v", "verdict"}, {"a", "reviewers"}, {"s", "status"},
			{"p", "verify, agent pushes"}, {"O", "open merge queue"}}, nil},
		{"Linear", [][2]string{{"C", "new ticket (anywhere)"}, {"s", "status, delete"}, {"p", "priority"},
			{"a", "assignee, project's lead"}, {"l", "labels"}, {"P", "move to a project"}, {"D", "due date"}, {"v", "project's status update"},
			{"gp", "pin projects (anywhere)"}}, nil},
		{"Sentry", [][2]string{{"s", "resolve / archive"}, {"a", "assignee"}}, nil},
	}},
	{"Side pane", []keyGroup{
		{"Pane", [][2]string{{"tab", "full screen / back"}, {"ctrl+(shift+)tab", "next / prev tab"}, {"1-3/$", "tab by number"}, {"2/3 again", "news, new code / all"}, {"$ again", "jobs / agent"},
			{"ctrl+n/p", "next / prev row"}, {"pgdn/pgup", "scroll down / up"}, {"home/end", "top / end"},
			{"ctrl+t", "pick a diff file"}}, nil},
		{"Full screen", [][2]string{{"j/k gg/G", "scroll"}, {"þ/ß", "next / prev hunk, prompt"}, {"ctrl+n/p", "next / prev file"},
			{"c/d", "Code: lines, agent / GitHub"}, {"ctrl+k", "Code: spec / code"}}, nil},
		{"Tabs", [][2]string{{"c", "edit description"}, {"c", "comment mode"}, {"cc", "edit my latest"}, {"d", "new comment"},
			{"h", "toggle noise, tools"}, {"w", "mark viewed"}, {"ctrl+c", "interrupt"}},
			[]string{"Overview", "Activity", "", "", "Code", "", "Agent"}},
	}},
	{"Modes", []keyGroup{
		{"Line mode", [][2]string{{"j/k", "next / prev line"}, {"h/l", "old / new side"}, {"þ/ß", "next / prev hunk"},
			{"v", "range (é: to a match)"}, {"c", "note / comment, reply"}, {"x", "resolve comment / drop note"},
			{"i", "agent: send notes"}, {"t", "nvim on this line"}, {"esc", "leave"}}, nil},
		{"Comment mode", [][2]string{{"j/k", "next / prev comment"}, {"J/K", "next / prev thread"},
			{"c", "reply / edit mine"}, {"d", "new comment"}, {"x", "resolve / delete mine"},
			{"+", "react"}, {"é", "search, to a comment"}, {"y/o", "copy / open link"}, {"esc", "leave"}}, nil},
	}},
}

// keyGroup: tabs, when set, beside each key: the tab it works in (blank: the
// one above's).
type keyGroup struct {
	name string
	keys [][2]string
	tabs []string
}

const agentGroup = "Agent"

var agentWord = regexp.MustCompile(`\bagents?\b`)

// "agent" magenta, to stand the agents' keys out
func helpDesc(s string) string {
	out, at := "", 0
	for _, m := range agentWord.FindAllStringIndex(s, -1) {
		out += theme.Dim.Render(s[at:m[0]]) + theme.Magenta.Render(s[m[0]:m[1]])
		at = m[1]
	}
	return out + theme.Dim.Render(s[at:])
}

func (m *model) viewHelp(h int) string {
	block := func(g keyGroup, airy bool) string {
		keyW, tabW := 0, 0
		for i, k := range g.keys {
			keyW = max(keyW, ui.Width(k[0]))
			if g.tabs != nil {
				tabW = max(tabW, ui.Width(g.tabs[i])+2)
			}
		}
		name := theme.Accent
		if g.name == agentGroup {
			name = theme.Magenta
		}
		lines := []string{name.Bold(true).Render(g.name)}
		if airy {
			lines = append(lines, "")
		}
		for i, k := range g.keys {
			tab := ""
			if g.tabs != nil {
				tab = ui.Pad(theme.Bold.Render(g.tabs[i]), tabW)
			}
			lines = append(lines, tab+ui.Pad(k[0], keyW)+"  "+helpDesc(k[1]))
		}
		return strings.Join(lines, "\n")
	}
	gutter := 0
	for _, r := range keyRows {
		gutter = max(gutter, ui.Width(r.name))
	}
	gutter += 4
	// the margins drop when too tall for h; still too tall: no line under
	// the group names
	page := func(room int, airy bool) string {
		room = max(room-gutter, 1)
		var rows []string
		for _, r := range keyRows {
			var blocks, lines []string
			for _, g := range r.groups {
				blocks = append(blocks, block(g, airy))
			}
			for at := 0; at < len(blocks); {
				rest := blocks[at:]
				n := len(rest)
				for n > 1 && ui.Width(lipgloss.JoinHorizontal(lipgloss.Top, gapped(rest[:n])...)) > room {
					n--
				}
				at += n
				lines = append(lines, lipgloss.JoinHorizontal(lipgloss.Top, gapped(rest[:n])...))
			}
			name := lipgloss.NewStyle().Width(gutter).Render(theme.Dim.Bold(true).Render(r.name))
			rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, name, lipgloss.JoinVertical(lipgloss.Left, gappedRows(lines)...)))
		}
		return lipgloss.JoinVertical(lipgloss.Left, gappedRows(rows)...)
	}
	out := page(max(m.width-2*max(m.width/8, 2), 1), true)
	for _, airy := range []bool{true, false} {
		if lipgloss.Height(out) <= h {
			break
		}
		out = page(max(m.width-2, 1), airy)
	}
	return out
}

func (m *model) helpWindow(h int) string {
	lines := strings.Split(m.viewHelp(h), "\n")
	m.helpTop = min(m.helpTop, max(len(lines)-h, 0))
	if len(lines) <= h {
		return strings.Join(lines, "\n")
	}
	end := m.helpTop + h
	return strings.Join(ui.Torn(lines[m.helpTop:end], m.helpTop, len(lines)-end, min(lipgloss.Width(strings.Join(lines, "\n")), m.width)), "\n")
}

func (m *model) scrollHelp(n int) {
	h := m.listHeight()
	m.helpTop = max(min(m.helpTop+n, lipgloss.Height(m.viewHelp(h))-h), 0)
}

func (m *model) helpKey(k string) tea.Cmd {
	half := max(m.listHeight()/2, 1)
	switch k {
	case "q":
		return m.quit()
	case "?", "esc":
		m.help = false
	case "j", "down":
		m.scrollHelp(1)
	case "k", "up":
		m.scrollHelp(-1)
	case "ctrl+d", "pgdown":
		m.scrollHelp(half)
	case "ctrl+u", "pgup":
		m.scrollHelp(-half)
	case "g", "home": // gg: there at its first
		m.helpTop = 0
	case "G", "end":
		m.scrollHelp(lipgloss.Height(m.viewHelp(m.listHeight())))
	}
	return nil
}

func gapped(blocks []string) []string {
	out := make([]string, len(blocks))
	for i, b := range blocks {
		if i > 0 {
			b = lipgloss.NewStyle().PaddingLeft(6).Render(b)
		}
		out[i] = b
	}
	return out
}

func gappedRows(rows []string) []string {
	var out []string
	for i, r := range rows {
		if i > 0 && r != "" && rows[i-1] != "" {
			out = append(out, "")
		}
		out = append(out, r)
	}
	return out
}
