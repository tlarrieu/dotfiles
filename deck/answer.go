package main

import (
	"cmp"
	"deck/clean"
	"deck/files"
	"deck/source"
	"deck/theme"
	"deck/ui"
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

// answering: the card I'm in: step, its question (past the last: my answers,
// to send); typing: text, for the choice taken.
type answering struct {
	session, id string
	step        int
	*reply      // the step's
	replies     []reply
	typing      bool
	text        textarea.Model
	ui.BoxScroll
	back bool // opened in a narrow window: the details full, the list again after
}

// reply: a question's, kept as I move to another: sel, the choice under the
// cursor; ticked, those taken (one at most, but for a multi choice's); other,
// typed.
type reply struct {
	sel    int
	ticked map[int]bool
	other  string
}

func newAnswering(session string, r *agentRequest) *answering {
	a := &answering{session: session, id: r.ID}
	steps := 1
	if n := len(r.questions()); n > 1 {
		steps = n + 1
	}
	for range steps {
		a.replies = append(a.replies, reply{ticked: map[int]bool{}})
	}
	a.goTo(0)
	return a
}

func (a *answering) goTo(step int) {
	a.step = min(max(step, 0), len(a.replies)-1)
	a.reply, a.typing = &a.replies[a.step], false
}

// asked: the step's question (nil: not one)
func (a *answering) asked(r *agentRequest) *question {
	if qs := r.questions(); a.step < len(qs) {
		return &qs[a.step]
	}
	return nil
}

// answer: "": none yet
func (p *reply) answer(q question) string {
	var out []string
	for i, o := range q.Options {
		if p.ticked[i] {
			out = append(out, o.Label)
		}
	}
	if p.other != "" {
		out = append(out, p.other)
	}
	return strings.Join(out, ", ")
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
		q := a.asked(r)
		if q == nil {
			return []choice{{"Send these answers", ""}}
		}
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

func (m *model) answeringOf(session string, r *agentRequest) *answering {
	if a := m.left[session]; a != nil && a.id == r.ID {
		return a
	}
	return newAnswering(session, r)
}

func (m *model) openAnswer(session string, r *agentRequest) {
	m.answer = m.answeringOf(session, r)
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
		a.text.SetHeight(ui.AllRows)
		var cmd tea.Cmd
		a.text, cmd = a.text.Update(msg)
		ui.Fit(&a.text)
		return cmd
	}
	switch k {
	case "esc":
		m.leaveAnswer()
	case "down", "j", "ctrl+n":
		a.sel = min(a.sel+1, len(cs)-1)
	case "up", "k", "ctrl+p":
		a.sel = max(a.sel-1, 0)
	case "right", "tab":
		a.goTo(a.step + 1)
	case "left", "shift+tab":
		a.goTo(a.step - 1)
	case " ", "space":
		if q := a.asked(r); q != nil && q.MultiSelect && cs[a.sel].typing == "" {
			a.tick()
		}
	case "h":
		m.toggleTools()
	case "pgup", "pgdown":
		m.detailScroll(k == "pgup", max(m.listHeight()/2, 1))
	case "enter":
		return m.choose(r, a, cs)
	default:
		if n := ui.PickDigit(k); n >= 0 && n < len(cs) {
			a.sel = n
			if q := a.asked(r); q != nil && q.MultiSelect && cs[n].typing == "" {
				a.tick()
				return nil
			}
			return m.choose(r, a, cs)
		}
	}
	return nil
}

func (p *reply) tick() {
	if p.ticked[p.sel] {
		delete(p.ticked, p.sel)
	} else {
		p.ticked[p.sel] = true
	}
}

func (m *model) choose(r *agentRequest, a *answering, cs []choice) tea.Cmd {
	c := cs[a.sel]
	if c.typing != "" {
		a.typing, a.text, a.BoxScroll = true, ui.NewInput(c.typing), ui.BoxScroll{}
		a.text.SetValue(a.other)
		return a.text.Focus()
	}
	return m.take(r, a, c, "")
}

// take: text is what was typed for c. Several questions' answers are sent from
// the step past the last, once all are answered.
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
		if q := a.asked(r); q != nil {
			switch {
			case c.typing != "":
				a.other = text
				if text == "" { // Other dropped
					a.typing = false
					return nil
				}
				if !q.MultiSelect {
					clear(a.ticked)
				}
			case !q.MultiSelect:
				a.ticked, a.other = map[int]bool{a.sel: true}, ""
			case a.answer(*q) == "": // none ticked: the one under the cursor
				a.ticked[a.sel] = true
			}
			if len(qs) > 1 {
				a.goTo(a.step + 1)
				return nil
			}
		}
		answers := map[string]string{}
		for i, q := range qs {
			answer := a.replies[i].answer(q)
			if answer == "" {
				a.goTo(i)
				return nil
			}
			answers[q.Question] = answer
		}
		var in map[string]any
		_ = json.Unmarshal(r.Input, &in)
		in["answers"] = answers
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
	a := m.answer
	if a == nil {
		return
	}
	if a.back {
		m.detailFull = false
	}
	a.back, a.typing = false, false
	m.left[a.session], m.answer = a, nil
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
	step := a
	if a == nil {
		step = m.answeringOf(session, r)
	}
	switch r.Tool {
	case "ExitPlanMode":
		var in struct{ Plan string }
		_ = json.Unmarshal(r.Input, &in)
		lines = append(lines, theme.Bold.Render("Ready to code? Its plan"), "")
		lines = append(lines, ui.Markdown(in.Plan, inner, theme.Plain())...)
	case "AskUserQuestion":
		qs := r.questions()
		if len(qs) == 0 {
			return nil
		}
		q := step.asked(r)
		if q == nil {
			lines = append(lines, theme.Dim.Render("Your answers"))
			for i, q := range qs {
				lines = append(lines, ui.Wrap(q.Question, inner, theme.Bold)...)
				if answer := step.replies[i].answer(q); answer != "" {
					lines = append(lines, ui.Wrap(answer, inner, theme.Plain())...)
				} else {
					lines = append(lines, theme.Yellow.Render(ui.Cut("not answered yet", inner)))
				}
			}
			break
		}
		head := q.Header
		if len(qs) > 1 {
			head = fmt.Sprintf("%s · %d/%d", head, step.step+1, len(qs))
		}
		lines = append(lines, theme.Dim.Render(head))
		lines = append(lines, ui.Wrap(q.Question, inner, theme.Bold)...)
	default:
		lines = append(lines, theme.Bold.Render("Wants to use "+r.Tool))
		lines = append(lines, ui.Wrap(toolAsk(r), inner, theme.Plain())...)
		more, short := restAsked(r, inner, m.toolsOpen)
		change, cut := changeAsked(r, inner, m.toolsOpen)
		lines = append(append(lines, more...), change...)
		if short || cut {
			lines = append(lines, theme.Dim.Render("  h to show it whole"))
		}
	}
	cs := m.choices(r, step)
	q := step.asked(r)
	edge := theme.Accent.Faint(true) // waiting on me: its border in the accent
	if a != nil {
		edge = theme.BoxLit
	}
	several := ""
	if q != nil && q.MultiSelect {
		several = " " + ui.PickSeveral(edge) + " "
	}
	lines = append(lines, ui.CardRule+several)
	for i, c := range cs {
		on := a != nil && i == a.sel
		multi, taken, note := false, false, ""
		if q != nil {
			multi = q.MultiSelect
			taken = step.ticked[i] || c.typing != "" && step.other != ""
			if i < len(q.Options) {
				note = q.Options[i].Description
			} else {
				note = strings.Join(strings.Fields(step.other), " ")
			}
			if taken && !multi {
				note = strings.TrimSpace("now  " + note)
			}
		}
		head := ui.PickNumber(i) + ui.PickMark(multi, taken, on)
		label := ui.Cut(c.label, max(inner-ui.Width(head), 1))
		if on {
			label = theme.Accent.Render(label)
		}
		line := head + label
		if note != "" {
			line = ui.Cut(line+theme.Dim.Render("  "+note), inner)
		}
		if on || multi && taken {
			line = ui.Shade(line, inner, theme.CursorRow)
		}
		if on && a.typing {
			lines = append(lines, a.field(head+label, line, inner)...)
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
		lines[0] = ui.Cut(lines[0]+theme.Dim.Render(hint), inner)
	}
	return ui.CardBoxIn(lines, width, edge)
}

// fieldRoom: the least cells to type in after a choice's label
const fieldRoom = 20

// field: a choice being typed: after its label (styled), or under it (line: as drawn)
// where that leaves too little room
func (a *answering) field(label, line string, inner int) []string {
	lead := label + "  "
	after := inner-ui.Width(lead) >= max(fieldRoom, ui.Width(a.text.Placeholder)+1)
	indent := 4 // past the number and the hexagon
	if after {
		indent = ui.Width(lead)
	}
	a.text.SetPromptFunc(indent, func(i int) string {
		if after && i == 0 {
			return lead
		}
		return strings.Repeat(" ", indent)
	})
	a.text.SetWidth(max(inner, indent+1))
	ui.Fit(&a.text)
	ui.StyleCursor(&a.text)
	rows := a.BoxScroll.Shown(&a.text)
	if !after {
		return append([]string{line}, rows...)
	}
	for i := range rows {
		rows[i] = ui.Shade(ui.Cut(rows[i], inner), inner, theme.CursorRow)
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
				out, short = append(out, theme.Dim.Render(fmt.Sprintf("  … +%d lines", len(lines)-i))), true
				break
			}
			short = short || ui.Width(sign+" "+l) > width
			out = append(out, style.Render(ui.Cut(sign+" "+l, width)))
		}
	}
	for _, e := range editsAsked(r) {
		out = append(out, "")
		if e.All {
			out = append(out, theme.Yellow.Render("every occurrence:"))
		}
		side(e.Old, "-", theme.Red)
		side(e.New, "+", theme.Green)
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
			out = append(out, theme.Dim.Render(l))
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
		if q := a.asked(r); q != nil && q.MultiSelect {
			keys = [][2]string{{"↑/↓", "choose"}, {"1-9/space", "tick (several)"}, {"enter", "take them"}}
		}
	}
	if len(a.replies) > 1 {
		keys = append(keys, [2]string{"←/→", "previous, next question"})
	}
	return append(keys, [2]string{"esc", "leave it pending"})
}
