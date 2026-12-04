package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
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
	Date time.Time
	Tags struct {
		Release, Environment, Transaction, Handled string
	}
	Exceptions []struct { // the one raised (the issue's), then its causes
		Type, Value string
		Frames      []frame // in my code, innermost first
	}

	at     time.Time
	err    string
	static bool // the demo's: never fetched
}

type frame struct {
	File     string
	Line     int
	Function string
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
	key := "sentry:" + id
	if !m.detailOpen || m.fetching[key] {
		return nil
	}
	if ev := m.issues[id]; ev != nil && (ev.static || m.now.Sub(ev.at) < issueFresh && ev.err == "" ||
		ev.err != "" && m.now.Sub(ev.at) < detailsFresh/4) {
		return nil
	}
	m.fetching[key] = true
	sh := m.sh
	return func() tea.Msg {
		out, err := sh("sentry_issue_event", id)
		if err != nil {
			return issueMsg{id: id, err: "Could not fetch its latest event from Sentry: " + firstLine(or(out, err.Error()))}
		}
		var ev issueEvent
		if err := json.Unmarshal([]byte(out), &ev); err != nil {
			return issueMsg{id: id, err: "Sentry's answer made no sense: " + err.Error()}
		}
		return issueMsg{id: id, ev: &ev}
	}
}

func (m *model) gotIssue(msg issueMsg) {
	delete(m.fetching, "sentry:"+msg.id)
	if msg.err != "" {
		ev := m.issues[msg.id]
		if ev == nil {
			ev = &issueEvent{}
			m.issues[msg.id] = ev
		}
		ev.err, ev.at = msg.err, m.now
		return
	}
	msg.ev.at = m.now
	m.issues[msg.id] = msg.ev
}

// issuePane: the detail pane of a Sentry issue's row: its Issue tab, and
// its agent's (see agentTab) once one is on it, on pills as the others'
// (see viewDetail)
func (m *model) issuePane(r *board.Row, width, height int) string {
	agent := m.shownTab() == tabAgent
	pill := func(name string, on bool) string {
		if on {
			return bandCap.Render(gCapLeft) + band.Bold(true).Render(name) + bandCap.Render(gCapRight)
		}
		return " " + dim.Render(name) + " "
	}
	var tabs []string
	if m.agentTabShown(r) {
		tabs = append(tabs, pill("Agent", agent))
	}
	tabs = append(tabs, pill("Issue", !agent))
	var content []string
	switch {
	case agent && m.eggFor(r) == eggFailed:
		content = unspawnedTab(m.unspawnedWhy(r), width)
	case agent:
		content = m.agentTab(r.Session, r.Agent, width)
	default:
		content = issueTab(r, m.issues[r.Issue.ID], width, m.now, m.spin.View())
	}
	room := max(height-2, 0)
	m.scroll = min(m.scroll, max(len(content)-room, 0))
	if agent { // at its end, scroll lines up from it
		end := len(content) - m.scroll
		content = content[max(end-room, 0):end]
	} else {
		content = content[m.scroll:min(m.scroll+room, len(content))]
	}
	clip := lipgloss.NewStyle().MaxWidth(width)
	for i := range content {
		content[i] = clip.Render(content[i])
	}
	return strings.Join(tabs, "  ") + "\n\n" + strings.Join(content, "\n")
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
	say := func(style lipgloss.Style, s string) { out = append(out, wrap(s, width, style)...) }

	sep := dim.Render("  ·  ")
	var head []string
	for _, name := range []string{strings.ToUpper(is.Level), strings.ToUpper(or(is.Substatus, "ongoing"))} {
		if f, ok := faces[name]; ok {
			head = append(head, f.style.Render(f.glyph+" ")+" "+f.style.Render(f.word))
		}
	}
	if is.Priority != "" {
		head = append(head, dim.Render("priority ")+priorityStyle(is.Priority).Render(is.Priority))
	}
	// Whose: the name plain (no one: in yellow), on the line, else under it
	// (a team's long name)
	whose := []span{{"assigned to ", dim}, {is.Assignee, plain()}}
	switch is.Assignee {
	case "me":
		whose[1].text = "you"
	case "":
		whose = []span{{"assigned to no one", yellow}}
	}
	if line := strings.Join(head, sep) + sep + spans(whose); w(line) <= width {
		out = append(out, line)
	} else {
		out = append(out, strings.Join(head, sep))
		out = append(out, mdWrap(whose, width, "", "")...)
	}

	// How often, since when, where: the values plain, what they are dimmed
	fact := func(parts ...span) { out = append(out, mdWrap(parts, width, "", "")...) }
	val := func(s string) span { return span{s, plain()} }
	lab := func(s string) span { return span{s, dim} }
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
		add(span{"unhandled", yellow})
	}
	if len(where) > 0 {
		fact(where...)
	}
	// The pull requests linking it (their numbers)
	if len(is.PRs) > 0 {
		parts := []span{lab("linked from ")}
		for i, pr := range is.PRs {
			if i > 0 {
				parts = append(parts, lab(", "))
			}
			_, n, _ := strings.Cut(pr, "#")
			parts = append(parts, val("#"+n))
		}
		fact(parts...)
	}
	// The culprit: its last name plain (the job, the action), its
	// namespace dimmed
	if c := is.Culprit; c != "" {
		cut := max(strings.LastIndex(c, "::")+2, strings.LastIndex(c, "/")+1)
		fact(lab(c[:cut]), val(c[cut:]))
	}
	out = append(out, "")

	// The exception: its class's last name, its module dimmed, its message
	name, module := is.Type, ""
	if i := strings.LastIndex(name, "::"); i >= 0 {
		name, module = name[i+2:], name[:i]
	}
	say(bold, or(name, "Unknown error"))
	if module != "" {
		out = append(out, dim.Render(cutLeft(module, width)))
	}
	if msg := is.Said(); msg != "" {
		lines := wrap(msg, width, plain())
		if len(lines) > 6 {
			lines = append(lines[:6], dim.Render("…"))
		}
		out = append(out, lines...)
	}
	out = append(out, "")

	// Where: the frames, the first where it was raised (the event's, else
	// what the issue knows of it)
	shown := func(f frame, first bool) {
		where := f.File
		if f.Line > 0 {
			where = fmt.Sprintf("%s:%d", f.File, f.Line)
		}
		style := dim
		if first {
			style = plain()
		}
		say(style, where)
		if f.Function != "" {
			out = append(out, dim.Render(cut("  in "+f.Function, width)))
		}
	}
	switch {
	case ev != nil && ev.err != "":
		if is.File != "" {
			shown(frame{File: is.File, Function: is.Func}, true)
		}
		say(red, ev.err)
	case ev == nil || ev.at.IsZero() && !ev.static:
		if is.File != "" {
			shown(frame{File: is.File, Function: is.Func}, true)
		}
		out = append(out, spin+" "+blue.Render("fetching its latest event from Sentry"))
	case len(ev.Exceptions) == 0 || len(ev.Exceptions[0].Frames) == 0:
		if is.File != "" {
			shown(frame{File: is.File, Function: is.Func}, true)
		} else {
			out = append(out, dim.Render("No frame in your code"))
		}
	default:
		frames := ev.Exceptions[0].Frames
		for i, f := range frames[:min(len(frames), issueFrames)] {
			shown(f, i == 0)
		}
		if more := len(frames) - issueFrames; more > 0 {
			out = append(out, dim.Render(fmt.Sprintf("… %d more in your code", more)))
		}
		// Its causes (two at most): each, where
		for _, e := range ev.Exceptions[1:min(len(ev.Exceptions), 3)] {
			out = append(out, "")
			say(dim, "Caused by "+board.LastName(e.Type)+": "+e.Value)
			if len(e.Frames) > 0 {
				shown(e.Frames[0], false)
			}
		}
	}
	return out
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

// issueHome: where an agent on the issue starts: its project's clone (the
// main one, of a worktree), in a worktree of its own (see agent-spawn).
// "" (said why): none here
func (m *model) issueHome(r *board.Row) string {
	if r.Home == "" || !dirExists(r.Home) {
		m.say("No clone of %s here for an agent to work in (o: its page on Sentry)", r.Issue.Project)
		return ""
	}
	home := r.Home
	if common, err := m.sh("git", "-C", home, "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil && common != "" {
		home = filepath.Dir(common) // its main clone (a worktree's)
	}
	return home
}

// spawnOnIssue: an agent on the issue, on its first prompt, told about it
// (see issueContext), on its row (see board.IssueKey)
func (m *model) spawnOnIssue(r *board.Row, home, prompt string) {
	m.run([]string{"AGENT_DIR=" + home, "AGENT_PR=" + board.IssueKey(r.Issue.ID),
		"AGENT_CONTEXT=" + issueContext(r, m.issues[r.Issue.ID])}, "agent-spawn", prompt)
	m.spawnFor(r)
}

// investigate (f, on an issue): an agent finding out what it is, whose it
// is, and how to fix it; the one on it already: jumped to (enter's)
func (m *model) investigate(r *board.Row) tea.Cmd {
	if r.Session != "" {
		m.say("An agent is on it already (enter: jump to it, s: prompt it)")
		return nil
	}
	if home := m.issueHome(r); home != "" {
		m.spawnOnIssue(r, home, investigation(r.Issue, r.URL))
		m.say("An agent investigating %s", r.Issue.Short)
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
		m.spawnOnIssue(r, home, text)
		m.say("An agent on %s, on your prompt", r.Issue.Short)
		return nil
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
		fmt.Fprintf(&b, "It is raised in %s (%s).", is.File, or(is.Func, "?"))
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
		is.Level, or(is.Substatus, "ongoing"), or(is.Priority, "unset"), handled,
		is.Events, is.Day, is.Users, is.First.UTC().Format(time.RFC3339), r.Since.UTC().Format(time.RFC3339), assignee)
	if ev != nil && len(ev.Exceptions) > 0 {
		if rel := ev.Tags.Release; rel != "" {
			fmt.Fprintf(&b, "Its latest event: release %s, %s environment.\n", rel, or(ev.Tags.Environment, "unknown"))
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
	where := ""
	if is.File != "" {
		where = ", raised in " + is.File
	}
	return fmt.Sprintf("Investigate the Sentry issue %s (%s): %s%s (%s). "+
		"Read its events on Sentry, then find its cause in the code. Tell me what happens and since when "+
		"(a release, a pull request), whether it is my squad's to fix (else whose, by the code's owners), "+
		"and how you would fix it. Change nothing before I agree.",
		is.Short, url, board.IssueTitle(is), where, or(is.Culprit, "no culprit"))
}
