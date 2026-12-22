package main

import (
	"encoding/json"
	"fmt"
	"regexp"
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
// next one), its effort (E, /effort). Told on its prompt box's bottom
// border (see settledCard)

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
// /effort, alone (value "": to pick) or with what it's to be
func setting(text string) (what, value string, ok bool) {
	name, value, _ := strings.Cut(text, " ")
	switch name {
	case "/model", "/mode", "/effort":
		return name[1:], strings.TrimSpace(value), true
	}
	return "", "", false
}

// agentOptions: what session's agent can be told, as the daemon says
func agentOptions(sh func(string, ...string) (string, error), session string) (wire.Reply, error) {
	var r wire.Reply
	out, err := sh("agent_options", session)
	if err == nil {
		err = clean.Unmarshal([]byte(out), &r)
	}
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
	switch {
	case r == nil || r.Session == "":
		m.say("No agent there")
		return nil
	case !agents.InDaemon(r.Session):
		m.say("Its agent is in a terminal: set there (T: take it over)")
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
		m.warn("The agent on %s: can't tell its %ss: %v", msg.row.Label(), msg.what, msg.err)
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
			m.say("Its model, %s, takes no effort (m: another model)", modelName(info.Model))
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

// settledCard: a prompt box's card, what its agent runs on told on its
// bottom left, when known: its model, dim, its effort, by its level (see
// effortStyle), its mode but asking first (see modeStyle)
func (m *model) settledCard(session string, card []string, width int, edge lipgloss.Style) []string {
	l := m.live
	if l == nil || l.session != session || len(card) == 0 {
		return card
	}
	var told []string
	if l.model != "" {
		told = append(told, dim.Render(modelName(l.model)))
	}
	if l.effort != "" && l.effort != wire.NoEffort {
		told = append(told, effortStyle(l.effort).Render(l.effort))
	}
	if i := slices.IndexFunc(agentModes, func(i pickItem) bool { return i.value == l.mode }); i > 0 {
		told = append(told, modeStyle(l.mode).Render(strings.ToLower(agentModes[i].label)))
	} else if i < 0 && l.mode != "" {
		told = append(told, modeStyle(l.mode).Render(l.mode))
	}
	if label := strings.Join(told, dim.Render(" · ")); label != "" && w(label)+6 <= width {
		card = slices.Clone(card)
		card[len(card)-1] = cardFoot(label, width, edge)
	}
	return card
}

// modelName: a model's id, short: us.anthropic.claude-opus-5-6-20261001-v1:0,
// opus-5-6
func modelName(id string) string {
	if _, rest, ok := strings.Cut(id, "claude-"); ok {
		id = rest
	}
	return modelDate.ReplaceAllString(id, "")
}

var modelDate = regexp.MustCompile(`(-\d{8})?(-v\d+(:\d+)?)?(\[\w+\])?$`)

// toolInput: a tool's input, cleaned (others' text, maybe)
func toolInput(name string, input json.RawMessage) *agentRequest {
	return liveRequest(&wire.Ask{Tool: name, Input: input})
}
