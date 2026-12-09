package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"deck/board"
)

// A Sentry issue's detail pane, its Issue tab: what its row knows (see
// board.Issue), then its latest event, fetched as the pane opens on it
// (sentry_issue_event, lib/sentry.sh): its frames in my code, innermost
// first, the first one where it was raised; its release, environment

// issueEvent: an issue's latest event, as sentry_issue_event tells it
type issueEvent struct {
	Tags struct {
		Release, Environment string
	}
	Exceptions []struct { // the one raised (the issue's), then its causes
		Type, Value string
		Frames      []frame // in my code, innermost first
	}

	fetched
}

type frame struct {
	File     string
	Line     int
	Function string
	Context  []codeLine // its code around its line, as Sentry has it
}

// codeLine: a line of a frame's code, its number
type codeLine struct {
	Line int
	Code string
}

// issueFresh: how long an issue's event holds, while shown (one comes in
// often: the last one changes little)
const issueFresh = 5 * time.Minute

type issueMsg struct {
	id  string
	ev  *issueEvent
	err string
}

// fetchIssue: fetches the selected issue's latest event, when the pane
// shows it and it's missing or stale (nil otherwise)
func (m *model) fetchIssue(r *board.Row) tea.Cmd {
	id := r.Issue.ID
	key := board.IssueKey(id)
	var f *fetched
	if ev := m.issues[id]; ev != nil {
		f = &ev.fetched
	}
	if !m.toFetch(key, f, issueFresh) {
		return nil
	}
	m.fetching[key] = true
	sh := m.sh
	return func() tea.Msg {
		out, err := sh("sentry_issue_event", id)
		if err != nil {
			return issueMsg{id: id, err: "Could not fetch its latest event from Sentry: " + firstLine(cmp.Or(out, err.Error()))}
		}
		var ev issueEvent
		if err := json.Unmarshal([]byte(out), &ev); err != nil {
			return issueMsg{id: id, err: "Sentry's answer made no sense: " + err.Error()}
		}
		return issueMsg{id: id, ev: &ev}
	}
}

func (m *model) gotIssue(msg issueMsg) {
	delete(m.fetching, board.IssueKey(msg.id))
	if msg.err != "" {
		ev := m.issues[msg.id]
		if ev == nil {
			ev = &issueEvent{}
			m.issues[msg.id] = ev
		}
		ev.failed(msg.err, m.now)
		return
	}
	msg.ev.at = m.now
	m.issues[msg.id] = msg.ev
}

// issuePane: the detail pane of a Sentry issue's row: its Issue tab, and
// its agent's (see agentTab) once one is on it, on pills as the others'
// (see viewDetail)
func (m *model) issuePane(r *board.Row, width, height int) string {
	return m.pane(r, "Issue", func() []string {
		return issueTab(r, m.issues[r.Issue.ID], width, m.now, m.spin.View())
	}, width, height)
}

// issueFrames: the frames shown, at most (the others counted)
const issueFrames = 5

// issueTab: what the issue is about, first: its level, substatus,
// priority, whose; how often, since when, where. Then its exception, its
// message; where it was raised (the file first: whose code it is), the
// frames leading there; its causes
func issueTab(r *board.Row, ev *issueEvent, width int, now time.Time, spin string) []string {
	is := r.Issue
	var out []string
	// Its facts, a card (see cardBox), as a ticket's: a cell in from its
	// border
	inner := max(width-4, 1)

	// First, the exception's class, as Sentry names it, atop the card, a
	// rule under it: its namespace dimmed (cut from the left, too long),
	// its last name strong
	name, module := cmp.Or(is.Type, "Unknown error"), ""
	if i := strings.LastIndex(name, "::"); i >= 0 {
		name, module = name[i+2:], name[:i+2]
	}
	class := bold.Render(cut(name, inner))
	if module != "" && w(name) < inner {
		class = dim.Render(cutLeft(module, inner-w(name))) + class
	}
	title := []string{class, cardRule}
	// Its message, under a rule
	var said []string
	if msg := is.Said(); msg != "" {
		lines := wrap(msg, inner, plain())
		if len(lines) > 6 {
			lines = append(lines[:6], dim.Render("…"))
		}
		said = append(said, lines...)
	}

	// Then the card: its level and substatus, named; its priority by its
	// glyph alone (Linear's); whose: mine, my face in the accent; a team's
	// (#<slug>), a group's glyph dimmed and its slug; someone else's, their
	// face dimmed and their name; no one's, gUnassigned
	sep := dim.Render(" · ")
	var head []string
	for _, name := range []string{strings.ToUpper(is.Level), strings.ToUpper(cmp.Or(is.Substatus, "ongoing"))} {
		if f, ok := faces[name]; ok {
			head = append(head, f.style.Render(f.glyph+" ")+" "+f.style.Render(f.word))
		}
	}
	if f, ok := faces[strings.ToUpper(is.Priority)]; ok {
		head = append(head, f.style.Render(f.glyph+" "))
	}
	switch {
	case is.Assignee == "":
		head = append(head, dim.Render(gUnassigned+" "))
	case is.Assignee == "me":
		head = append(head, accent.Render(gAssignee+" "))
	case strings.HasPrefix(is.Assignee, "#"):
		head = append(head, dim.Render(gReviewTeam+" ")+plain().Render(strings.TrimPrefix(is.Assignee, "#")))
	default:
		head = append(head, dim.Render(gAssignee+" ")+plain().Render(is.Assignee))
	}
	out = append(out, cut(strings.Join(head, sep), inner))

	// How often, since when, where: the values plain, what they are dimmed
	fact := func(parts ...span) { out = append(out, mdWrap(parts, inner, "", "")...) }
	users := []span{lab("no user")}
	if is.Users > 0 {
		users = []span{val(itoa(is.Users)), lab(" " + map[bool]string{true: "user", false: "users"}[is.Users == 1])}
	}
	fact(append([]span{val(itoa(is.Day)), lab(" " + map[bool]string{true: "event", false: "events"}[is.Day == 1] + " today, "),
		val(itoa(is.Events)), lab(" in all, ")}, users...)...)
	fact(lab("first seen "), val(ago(is.First, now)), lab(", last seen "), val(ago(r.Since, now)))
	var where []span
	add := func(parts ...span) {
		if len(where) > 0 {
			where = append(where, lab(", "))
		}
		where = append(where, parts...)
	}
	if ev != nil {
		if e := ev.Tags.Environment; e != "" {
			add(val(e))
		}
		if rel := ev.Tags.Release; rel != "" {
			add(lab("release "), val(rel[:min(len(rel), 7)]))
		}
	}
	if is.Unhandled {
		add(span{"unhandled", yellow, ""})
	}
	if len(where) > 0 {
		fact(where...)
	}
	// The culprit: its last name plain (the job, the action), its
	// namespace dimmed
	if c := is.Culprit; c != "" {
		cut := max(strings.LastIndex(c, "::")+2, strings.LastIndex(c, "/")+1)
		fact(lab(c[:cut]), val(c[cut:]))
	}
	// The pull requests linking it, in its facts' card, under a rule: a
	// line each, its glyph dimmed (Sentry tells no state); then what's
	// said, under another
	if len(is.PRs) > 0 {
		out = append(out, cardRule)
		for _, pr := range is.PRs {
			_, n, _ := strings.Cut(pr, "#")
			out = append(out, cut(prGlyph("")+" #"+n, inner))
		}
	}
	if len(said) > 0 {
		out = append(append(out, cardRule), said...)
	}
	card := append(title, out...)

	// Where, last in the card, under a rule: the frames, the first where it
	// was raised (the event's, else what the issue knows of it); its
	// causes, each under a rule. Its fetch failing, under way: told under
	// the card
	var frames []string
	shown := func(f frame, first bool) {
		at := f.File
		if f.Line > 0 {
			at = fmt.Sprintf("%s:%d", f.File, f.Line)
		}
		style := dim
		if first {
			style = plain()
		}
		frames = append(frames, wrap(at, inner, style)...)
		if f.Function != "" {
			frames = append(frames, dim.Render(cut("  in "+f.Function, inner)))
		}
		if first {
			frames = append(frames, codeLines(f, inner)...)
		}
	}
	var after []string
	switch {
	case ev != nil && ev.err != "":
		if is.File != "" {
			shown(frame{File: is.File, Function: is.Func}, true)
		}
		after = wrap(ev.err, width, red)
	case ev == nil || ev.at.IsZero() && !ev.static:
		if is.File != "" {
			shown(frame{File: is.File, Function: is.Func}, true)
		}
		after = []string{spin + " " + blue.Render("fetching its latest event from Sentry")}
	case len(ev.Exceptions) == 0 || len(ev.Exceptions[0].Frames) == 0:
		if is.File != "" {
			shown(frame{File: is.File, Function: is.Func}, true)
		} else {
			frames = append(frames, dim.Render("No frame in your code"))
		}
	default:
		all := ev.Exceptions[0].Frames
		for i, f := range all[:min(len(all), issueFrames)] {
			shown(f, i == 0)
		}
		if more := len(all) - issueFrames; more > 0 {
			frames = append(frames, dim.Render(fmt.Sprintf("… %d more in your code", more)))
		}
		// Its causes (two at most): each, frames
		for _, e := range ev.Exceptions[1:min(len(ev.Exceptions), 3)] {
			frames = append(frames, cardRule)
			frames = append(frames, wrap("Caused by "+board.LastName(e.Type)+": "+e.Value, inner, dim)...)
			if len(e.Frames) > 0 {
				shown(e.Frames[0], false)
			}
		}
	}
	if len(frames) > 0 {
		card = append(append(card, cardRule), frames...)
	}
	return append(cardBox(card, width), after...) // (its border room enough, as a ticket's)
}

// codeLines: the code around where a frame is (see frame's Context),
// numbered, its own line strong, an accent bar before it; indented as
// little as it can be (each line's common indent left out), cut to fit.
// None known: none
func codeLines(f frame, width int) []string {
	if len(f.Context) == 0 {
		return nil
	}
	codes := make([]string, len(f.Context))
	indent, numW := -1, 0
	for i, c := range f.Context {
		codes[i] = strings.TrimRight(strings.ReplaceAll(c.Code, "\t", "  "), " \r\n")
		if strings.TrimSpace(codes[i]) != "" {
			n := len(codes[i]) - len(strings.TrimLeft(codes[i], " "))
			if indent < 0 || n < indent {
				indent = n
			}
		}
		numW = max(numW, len(itoa(c.Line)))
	}
	out := []string{""}
	for i, c := range f.Context {
		code := codes[i]
		if len(code) >= max(indent, 0) {
			code = code[max(indent, 0):]
		}
		num := fmt.Sprintf("%*d ", numW, c.Line)
		room := max(width-w(num)-2, 1)
		if c.Line == f.Line {
			out = append(out, accent.Render("▌")+" "+plain().Render(num)+bold.Render(cut(code, room)))
		} else {
			out = append(out, "  "+dim.Render(num)+plain().Render(cut(code, room)))
		}
	}
	return append(out, "")
}

// priorityStyle: a Sentry priority's color: high red, medium yellow
func priorityStyle(p string) lipgloss.Style {
	switch p {
	case "high":
		return red
	case "medium":
		return yellow
	}
	return dim
}

// spans: spans rendered on a line
func spans(parts []span) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.style.Render(p.text))
	}
	return b.String()
}

// ago: how long since t ("?" unknown)
func ago(t time.Time, now time.Time) string {
	if t.IsZero() {
		return "?"
	}
	return board.Span(now.Sub(t), false, false) + " ago"
}

// issueHome: frames an agent on the issue starts: its project's clone (the
// main one, of a worktree), in a worktree of its own (see agent-spawn).
// "" (said why): none here
func (m *model) issueHome(r *board.Row) string {
	if r.Home == "" || !dirExists(r.Home) {
		m.say("No clone of %s here for an agent to work in (o: its page on Sentry)", r.Issue.Project)
		return ""
	}
	return m.mainClone(r.Home)
}

// spawnOnIssue: an agent on the issue, on its first prompt, told about it
// (see issueContext), on its row (see board.IssueKey), fresh (see
// spawnFresh: not wherever my checkout happens to be)
func (m *model) spawnOnIssue(r *board.Row, home, prompt string) tea.Cmd {
	return m.spawnFresh(r, home, r.Issue.Short, prompt, "AGENT_PR="+board.IssueKey(r.Issue.ID),
		"AGENT_CONTEXT="+issueContext(r, m.issues[r.Issue.ID]))
}

// investigate (f, on an issue): an agent finding out what it is, whose it
// is, and how to fix it; the one on it already: jumped to (enter's)
func (m *model) investigate(r *board.Row) tea.Cmd {
	if r.Session != "" {
		m.say("An agent is on it already (enter: jump to it, s: prompt it)")
		return nil
	}
	if home := m.issueHome(r); home != "" {
		return m.spawnOnIssue(r, home, investigation(r.Issue, r.URL))
	}
	return nil
}

// promptIssue (s, on an issue with no agent): an agent on it, on my first
// prompt
func (m *model) promptIssue(r *board.Row) tea.Cmd {
	home := m.issueHome(r)
	if home == "" {
		return nil
	}
	return m.openAsk("First prompt for an agent on "+r.Issue.Short, home, func(text string) tea.Cmd {
		return m.spawnOnIssue(r, home, text)
	})
}

// issueContext: what an agent on the issue is told of it, in its system
// prompt: what the row knows, and its latest event's frames when fetched
func issueContext(r *board.Row, ev *issueEvent) string {
	is := r.Issue
	var b strings.Builder
	fmt.Fprintf(&b, "You work on the Sentry issue %s (%s), of the %s project: %s", is.Short, r.URL, is.Project, is.Type)
	if msg := is.Said(); msg != "" {
		fmt.Fprintf(&b, ": %s", msg)
	}
	b.WriteString(".\n")
	if is.File != "" {
		fmt.Fprintf(&b, "It is raised in %s (%s).", is.File, cmp.Or(is.Func, "?"))
	}
	if is.Culprit != "" {
		fmt.Fprintf(&b, " Its culprit: %s.", is.Culprit)
	}
	handled, assignee := "handled", is.Assignee
	if is.Unhandled {
		handled = "unhandled"
	}
	switch assignee {
	case "me":
		assignee = "the user"
	case "":
		assignee = "no one"
	}
	fmt.Fprintf(&b, "\nLevel %s, %s, priority %s, %s; %d events (%d in the last 24 hours), %d users; first seen %s, last seen %s; assigned to %s.\n",
		is.Level, cmp.Or(is.Substatus, "ongoing"), cmp.Or(is.Priority, "unset"), handled,
		is.Events, is.Day, is.Users, is.First.UTC().Format(time.RFC3339), r.Since.UTC().Format(time.RFC3339), assignee)
	if ev != nil && len(ev.Exceptions) > 0 {
		if rel := ev.Tags.Release; rel != "" {
			fmt.Fprintf(&b, "Its latest event: release %s, %s environment.\n", rel, cmp.Or(ev.Tags.Environment, "unknown"))
		}
		b.WriteString("Its frames in the code, innermost first:\n")
		for _, f := range ev.Exceptions[0].Frames[:min(len(ev.Exceptions[0].Frames), 10)] {
			fmt.Fprintf(&b, "- %s:%d in %s\n", f.File, f.Line, f.Function)
		}
	}
	if len(is.PRs) > 0 {
		fmt.Fprintf(&b, "Pull requests linking it (in their description): %s.\n", strings.Join(is.PRs, ", "))
	}
	b.WriteString("When you open a pull request fixing it, write \"Fixes " + is.Short + "\" in its description.\n")
	b.WriteString("Read its events on Sentry for the rest (stack traces, breadcrumbs, tags): the user's prompt is about this issue.")
	return b.String()
}

// investigation: the prompt of an agent investigating an issue
func investigation(is *board.Issue, url string) string {
	frames := ""
	if is.File != "" {
		frames = ", raised in " + is.File
	}
	return fmt.Sprintf("Investigate the Sentry issue %s (%s): %s%s (%s). "+
		"Read its events on Sentry, then find its cause in the code. Tell me what happens and since when "+
		"(a release, a pull request), whether it is my squad's to fix (else whose, by the code's owners), "+
		"and how you would fix it. Change nothing before I agree.",
		is.Short, url, board.IssueTitle(is), frames, cmp.Or(is.Culprit, "no culprit"))
}
