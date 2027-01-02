package main

import (
	"cmp"
	"deck/agentd/wire"
	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// /mcp in an agent's prompt: its MCP servers, how each is, to pick one:
// signed in to, reconnected, turned on or off, its tools. Or said whole, as
// in Claude Code: /mcp reconnect|enable|disable <server>|all.

// serverFaces: a server's status, as Claude names it, in the order to pick
// them: those needing something first.
var serverFaces = []struct {
	status, glyph string
	style         *lipgloss.Style
	word          string
}{
	{"needs-auth", glyphs.Pending, &theme.Yellow, "to sign in to"},
	{"failed", glyphs.Failure, &theme.Red, "failed"},
	{"pending", glyphs.Pending, &theme.Blue, "connecting"},
	{"connected", glyphs.Success, &theme.Green, ""},
	{"disabled", glyphs.Failure, &theme.Dim, "off"},
}

var mcpDone = map[string]string{"reconnect": "Reconnected to", "enable": "Turned on", "disable": "Turned off", "logout": "Signed out of"}

type (
	mcpMsg struct {
		row     *board.Row
		session string
		servers []wire.Server
		err     error
	}
	mcpSignedMsg struct {
		session, name string
		since         time.Time
		server        *wire.Server
	}
)

func askMCP(sh func(string, ...string) (string, error), session, what, name string) (wire.Reply, error) {
	return askAgentd(sh, "agent_mcp", session, what, name)
}

func (m *model) mcpSaid(r *board.Row, what string) tea.Cmd {
	if !m.ours(r, "/mcp") {
		return nil
	}
	session, sh := r.Session, m.sh
	if what == "" {
		return func() tea.Msg {
			told, err := askMCP(sh, session, "status", "")
			return mcpMsg{r, session, told.Servers, err}
		}
	}
	do, name, _ := strings.Cut(what, " ")
	name = strings.TrimSpace(name)
	if !slices.Contains([]string{"reconnect", "enable", "disable"}, do) || name == "" {
		m.say("/mcp alone, or /mcp reconnect, enable or disable, then a server or all")
		return nil
	}
	if name != "all" {
		return m.doMCP(session, do, name)
	}
	m.say("On it…")
	return func() tea.Msg {
		told, err := askMCP(sh, session, "status", "")
		if err != nil {
			return doneMsg{note: "Its MCP servers not told: " + err.Error(), failed: true}
		}
		n := 0
		var failed []string
		for _, s := range told.Servers {
			if (s.Status == "disabled") != (do == "enable") { // nothing to do there
				continue
			}
			if _, err := askMCP(sh, session, do, s.Name); err != nil {
				failed = append(failed, s.Name)
			} else {
				n++
			}
		}
		if len(failed) > 0 {
			return doneMsg{note: mcpDone[do] + " " + ui.Plural(n, "server") + ", not " + strings.Join(failed, ", "), failed: true}
		}
		return doneMsg{note: mcpDone[do] + " " + ui.Plural(n, "server"), said: true}
	}
}

func (m *model) doMCP(session, what, name string) tea.Cmd {
	sh := m.sh
	if what == "reconnect" || what == "enable" { // a while, maybe
		m.say("Connecting to %s…", name)
	}
	return func() tea.Msg {
		if _, err := askMCP(sh, session, what, name); err != nil {
			return doneMsg{note: name + ": " + firstLine(err.Error()), failed: true}
		}
		return doneMsg{note: mcpDone[what] + " " + name, said: true}
	}
}

func serverRank(s wire.Server) int {
	for i, f := range serverFaces {
		if f.status == s.Status {
			return i
		}
	}
	return -1
}

func serverItem(s wire.Server) ui.PickItem {
	it := ui.PickItem{Value: s.Name, Label: s.Name, Glyph: theme.Dim.Render(glyphs.Pending + " "), Note: s.Status}
	if i := serverRank(s); i >= 0 {
		f := serverFaces[i]
		it.Glyph, it.Note = f.style.Render(f.glyph+" "), f.word
	}
	switch {
	case s.Status == "connected":
		it.Note = ui.Plural(len(s.Tools), "tool")
	case s.Status == "failed" && s.Error != "":
		it.Note = firstLine(s.Error)
	}
	return it
}

func (m *model) gotServers(msg mcpMsg) {
	switch {
	case msg.err != nil:
		m.failed("The agent on %s: can't tell its MCP servers: %v", msg.row.Label(), msg.err)
		return
	case len(msg.servers) == 0:
		m.say("It has no MCP server (claude mcp add: one more)")
		return
	case m.dialogOpen("The picker"):
		return
	}
	servers := slices.Clone(msg.servers)
	slices.SortStableFunc(servers, func(a, b wire.Server) int {
		return cmp.Or(serverRank(a)-serverRank(b), strings.Compare(a.Name, b.Name))
	})
	var items []ui.PickItem
	for _, s := range servers {
		items = append(items, serverItem(s))
	}
	m.picker = newPicker(msg.row, headed("MCP servers of the agent on ", rowRef(msg.row)), items, false, func(chosen []ui.PickItem) tea.Cmd {
		for _, s := range servers {
			if len(chosen) > 0 && s.Name == chosen[0].Value {
				m.pickMCP(msg.row, msg.session, s)
			}
		}
		return nil
	}).FixedChoices()
}

func (m *model) pickMCP(r *board.Row, session string, s wire.Server) {
	can := map[string]ui.PickItem{
		"login":     {Value: "login", Label: "Sign in", Note: "in the browser"},
		"tools":     {Value: "tools", Label: "Its tools", Note: itoa(len(s.Tools))},
		"reconnect": {Value: "reconnect", Label: "Reconnect"},
		"enable":    {Value: "enable", Label: "Turn on"},
		"disable":   {Value: "disable", Label: "Turn off", Note: "in this directory, for its next agents too"},
		"logout":    {Value: "logout", Label: "Sign out"},
	}
	remote := s.Transport != "" && s.Transport != "stdio" // one run here: nothing to sign in to
	var what []string
	switch s.Status {
	case "disabled":
		what = []string{"enable"}
	case "needs-auth":
		what = []string{"login", "reconnect", "disable"}
	case "connected":
		if len(s.Tools) > 0 {
			what = append(what, "tools")
		}
		what = append(what, "reconnect", "disable")
		if remote {
			what = append(what, "logout") // signing in again: once out, its end told then
		}
	default:
		what = []string{"reconnect", "disable"} // its sign-in gone: told so, reconnected
	}
	var items []ui.PickItem
	for _, w := range what {
		items = append(items, can[w])
	}
	it := serverItem(s)
	m.picker = newPicker(r, headed("MCP server ", s.Name, theme.Dim.Render("  "+it.Note)), items, false, func(chosen []ui.PickItem) tea.Cmd {
		if len(chosen) == 0 {
			return nil
		}
		switch chosen[0].Value {
		case "tools":
			m.pickTools(r, s)
			return nil
		case "login":
			return m.signInMCP(session, s.Name)
		}
		return m.doMCP(session, chosen[0].Value, s.Name)
	}).FixedChoices()
}

func (m *model) pickTools(r *board.Row, s wire.Server) {
	var items []ui.PickItem
	for _, t := range s.Tools {
		items = append(items, ui.PickItem{Label: t})
	}
	m.picker = newPicker(r, headed("Tools of ", s.Name), items, false, func([]ui.PickItem) tea.Cmd { return nil })
}

const (
	signedEvery = 2 * time.Second
	signedFor   = 5 * time.Minute
)

// signInMCP: name's sign-in page opened in the browser. Its agent hears of
// it by itself, asked until it does.
func (m *model) signInMCP(session, name string) tea.Cmd {
	sh, browse := m.sh, m.browse
	m.say("Opening %s's sign-in page…", name)
	return func() tea.Msg {
		told, err := askMCP(sh, session, "login", name)
		switch {
		case err != nil:
			return doneMsg{note: name + " not signed in to: " + firstLine(err.Error()), failed: true}
		case told.URL == "": // nothing to do in a browser
		case !strings.HasPrefix(told.URL, "https://") && !strings.HasPrefix(told.URL, "http://"):
			return doneMsg{note: name + " not signed in to: its page is no web page", failed: true}
		default:
			if failed, ok := browse(told.URL, told.URL)().(noteMsg); ok {
				return failed
			}
		}
		return mcpSignedMsg{session: session, name: name, since: time.Now()}
	}
}

func (m *model) gotSigned(msg mcpSignedMsg) tea.Cmd {
	switch s := msg.server; {
	case s != nil && s.Status == "connected":
		m.told("Signed in to %s: %s", msg.name, ui.Plural(len(s.Tools), "tool"))
		return nil
	case s != nil && s.Status == "failed":
		m.failed("%s: %s", msg.name, firstLine(cmp.Or(s.Error, "failed")))
		return nil
	case time.Since(msg.since) > signedFor:
		m.failed("%s: not signed in to (/mcp: try again)", msg.name)
		return nil
	}
	sh := m.sh
	return tea.Tick(signedEvery, func(time.Time) tea.Msg {
		next := mcpSignedMsg{session: msg.session, name: msg.name, since: msg.since}
		told, err := askMCP(sh, msg.session, "status", "")
		if err != nil { // its agent gone: no one to sign in
			return doneMsg{note: fmt.Sprintf("%s: can't tell whether it's signed in to: %v", msg.name, err), failed: true}
		}
		for _, s := range told.Servers {
			if s.Name == msg.name {
				next.server = &s
			}
		}
		return next
	})
}
