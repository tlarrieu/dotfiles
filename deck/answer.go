package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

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

// answering: the card I'm in: step, its question; sel, the choice under the
// cursor; ticked, a multi choice's; typing: text, for the choice taken.
type answering struct {
	session, id string
	step, sel   int
	ticked      map[int]bool
	answers     map[string]string
	typing      bool
	text        textarea.Model
	fitted      string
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
// (Bash(curl …)), or a mode for the session; "": none.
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

func (m *model) openAnswer(session string, r *agentRequest) {
	m.answer = &answering{session: session, id: r.ID, ticked: map[int]bool{}, answers: map[string]string{}}
	if !m.detailShown() {
		m.detailFull, m.answer.back = true, true
	}
	m.setTab(tabAgent)
	m.note = ""
}

// answerKey: esc leaves the card, the request stays pending.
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
		a.text.SetHeight(promptLines) // as ask.update: its first line kept in sight
		var cmd tea.Cmd
		a.text, cmd = a.text.Update(msg)
		fit(&a.text, &a.fitted)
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
	case "h":
		m.toggleTools()
	case "pgup", "pgdown":
		m.detailScroll(k == "pgup", max(m.listHeight()/2, 1))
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
		a.typing, a.text, a.fitted = true, promptInput(c.typing), ""
		return a.text.Focus()
	}
	return m.take(r, a, c, "")
}

// take: text is what was typed for c. A question's answer is written once all
// of them are answered.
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

// requestCard: nil when none is pending.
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
		lines = append(lines, bold.Render("Ready to code? Its plan"), "")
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
		more, short := restAsked(r, inner, m.toolsOpen)
		change, cut := changeAsked(r, inner, m.toolsOpen)
		lines = append(append(lines, more...), change...)
		if short || cut {
			lines = append(lines, dim.Render("  h to show it whole"))
		}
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
		if a != nil && a.typing && i == a.sel {
			lines = append(lines, a.field(label, line, inner)...)
			continue
		}
		lines = append(lines, line)
	}
	// On its first line: no line of its own, the card as tall once in it
	hint := ""
	switch {
	case m.answered[session] == r.ID:
		hint = "answered, the agent taking it…"
	case a == nil && m.live != nil && m.live.session == session:
		hint = "i to answer it"
	case a == nil:
		hint = "i to answer it (its terminal can too)"
	}
	if hint != "" {
		if ansi.Strip(lines[0]) != "" {
			hint = " · " + hint
		}
		lines[0] = cut(lines[0]+dim.Render(hint), inner)
	}
	return cardBoxIn(lines, width, accent.Faint(true)) // waiting on me: its border in the accent
}

// fieldRoom: the least cells to type in after a choice's label
const fieldRoom = 20

// field: a choice being typed: after its label, or under it (line: as drawn)
// where that leaves too little room
func (a *answering) field(label, line string, inner int) []string {
	lead := label + "  "
	after := inner-w(lead) >= max(fieldRoom, w(a.text.Placeholder)+1)
	indent := 3 // past the number
	if after {
		indent = w(lead)
	}
	a.text.SetPromptFunc(indent, func(i int) string {
		if after && i == 0 {
			return accent.Render(lead)
		}
		return strings.Repeat(" ", indent)
	})
	a.text.SetWidth(max(inner, indent+1))
	fit(&a.text, &a.fitted)
	styleCursor(&a.text)
	rows := strings.Split(a.text.View(), "\n")
	if !after {
		return append([]string{line}, rows...)
	}
	for i := range rows {
		rows[i] = shade(cut(rows[i], inner), inner, cursorRow)
	}
	return rows
}

// changeLines: how many lines of a change its request shows, per side, until
// h unfolds it.
const changeLines = 20

type askedEdit struct {
	Old string `json:"old_string"`
	New string `json:"new_string"`
	All bool   `json:"replace_all"`
}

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

// changeAsked: whole: all of it, long lines wrapped; else short tells whether
// some is left out
func changeAsked(r *agentRequest, width int, whole bool) (out []string, short bool) {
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
				out, short = append(out, dim.Render(fmt.Sprintf("  … +%d lines", len(lines)-i))), true
				break
			}
			short = short || w(sign+" "+l) > width
			out = append(out, style.Render(cut(sign+" "+l, width)))
		}
	}
	for _, e := range editsAsked(r) {
		out = append(out, "")
		if e.All {
			out = append(out, yellow.Render("every occurrence:"))
		}
		side(e.Old, "-", red)
		side(e.New, "+", green)
	}
	return out, short
}

// toolAsk: as its terminal tells it; else its input, compact.
func toolAsk(r *agentRequest) string {
	in, k := askedOf(r)
	if k == "" {
		return string(r.Input)
	}
	s := in[k].(string)
	if d, ok := in["description"].(string); ok && d != "" {
		return s + "\n" + d
	}
	return s
}

// askedOf: main: the field telling the most ("": none)
func askedOf(r *agentRequest) (in map[string]any, main string) {
	_ = json.Unmarshal(r.Input, &in)
	for _, k := range []string{"command", "file_path", "url", "pattern", "path"} {
		if s, ok := in[k].(string); ok && s != "" {
			return in, k
		}
	}
	return in, ""
}

// restAsked: the fields toolAsk and changeAsked don't tell: what I allow may
// hang on one (out of the sandbox, a method, a body). whole, short: as
// changeAsked's
func restAsked(r *agentRequest, width int, whole bool) (out []string, short bool) {
	in, main := askedOf(r)
	if main == "" {
		return nil, false
	}
	told := []string{main}
	if d, ok := in["description"].(string); ok && d != "" {
		told = append(told, "description")
	}
	switch r.Tool {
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
		if slices.Contains(told, k) || v == nil || v == false && !strings.HasPrefix(r.Tool, "mcp__") {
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
			out = append(out, dim.Render(l))
		}
	}
	return out, short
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
