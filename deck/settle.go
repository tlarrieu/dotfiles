package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"deck/agentd/wire"
	"deck/agents"
	"deck/board"
	"deck/clean"
)

// What an agent of the daemon's runs on: its model (m, or /model in its
// prompt), its permission mode (M, /mode, or shift+tab in its prompt: the
// next one), its effort (E, /effort). Told in the
// bottom line, its row selected (see runsOn)

// agentModes: the permission modes to pick from, as Claude names them, as told,
// what each does; shift+tab goes through the first three
var agentModes = []pickItem{
	{value: "default", label: "Ask first", note: "asks before it edits or runs what no rule allows"},
	{value: "acceptEdits", label: "Accept edits", note: "edits files without asking"},
	{value: "plan", label: "Plan", note: "changes nothing: comes up with a plan to approve"},
	{value: "auto", label: "Auto", note: "asks only for what Claude finds risky (some models only)"},
}

const modesCycled = 3

// effortNotes: what each level is for
var effortNotes = map[string]string{"low": "the fastest: simple tasks", "medium": "a balance", "high": "thinks longer: harder tasks",
	"xhigh": "longer still", "max": "as long as it takes: the slowest"}

// effortStyle: a level's color, dim all: none for the lowest (or one we
// don't know), then hotter and hotter
func effortStyle(level string) lipgloss.Style {
	switch level {
	case "medium":
		return green.Faint(true)
	case "high":
		return yellow.Faint(true)
	case "xhigh":
		return red.Faint(true)
	case "max":
		return magenta.Faint(true)
	}
	return dim
}

// modeStyle: a permission mode's color: cyan, auto's dim
func modeStyle(mode string) lipgloss.Style {
	return cyan.Faint(mode == "auto")
}

// setting: a prompt that sets what an agent runs on: /model, /mode or
// /effort, alone (value "": to pick) or with what it's to be; or about its
// MCP servers, /mcp (see servers.go); or what it cost, /cost (/usage, to
// Claude: see cost.go)
func setting(text string) (what, value string, ok bool) {
	name, value, _ := strings.Cut(text, " ")
	switch name {
	case "/model", "/mode", "/effort", "/mcp", "/cost", "/usage":
		return name[1:], strings.TrimSpace(value), true
	}
	return "", "", false
}

// askAgentd: helper run, what the daemon told
func askAgentd(sh func(string, ...string) (string, error), helper string, args ...string) (wire.Reply, error) {
	var r wire.Reply
	out, err := sh(helper, args...)
	if err == nil {
		err = clean.Unmarshal([]byte(out), &r)
	}
	return r, err
}

// ours: whether r has an agent of the daemon's, else said: in a terminal,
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

// agentOptions: what session's agent can be told, as the daemon says
func agentOptions(sh func(string, ...string) (string, error), session string) (wire.Reply, error) {
	r, err := askAgentd(sh, "agent_options", session)
	if err == nil && (r.Options == nil || len(r.Agents) == 0) {
		err = fmt.Errorf("it told nothing")
	}
	return r, err
}

// settleMsg: what r's agent can be set to (what: model, mode, effort), to pick
type settleMsg struct {
	row     *board.Row
	session string
	what    string
	told    wire.Reply
	err     error
}

// settle: a picker of the models r's agent can run on, of its permission
// modes, or of the efforts its model takes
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

func (m *model) gotSettle(msg settleMsg) tea.Cmd {
	if msg.err != nil {
		m.failed("The agent on %s: can't tell its %ss: %v", msg.row.Label(), msg.what, msg.err)
		return nil
	}
	if m.dialogOpen("The picker") {
		return nil
	}
	info := msg.told.Agents[0]
	var items []pickItem
	switch msg.what {
	case "effort":
		takes := msg.told.Options.EffortsOf(info.Model)
		if len(takes) == 0 || info.Effort == wire.NoEffort {
			m.say("Its model, %s, takes no effort (m: another model)", m.modelName(info.Model))
			return nil
		}
		for _, e := range takes {
			items = append(items, pickItem{value: e, label: e, note: effortNotes[e], checked: e == info.Effort})
		}
	case "mode":
		for _, i := range agentModes {
			i.checked = i.value == info.Mode
			items = append(items, i)
		}
	default:
		for _, c := range msg.told.Options.Models {
			items = append(items, pickItem{value: c.Value, label: c.Name, note: c.About, checked: info.Model != "" && (c.Value == info.Model || c.Is == info.Model)})
		}
		if len(items) == 0 {
			m.say("Its models aren't told yet: try again in a moment")
			return nil
		}
	}
	lead := map[string]string{"model": "model of ", "mode": "permission mode of ", "effort": "effort of "}[msg.what] + "the agent on "
	m.picker = newPicker(msg.row, headed(lead, rowRef(msg.row)), items, false, func(chosen []pickItem) tea.Cmd {
		if len(chosen) == 0 {
			return nil
		}
		return m.setAgent(msg.session, msg.what, chosen[0].value, chosen[0].label)
	}).fixedChoices()
	m.picker.sel = max(slices.IndexFunc(items, func(i pickItem) bool { return i.checked }), 0) // (on what it's on)
	return nil
}

// setAgent: session's what now value (told as name)
func (m *model) setAgent(session, what, value, name string) tea.Cmd {
	sh := m.sh
	return func() tea.Msg {
		if _, err := sh("agent_set", session, what, value); err != nil {
			return doneMsg{note: "Its " + what + " not changed: " + err.Error(), failed: true}
		}
		return doneMsg{note: "Its " + what + ": " + name}
	}
}

// nextMode: session's agent on the next mode of those shift+tab goes
// through
func (m *model) nextMode(session string) tea.Cmd {
	l := m.live
	if l == nil || l.session != session {
		return nil
	}
	at := slices.IndexFunc(agentModes[:modesCycled], func(i pickItem) bool { return i.value == l.mode })
	next := agentModes[(at+1)%modesCycled]
	return m.setAgent(session, "mode", next.value, next.label)
}

// runningMsg: the daemon's agents, what each runs on, by session
type runningMsg map[string]wire.Info

// askRunning: each second, the row selected an agent's, whatever its tab:
// the daemon asked what its agents run on (not watched for it: watching
// tells it the agent's on screen, its "done" then not notified)
func (m *model) askRunning() tea.Cmd {
	r := m.selected()
	if m.where == nil || m.runningAsked || r == nil || r.Session == "" { // (nil: the demo)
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
	if msg != nil { // (the daemon not answering, restarting say: as last told)
		m.running = msg
	}
}

// runsOn: what the selected row's agent runs on, as the bottom line tells
// it (see viewBottom), when known ("": not, or no agent of the daemon's):
// its model, dim, its effort, by its level (see effortStyle), its mode but
// asking first (see modeStyle), what its session cost, dim, the version of
// its harness installed since it was started, if one was (R: on it)
func (m *model) runsOn() string {
	r := m.selected()
	if r == nil || r.Session == "" {
		return ""
	}
	on := m.running[r.Session]
	model, effort, mode := on.Model, on.Effort, on.Mode
	if l := m.live; l != nil && l.session == r.Session { // (watched: told as it changes)
		model, effort, mode = cmp.Or(l.model, model), cmp.Or(l.effort, effort), cmp.Or(l.mode, mode)
	}
	var told []string
	if model != "" {
		told = append(told, dim.Render(m.modelName(model)))
	}
	if effort != "" && effort != wire.NoEffort {
		told = append(told, effortStyle(effort).Render(effort))
	}
	if i := slices.IndexFunc(agentModes, func(i pickItem) bool { return i.value == mode }); i > 0 {
		told = append(told, modeStyle(mode).Render(strings.ToLower(agentModes[i].label)))
	} else if i < 0 && mode != "" {
		told = append(told, modeStyle(mode).Render(mode))
	}
	if cost := money(on.Cost); cost != "" {
		told = append(told, dim.Render(cost))
	}
	if g := m.limitGauges(); g != "" {
		told = append(told, g)
	}
	if on.Installed != "" {
		told = append(told, yellow.Faint(true).Render("↑ "+on.Installed))
	}
	return strings.Join(told, dim.Render(" · "))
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
