package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"deck/clean"
	"deck/files"
	"deck/source"
)

// What an agent asks of me (a permission, its questions, a plan to approve),
// answered here as in its terminal. Claude's PermissionRequest hook writes
// the request to requestsDir and awaits deck's answer beside it.

// agentRequest: what claude-ask wrote: its id, tool, input, and Claude's
// rules to stop asking (its "don't ask again").
type agentRequest struct {
	ID    string          `json:"id"`
	Tool  string          `json:"tool"`
	Input json.RawMessage `json:"input"`
	Rules json.RawMessage `json:"rules"`
}

type question struct {
	Question, Header string
	Options          []struct{ Label, Description string }
	MultiSelect      bool `json:"multiSelect"`
}

// answering: the card I'm in: the request's id, the question on (its step),
// the choice under the cursor, those ticked (a multi choice), the answers so
// far. Typing: what's typed for the choice taken (a reason, feedback, an
// answer of my own).
type answering struct {
	session, id string
	step, sel   int
	ticked      map[int]bool
	answers     map[string]string
	typing      bool
	text        textarea.Model
	back        bool // opened in a narrow window: the details full, the list again after
}

func requestsDir() string { return filepath.Join(filepath.Dir(source.AgentsDir()), "agent-requests") }

// readRequest: session's request pending (nil: none)
func readRequest(session string) *agentRequest {
	data, err := os.ReadFile(filepath.Join(requestsDir(), session))
	if err != nil {
		return nil
	}
	var r agentRequest
	if clean.Unmarshal(data, &r) != nil || r.ID == "" { // its tool's input: maybe others' text, quoted
		return nil
	}
	return &r
}

// gotRequest: session's request as read (nil: none, answered or gone)
func (m *model) gotRequest(session string, r *agentRequest) {
	if r == nil {
		delete(m.requests, session)
		delete(m.answered, session)
		if a := m.answer; a != nil && a.session == session { // answered in its terminal
			m.answer = nil
		}
		return
	}
	m.requests[session] = r
}

func (r *agentRequest) questions() []question {
	var in struct{ Questions []question }
	if r.Tool == "AskUserQuestion" {
		_ = json.Unmarshal(r.Input, &in)
	}
	return in.Questions
}

// choice: a choice the card offers, typing what (its placeholder: "": not)
type choice struct{ label, typing string }

func (m *model) choices(r *agentRequest, a *answering) []choice {
	switch {
	case r.Tool == "ExitPlanMode":
		return []choice{{"Yes, and auto-accept edits", ""}, {"Yes, and manually approve edits", ""},
			{"No, keep planning", "what to change"}}
	case r.Tool == "AskUserQuestion":
		qs := r.questions()
		if len(qs) == 0 {
			return nil
		}
		q := qs[min(a.step, len(qs)-1)]
		var out []choice
		for _, o := range q.Options {
			out = append(out, choice{o.Label, ""})
		}
		return append(out, choice{"Other", "your answer"})
	}
	out := []choice{{"Yes", ""}}
	if rule := ruleText(r.Rules); rule != "" {
		out = append(out, choice{"Yes, and don't ask again for " + rule, ""})
	}
	return append(out, choice{"No, and tell it what to do instead", "what to do instead (optional)"})
}

// ruleText: Claude's rules to stop asking, as its terminal words them
// (Bash(curl …)). A mode: its name; "": none.
func ruleText(raw json.RawMessage) string {
	var rules []struct {
		Type  string
		Mode  string
		Rules []struct {
			ToolName    string `json:"toolName"`
			RuleContent string `json:"ruleContent"`
		}
	}
	_ = json.Unmarshal(raw, &rules)
	var out []string
	for _, r := range rules {
		switch r.Type {
		case "addRules":
			for _, x := range r.Rules {
				if x.RuleContent == "" {
					out = append(out, x.ToolName)
				} else {
					out = append(out, x.ToolName+"("+x.RuleContent+")")
				}
			}
		case "setMode":
			out = append(out, "this session ("+r.Mode+")")
		}
	}
	return strings.Join(out, ", ")
}

// openAnswer: i on a row whose agent asks something: its card's choices
// live.
func (m *model) openAnswer(session string, r *agentRequest) {
	m.answer = &answering{session: session, id: r.ID, ticked: map[int]bool{}, answers: map[string]string{}}
	if !m.detailShown() {
		m.detailFull, m.answer.back = true, true
	}
	m.setTab(tabAgent)
	m.note = ""
}

// answerKey: a key in the request's card: ↑/↓ (j, k) through its choices, a
// digit takes that one at once, enter takes it (space: ticks a multi
// choice). One to type for: typed, then enter. esc: out of the typing, else
// of the card (the request still pending).
func (m *model) answerKey(msg tea.KeyMsg) tea.Cmd {
	a := m.answer
	r := m.requests[a.session]
	if r == nil || r.ID != a.id {
		m.answer = nil
		return nil
	}
	cs := m.choices(r, a)
	k := msg.String()
	if len(cs) == 0 { // a question asked without one: its terminal answers it
		if k == "esc" {
			m.leaveAnswer()
		}
		return nil
	}
	if a.typing {
		switch k {
		case "esc":
			a.typing = false
			return nil
		case "enter":
			return m.take(r, a, cs[a.sel], strings.TrimSpace(a.text.Value()))
		}
		var cmd tea.Cmd
		a.text, cmd = a.text.Update(msg)
		return cmd
	}
	switch k {
	case "esc":
		m.leaveAnswer()
	case "down", "j", "ctrl+n":
		a.sel = min(a.sel+1, len(cs)-1)
	case "up", "k", "ctrl+p":
		a.sel = max(a.sel-1, 0)
	case " ", "space":
		if qs := r.questions(); len(qs) > 0 && qs[a.step].MultiSelect && cs[a.sel].typing == "" {
			if a.ticked[a.sel] { // none ticked: the one under the cursor
				delete(a.ticked, a.sel)
			} else {
				a.ticked[a.sel] = true
			}
		}
	case "pgup", "pgdown": // a long plan: scrolled
		for range max(m.listHeight()/2, 1) {
			if k == "pgup" {
				m.detailUp()
			} else {
				m.detailDown()
			}
		}
	case "enter":
		return m.choose(r, a, cs)
	default:
		if n := int(k[0] - '1'); len(k) == 1 && n >= 0 && n < len(cs) {
			a.sel = n
			return m.choose(r, a, cs)
		}
	}
	return nil
}

func (m *model) choose(r *agentRequest, a *answering, cs []choice) tea.Cmd {
	c := cs[a.sel]
	if c.typing != "" {
		a.typing, a.text = true, promptInput(c.typing)
		a.text.Prompt = ""
		a.text.SetPromptFunc(2, func(int) string { return "  " })
		return a.text.Focus()
	}
	return m.take(r, a, c, "")
}

// take: c taken (text: what was typed for it). The answer is written for
// claude-ask; a question's, once all of them are answered.
func (m *model) take(r *agentRequest, a *answering, c choice, text string) tea.Cmd {
	var decision map[string]any
	switch r.Tool {
	case "ExitPlanMode":
		mode := map[int]string{0: "acceptEdits", 1: "default"}[a.sel]
		if mode == "" {
			decision = deny(cmp.Or(text, "Keep planning"))
		} else {
			decision = map[string]any{"behavior": "allow", "updatedInput": r.Input,
				"updatedPermissions": []map[string]string{{"type": "setMode", "mode": mode, "destination": "session"}}}
		}
	case "AskUserQuestion":
		qs := r.questions()
		q := qs[a.step]
		answer := c.label
		if c.typing != "" {
			answer = text
		}
		if q.MultiSelect && c.typing == "" {
			var picked []string
			for i, o := range q.Options {
				if a.ticked[i] || i == a.sel && len(a.ticked) == 0 {
					picked = append(picked, o.Label)
				}
			}
			answer = strings.Join(picked, ", ")
		}
		a.answers[q.Question] = answer
		if a.step+1 < len(qs) {
			a.step, a.sel, a.ticked, a.typing = a.step+1, 0, map[int]bool{}, false
			return nil
		}
		var in map[string]any
		_ = json.Unmarshal(r.Input, &in)
		in["answers"] = a.answers
		decision = map[string]any{"behavior": "allow", "updatedInput": in}
	default:
		switch {
		case c.typing != "":
			decision = deny(cmp.Or(text, "The user said no"))
		case strings.HasPrefix(c.label, "Yes, and"):
			decision = map[string]any{"behavior": "allow", "updatedPermissions": r.Rules}
		default:
			decision = map[string]any{"behavior": "allow"}
		}
	}
	m.leaveAnswer()
	if l := m.live; l != nil && l.session == a.session { // the daemon's: through it
		data, _ := json.Marshal(decision)
		m.answered[a.session] = a.id
		session, id, sh := a.session, a.id, m.sh
		return func() tea.Msg {
			_, err := sh("agent_answer", session, id, string(data))
			return answerSentMsg{session, id, err}
		}
	}
	if err := writeAnswer(a.session, a.id, decision); err != nil {
		m.failed("Not answered: %v", err)
		return nil
	}
	m.answered[a.session] = a.id
	return nil
}

type answerSentMsg struct {
	session, id string
	err         error
}

func (m *model) gotAnswerSent(msg answerSentMsg) {
	if msg.err == nil {
		return
	}
	if m.answered[msg.session] == msg.id { // to answer again, if it asks still
		delete(m.answered, msg.session)
	}
	m.failed("Not answered: %v", msg.err)
}

func (m *model) leaveAnswer() {
	if m.answer != nil && m.answer.back {
		m.detailFull = false
	}
	m.answer = nil
}

func deny(message string) map[string]any {
	return map[string]any{"behavior": "deny", "message": message}
}

func writeAnswer(session, id string, decision map[string]any) error {
	data, err := json.Marshal(map[string]any{"id": id, "decision": decision})
	if err != nil {
		return err
	}
	return files.Write(filepath.Join(requestsDir(), session+".answer"), data, 0o600)
}

// requestCard: session's request, a card under its transcript: what it asks,
// then its choices (the cursor's shaded once I'm in it), else how to answer
// it ("": none pending).
func (m *model) requestCard(session string, width int) []string {
	r := m.requests[session]
	if r == nil {
		return nil
	}
	inner := max(width-4, 1)
	a := m.answer
	if a != nil && (a.session != session || a.id != r.ID) {
		a = nil
	}
	var lines []string
	step := &answering{ticked: map[int]bool{}}
	if a != nil {
		step = a
	}
	switch r.Tool {
	case "ExitPlanMode":
		var in struct{ Plan string }
		_ = json.Unmarshal(r.Input, &in)
		lines = append(lines, bold.Render("Ready to code? Its plan:"), "")
		lines = append(lines, markdown(in.Plan, inner, plain())...)
	case "AskUserQuestion":
		qs := r.questions()
		if len(qs) == 0 {
			return nil
		}
		q := qs[min(step.step, len(qs)-1)]
		head := q.Header
		if len(qs) > 1 {
			head = fmt.Sprintf("%s · %d/%d", head, step.step+1, len(qs))
		}
		lines = append(lines, dim.Render(head))
		lines = append(lines, wrap(q.Question, inner, bold)...)
	default:
		lines = append(lines, bold.Render("Wants to use "+r.Tool))
		lines = append(lines, wrap(toolAsk(r), inner, plain())...)
		lines = append(lines, changeAsked(r, inner)...)
	}
	lines = append(lines, cardRule)
	cs := m.choices(r, step)
	qs := r.questions()
	for i, c := range cs {
		label := fmt.Sprintf("%d. %s", i+1, c.label)
		if len(qs) > 0 && qs[step.step].MultiSelect && c.typing == "" {
			mark := "[ ] "
			if step.ticked[i] {
				mark = "[x] "
			}
			label = fmt.Sprintf("%d. %s%s", i+1, mark, c.label)
		}
		if len(qs) > 0 && i < len(qs[step.step].Options) {
			if d := qs[step.step].Options[i].Description; d != "" {
				label += dim.Render("  " + d)
			}
		}
		line := cut(label, inner)
		if a != nil && i == a.sel {
			line = shade(accent.Render(cut(label, inner)), inner, cursorRow)
		}
		lines = append(lines, line)
		if a != nil && a.typing && i == a.sel {
			a.text.SetWidth(max(inner-2, 1))
			lines = append(lines, strings.Split(a.text.View(), "\n")...)
		}
	}
	switch {
	case m.answered[session] == r.ID:
		lines = append(lines, "", dim.Render("answered, the agent taking it…"))
	case a == nil:
		how := "i to answer it (its terminal can too)"
		if m.live != nil && m.live.session == session {
			how = "i to answer it"
		}
		lines = append(lines, "", dim.Render(how))
	}
	return cardBoxIn(lines, width, accent.Faint(true)) // waiting on me: its border in the accent
}

// changeLines: how many lines of a change its request shows, per side.
const changeLines = 20

type askedEdit struct {
	Old string `json:"old_string"`
	New string `json:"new_string"`
}

// editsAsked: the edits r asks for. A file written: all of it new. Another
// tool: none.
func editsAsked(r *agentRequest) []askedEdit {
	var in struct {
		askedEdit
		Edits   []askedEdit
		Content string
	}
	_ = json.Unmarshal(r.Input, &in)
	edits := in.Edits
	switch r.Tool {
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

func changeAsked(r *agentRequest, width int) []string {
	var out []string
	side := func(text, sign string, style lipgloss.Style) {
		if text == "" {
			return
		}
		lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(text, "\t", "    "), "\n"), "\n")
		for i, l := range lines {
			if i == changeLines && len(lines) > changeLines+1 {
				out = append(out, dim.Render(fmt.Sprintf("  … +%d lines", len(lines)-i)))
				break
			}
			out = append(out, style.Render(cut(sign+" "+l, width)))
		}
	}
	for _, e := range editsAsked(r) {
		out = append(out, "")
		side(e.Old, "-", red)
		side(e.New, "+", green)
	}
	return out
}

// toolAsk: what a tool wants, as its terminal tells it: a command, a file, a
// page; else its input, compact
func toolAsk(r *agentRequest) string {
	var in map[string]any
	_ = json.Unmarshal(r.Input, &in)
	for _, k := range []string{"command", "file_path", "url", "pattern", "path"} {
		if s, ok := in[k].(string); ok && s != "" {
			if d, ok := in["description"].(string); ok && d != "" {
				return s + "\n" + d
			}
			return s
		}
	}
	return string(r.Input)
}

func (m *model) answerKeys() [][2]string {
	a := m.answer
	if a.typing {
		return [][2]string{{"enter", "send"}, {"esc", "back to the choices"}}
	}
	keys := [][2]string{{"↑/↓", "choose"}, {"1-9", "pick"}, {"enter", "take it"}}
	if r := m.requests[a.session]; r != nil {
		if qs := r.questions(); a.step < len(qs) && qs[a.step].MultiSelect {
			keys = append(keys, [2]string{"space", "tick (several)"})
		}
	}
	return append(keys, [2]string{"esc", "leave it pending"})
}
