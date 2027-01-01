package main

import (
	"cmp"
	"deck/agentd/wire"
	"deck/agents"
	"deck/board"
	"deck/clean"
	"deck/theme"
	"deck/ui"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// What an agent of the daemon's runs on: model (m, or /model in its prompt),
// permission mode (M, /mode, or shift+tab in its prompt: the next one),
// effort (E, /effort). Told in the bottom line

// agentModes: the permission modes to pick from, as Claude names them;
// shift+tab goes through the first three
var agentModes = []ui.PickItem{
	{Value: "default", Label: "Ask first", Note: "asks before it edits or runs what no rule allows"},
	{Value: "acceptEdits", Label: "Accept edits", Note: "edits files without asking"},
	{Value: "plan", Label: "Plan", Note: "changes nothing: comes up with a plan to approve"},
	{Value: "auto", Label: "Auto", Note: "asks only for what Claude finds risky (some models only)"},
}

const modesCycled = 3

var effortNotes = map[string]string{"low": "the fastest: simple tasks", "medium": "a balance", "high": "thinks longer: harder tasks",
	"xhigh": "longer still", "max": "as long as it takes: the slowest"}

// effortStyle: a level's color, dim all: none for the lowest (or one we
// don't know)
func effortStyle(level string) lipgloss.Style {
	switch level {
	case "medium":
		return theme.Green.Faint(true)
	case "high":
		return theme.Yellow.Faint(true)
	case "xhigh":
		return theme.Red.Faint(true)
	case "max":
		return theme.Magenta.Faint(true)
	}
	return theme.Dim
}

func modeStyle(mode string) lipgloss.Style {
	return theme.Cyan.Faint(mode == "auto")
}

// setting: a prompt setting what an agent runs on: /model, /mode or /effort,
// alone (value "": to pick) or with what it's to be; /mcp and /cost too
// (/usage goes to Claude)
func setting(text string) (what, value string, ok bool) {
	name, value, _ := strings.Cut(text, " ")
	switch name {
	case "/model", "/mode", "/effort", "/mcp", "/cost", "/usage":
		return name[1:], strings.TrimSpace(value), true
	}
	return "", "", false
}

var errToldNothing = errors.New("it told nothing")

func askAgentd(sh func(string, ...string) (string, error), helper string, args ...string) (wire.Reply, error) {
	var r wire.Reply
	out, err := sh(helper, args...)
	if err == nil {
		err = clean.Unmarshal([]byte(out), &r)
	}
	return r, err
}

// ours: whether r has an agent of the daemon's; else said, in a terminal,
// what to do there
func (m *model) ours(r *board.Row, there string) bool {
	switch {
	case r == nil || r.Session == "":
		m.say("No agent there")
		return false
	case !agents.InDaemon(r.Session):
		m.say("Its agent is in a terminal: %s there (T: take it over)", there)
		return false
	}
	return true
}

func agentOptions(sh func(string, ...string) (string, error), session string) (wire.Reply, error) {
	r, err := askAgentd(sh, "agent_options", session)
	if err == nil && (r.Options == nil || len(r.Agents) == 0) {
		err = errToldNothing
	}
	return r, err
}

type settleMsg struct {
	row     *board.Row
	session string
	what    string
	told    wire.Reply
	err     error
}

func (m *model) settle(r *board.Row, what string) tea.Cmd {
	if !m.ours(r, "set") {
		return nil
	}
	session, sh := r.Session, m.sh
	return func() tea.Msg {
		told, err := agentOptions(sh, session)
		return settleMsg{r, session, what, told, err}
	}
}

func (m *model) gotSettle(msg settleMsg) {
	if msg.err != nil {
		m.failed("The agent on %s: can't tell its %ss: %v", msg.row.Label(), msg.what, msg.err)
		return
	}
	if m.dialogOpen("The picker") {
		return
	}
	info := msg.told.Agents[0]
	var items []ui.PickItem
	switch msg.what {
	case "effort":
		takes := msg.told.Options.EffortsOf(info.Model)
		if len(takes) == 0 || info.Effort == wire.NoEffort {
			m.say("Its model, %s, takes no effort (m: another model)", m.modelName(info.Model))
			return
		}
		for _, e := range takes {
			items = append(items, ui.PickItem{Value: e, Label: e, Note: effortNotes[e], Checked: e == info.Effort})
		}
	case "mode":
		for _, i := range agentModes {
			i.Checked = i.Value == info.Mode
			items = append(items, i)
		}
	default:
		for _, c := range msg.told.Options.Models {
			items = append(items, ui.PickItem{Value: c.Value, Label: c.Name, Note: c.About, Checked: info.Model != "" && (c.Value == info.Model || c.Is == info.Model)})
		}
		if len(items) == 0 {
			m.say("Its models aren't told yet: try again in a moment")
			return
		}
	}
	lead := map[string]string{"model": "model of ", "mode": "permission mode of ", "effort": "effort of "}[msg.what] + "the agent on "
	m.picker = newPicker(msg.row, headed(lead, rowRef(msg.row)), items, false, func(chosen []ui.PickItem) tea.Cmd {
		if len(chosen) == 0 {
			return nil
		}
		return m.setAgent(msg.session, msg.what, chosen[0].Value, chosen[0].Label)
	}).FixedChoices()
	m.picker.Sel = max(slices.IndexFunc(items, func(i ui.PickItem) bool { return i.Checked }), 0) // on what it's on
}

// setAgent: session's what set to value, told as name
func (m *model) setAgent(session, what, value, name string) tea.Cmd {
	sh := m.sh
	return func() tea.Msg {
		if _, err := sh("agent_set", session, what, value); err != nil {
			return doneMsg{note: "Its " + what + " not changed: " + err.Error(), failed: true}
		}
		return doneMsg{note: "Its " + what + ": " + name}
	}
}

func (m *model) nextMode(session string) tea.Cmd {
	l := m.live
	if l == nil || l.session != session {
		return nil
	}
	at := slices.IndexFunc(agentModes[:modesCycled], func(i ui.PickItem) bool { return i.Value == l.mode })
	next := agentModes[(at+1)%modesCycled]
	return m.setAgent(session, "mode", next.Value, next.Label)
}

type runningMsg map[string]wire.Info

// askRunning: each second, for the selected row's agent, whatever its tab.
// Not watched: watching tells it the agent's on screen, its "done" then not
// notified
func (m *model) askRunning() tea.Cmd {
	r := m.selected()
	if m.where == nil || m.runningAsked || r == nil || r.Session == "" { // nil: the demo
		return nil
	}
	m.runningAsked = true
	sh := m.sh
	return func() tea.Msg {
		var told wire.Reply
		if out, err := sh("agent_running"); err != nil || clean.Unmarshal([]byte(out), &told) != nil {
			return runningMsg(nil)
		}
		running := runningMsg{}
		for _, a := range told.Agents {
			running[a.ID] = a
		}
		return running
	}
}

func (m *model) gotRunning(msg runningMsg) {
	m.runningAsked = false
	if msg != nil { // the daemon not answering, restarting say: as last told
		m.running = msg
	}
}

// runsOn: what the selected row's agent runs on, as the bottom line tells it
// ("": none, or no agent of the daemon's). A newer harness version,
// installed since it started, if one was (R: on it)
func (m *model) runsOn() string {
	r := m.selected()
	if r == nil || r.Session == "" {
		return ""
	}
	on := m.running[r.Session]
	model, effort, mode := on.Model, on.Effort, on.Mode
	if l := m.live; l != nil && l.session == r.Session { // watched: told as it changes
		model, effort, mode = cmp.Or(l.model, model), cmp.Or(l.effort, effort), cmp.Or(l.mode, mode)
	}
	var told []string
	if model != "" {
		told = append(told, theme.Dim.Render(m.modelName(model)))
	}
	if effort != "" && effort != wire.NoEffort {
		told = append(told, effortStyle(effort).Render(effort))
	}
	if i := slices.IndexFunc(agentModes, func(i ui.PickItem) bool { return i.Value == mode }); i > 0 {
		told = append(told, modeStyle(mode).Render(strings.ToLower(agentModes[i].Label)))
	} else if i < 0 && mode != "" {
		told = append(told, modeStyle(mode).Render(mode))
	}
	if cost := money(on.Cost); cost != "" {
		told = append(told, theme.Dim.Render(cost))
	}
	if g := m.limitGauges(); g != "" {
		told = append(told, g)
	}
	if on.Installed != "" {
		told = append(told, theme.Yellow.Faint(true).Render("↑ "+on.Installed))
	}
	return strings.Join(told, theme.Dim.Render(" · "))
}

// modelName: a model's name, as an agent's harness tells it; none does (not
// told yet, or not one it lists): its id, as it is
func (m *model) modelName(id string) string {
	for _, a := range m.running {
		if name := a.Names[id]; name != "" {
			return name
		}
	}
	return id
}

// toolInput: a tool's input, cleaned (others' text, maybe)
func toolInput(name string, input json.RawMessage) *agentRequest {
	return liveRequest(&wire.Ask{Tool: name, Input: input})
}
