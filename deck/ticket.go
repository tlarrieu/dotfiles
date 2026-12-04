package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"deck/board"
)

// A Linear ticket's detail pane, its Ticket tab: what its row knows (see
// board.Ticket), then what linear_issue (lib/linear.sh) fetches as the pane
// opens on it: its description, the pull requests attached, what it blocks
// and what blocks it, its latest comments

// ticketDetail: a ticket's details, as linear_issue tells them
type ticketDetail struct {
	Issue struct {
		Description string
		Attachments []struct{ Title, URL string }
		Relations   struct {
			Blocks    []relation
			BlockedBy []relation `json:"blockedBy"`
		}
	}
	Comments []struct {
		Author    struct{ Name string }
		Body      string
		CreatedAt time.Time `json:"createdAt"`
	}

	at     time.Time
	err    string
	static bool // the demo's: never fetched
}

type relation struct{ ID, Title string }

// ticketFresh: how long a ticket's details hold, while shown
const ticketFresh = 2 * time.Minute

type ticketMsg struct {
	id  string
	d   *ticketDetail
	err string
}

// fetchTicket: fetches the selected ticket's details, when the pane shows it
// and they're missing or stale (nil otherwise)
func (m *model) fetchTicket(r *board.Row) tea.Cmd {
	id := r.Ticket.ID
	key := board.TicketKey(id)
	if !m.detailOpen || m.fetching[key] {
		return nil
	}
	if d := m.tickets[id]; d != nil && (d.static || m.now.Sub(d.at) < ticketFresh && d.err == "" ||
		d.err != "" && m.now.Sub(d.at) < detailsFresh/4) {
		return nil
	}
	m.fetching[key] = true
	sh := m.sh
	return func() tea.Msg {
		out, err := sh("linear_issue", id)
		if err != nil {
			return ticketMsg{id: id, err: "Could not fetch it from Linear: " + firstLine(or(out, err.Error()))}
		}
		var d ticketDetail
		if err := json.Unmarshal([]byte(out), &d); err != nil {
			return ticketMsg{id: id, err: "Linear's answer made no sense: " + err.Error()}
		}
		return ticketMsg{id: id, d: &d}
	}
}

func (m *model) gotTicket(msg ticketMsg) {
	delete(m.fetching, board.TicketKey(msg.id))
	if msg.err != "" {
		d := m.tickets[msg.id]
		if d == nil {
			d = &ticketDetail{}
			m.tickets[msg.id] = d
		}
		d.err, d.at = msg.err, m.now
		return
	}
	msg.d.at = m.now
	m.tickets[msg.id] = msg.d
}

// ticketPane: the detail pane of a ticket's row: its Ticket tab, and its
// agent's once one is on it (as an issue's, see issuePane)
func (m *model) ticketPane(r *board.Row, width, height int) string {
	return m.pane(r, "Ticket", ticketTab(r, m.tickets[r.Ticket.ID], width, m.now, m.spin.View()), width, height)
}

// pane: a detail pane of two tabs, the Agent tab (when it has something to
// show) and name's, its content
func (m *model) pane(r *board.Row, name string, content []string, width, height int) string {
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
	tabs = append(tabs, pill(name, !agent))
	switch {
	case agent && m.eggFor(r) == eggFailed:
		content = unspawnedTab(m.unspawnedWhy(r), width)
	case agent:
		content = m.agentTab(r.Session, r.Agent, width)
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

// ticketComments: the comments shown, the latest ones; their lines, at
// most
const (
	ticketComments    = 5
	ticketCommentRows = 6
)

// ticketTab: what the ticket is about, first: its state, priority, whose
// team and project; when due, how big, since when, what it blocks and what
// blocks it, the pull requests attached. Then its title, its description,
// its latest comments
func ticketTab(r *board.Row, d *ticketDetail, width int, now time.Time, spin string) []string {
	t := r.Ticket
	var out []string
	fact := func(parts ...span) { out = append(out, mdWrap(parts, width, "", "")...) }
	val := func(s string) span { return span{s, plain()} }
	lab := func(s string) span { return span{s, dim} }
	sep := dim.Render("  ·  ")

	var head []string
	for _, name := range []string{r.CI, r.Review} {
		if f, ok := faces[name]; ok {
			word := f.word
			if name == r.CI {
				word = strings.ToLower(t.State)
			}
			head = append(head, f.style.Render(f.glyph+" ")+" "+f.style.Render(word))
		}
	}
	out = append(out, strings.Join(head, sep))
	if t.Shipped() {
		out = append(out, magenta.Render(gMerged+" all its pull requests merged: done?"))
	}

	var where []span
	add := func(parts ...span) {
		if len(where) > 0 {
			where = append(where, lab(", "))
		}
		where = append(where, parts...)
	}
	if t.Team != "" {
		add(val(t.Team))
	}
	if t.Project != "" {
		add(lab("project "), val(t.Project))
	}
	if t.Parent != "" {
		add(lab("part of "), val(t.Parent))
	}
	if len(where) > 0 {
		fact(where...)
	}
	where = nil
	if !t.Due.IsZero() {
		add(lab("due "), span{t.Due.Format("Jan 2"), dueStyle(t.Due, now, plain())})
	}
	if t.Estimate != "" {
		add(lab("estimate "), val(t.Estimate))
	}
	switch t.Cycle {
	case "yes":
		add(val("in the current cycle"))
	case "no":
		add(lab("not in the current cycle"))
	}
	if len(t.Labels) > 0 {
		add(lab("labels "), val(strings.Join(t.Labels, ", ")))
	}
	if len(where) > 0 {
		fact(where...)
	}
	if t.Subs > 0 {
		parts := []span{lab("sub-issues "), val(fmt.Sprintf("%d of %d done", t.Done, t.Subs))}
		if t.Mine > 0 {
			parts = append(parts, lab(", "), val(fmt.Sprintf("%d yours open", t.Mine)))
		}
		fact(parts...)
	}
	if !t.Started.IsZero() {
		fact(lab("started "), val(ago(t.Started, now)), lab(", updated "), val(ago(r.Since, now)))
	} else {
		fact(lab("updated "), val(ago(r.Since, now)))
	}
	if d != nil && d.err == "" {
		for _, rel := range []struct {
			word string
			list []relation
		}{{"blocked by ", d.Issue.Relations.BlockedBy}, {"blocks ", d.Issue.Relations.Blocks}} {
			if len(rel.list) > 0 {
				parts := []span{lab(rel.word)}
				for i, x := range rel.list {
					if i > 0 {
						parts = append(parts, lab(", "))
					}
					parts = append(parts, val(x.ID))
				}
				fact(parts...)
			}
		}
		for _, a := range d.Issue.Attachments {
			if ref, n := pullRef(a.URL); n != "" {
				parts := []span{lab("pull request "), val("#" + n)}
				if state, ok := t.PRs[ref]; ok && state != "UNKNOWN" {
					parts = append(parts, span{" " + strings.ToLower(state), prStateStyle(state)})
				}
				fact(append(parts, lab(" "+a.Title))...)
			}
		}
	}
	out = append(out, "")
	out = append(out, wrap(t.Title, width, bold)...)
	out = append(out, "")

	switch {
	case d != nil && d.err != "":
		out = append(out, wrap(d.err, width, red)...)
	case d == nil || d.at.IsZero() && !d.static:
		out = append(out, spin+" "+blue.Render("fetching it from Linear"))
	default:
		if desc := strings.TrimSpace(d.Issue.Description); desc != "" {
			out = append(out, markdown(desc, width, plain())...)
		} else {
			out = append(out, dim.Render("No description"))
		}
		comments := d.Comments
		if len(comments) > ticketComments {
			out = append(out, "", dim.Render(fmt.Sprintf("%d earlier comments, on Linear (o)", len(comments)-ticketComments)))
			comments = comments[len(comments)-ticketComments:]
		}
		for _, c := range comments {
			out = append(out, "", cyan.Render(or(c.Author.Name, "someone"))+"  "+dim.Render(ago(c.CreatedAt, now)))
			body := markdown(c.Body, width-2, plain())
			if len(body) > ticketCommentRows {
				body = append(body[:ticketCommentRows], dim.Render("…"))
			}
			for _, l := range body {
				out = append(out, "  "+l)
			}
		}
	}
	return out
}

// pullRef: a GitHub pull request page's repository and number, as
// owner/repo#number and number ("": not one)
func pullRef(url string) (string, string) {
	if m := pullPath.FindStringSubmatch(strings.TrimPrefix(url, "https://github.com")); m != nil {
		return m[1] + "#" + m[2], m[2]
	}
	return "", ""
}

// prStateStyle: a pull request's state's color, as its faces'
func prStateStyle(state string) lipgloss.Style {
	switch state {
	case "MERGED":
		return magenta
	case "OPEN":
		return green
	}
	return dim
}

// dueStyle: a due date's color: red past it, yellow within two days, else
// far's
func dueStyle(due, now time.Time, far lipgloss.Style) lipgloss.Style {
	switch left := due.Sub(now); {
	case left < 0:
		return red
	case left < 48*time.Hour:
		return yellow
	}
	return far
}

// ticketContext: what an agent on the ticket is told of it, in its system
// prompt: what the row knows, its description and comments when fetched
func ticketContext(r *board.Row, d *ticketDetail) string {
	t := r.Ticket
	var b strings.Builder
	fmt.Fprintf(&b, "You work on the Linear ticket %s (%s): %s.\n", t.ID, r.URL, t.Title)
	fmt.Fprintf(&b, "State %s, priority %s, team %s", t.State, faces[r.Review].word, or(t.Team, "?"))
	if t.Project != "" {
		fmt.Fprintf(&b, ", project %s", t.Project)
	}
	if t.Parent != "" {
		fmt.Fprintf(&b, ", part of %s", t.Parent)
	}
	b.WriteString(".\n")
	if d != nil && d.err == "" && !d.at.IsZero() || d != nil && d.static {
		if desc := strings.TrimSpace(d.Issue.Description); desc != "" {
			fmt.Fprintf(&b, "Its description:\n%s\n", desc)
		}
		for _, c := range d.Comments {
			fmt.Fprintf(&b, "A comment by %s (%s):\n%s\n", or(c.Author.Name, "someone"), c.CreatedAt.Format(time.RFC3339), c.Body)
		}
	} else {
		b.WriteString("Read it in full on Linear (its description, its comments): what is above is all deck knew.\n")
	}
	fmt.Fprintf(&b, "Name your branch tl/%s/<a few words of what it does>, and start the pull request's title with [%s].",
		strings.ToLower(t.ID), t.ID)
	return b.String()
}

// spawnOnTicket: an agent on the ticket, on its first prompt, told about it
// (see ticketContext), on its row (see board.TicketKey): in its own
// worktree of my main checkout's clone, at its default branch as on origin
// now (fetched first)
func (m *model) spawnOnTicket(r *board.Row, prompt string) tea.Cmd {
	if r.Home == "" || !dirExists(r.Home) {
		m.say("No main checkout here for an agent to work in (see ~/.project)")
		return nil
	}
	home := r.Home
	if common, err := m.sh("git", "-C", home, "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil && common != "" {
		home = filepath.Dir(common) // its main clone (a worktree's)
	}
	m.spawnFor(r)
	env := []string{"AGENT_DIR=" + home, "AGENT_PR=" + board.TicketKey(r.Ticket.ID),
		"AGENT_CONTEXT=" + ticketContext(r, m.tickets[r.Ticket.ID])}
	// Not deck's one job at a time (see work): its egg tells it's on its
	// way, other keys keep working meanwhile
	m.say("%s: fetching origin, then an agent on it", r.Ticket.ID)
	sh, id, key, asked := m.sh, r.Ticket.ID, r.Key, m.now
	return func() tea.Msg {
		unlock := lockClone(home)
		at, err := sh("git_fresh_default", home)
		unlock()
		if err != nil {
			return spawnMsg{key: key, at: asked, note: id + ": could not fetch origin: " + firstLine(err.Error())}
		}
		return spawnMsg{key: key, at: asked, env: append(env, "AGENT_AT="+at), prompt: prompt, note: "An agent on " + id}
	}
}

// spawnMsg: an agent to spawn for the row key, as asked at at, its clone
// fetched (prompt ""): failed, why
type spawnMsg struct {
	key          string
	at           time.Time
	env          []string
	prompt, note string
}

func (m *model) gotSpawn(msg spawnMsg) {
	if msg.prompt == "" {
		if at, ok := m.spawns[msg.key]; ok && at.Equal(msg.at) {
			delete(m.spawns, msg.key) // none coming
		}
		m.warn("%s", msg.note)
		return
	}
	m.run(msg.env, "agent-spawn", msg.prompt)
	m.say("%s", msg.note)
}

// lockClone: one fetch at a time in a clone (git locks its refs: two at
// once, one fails), returning its unlock
var clones sync.Map

func lockClone(dir string) func() {
	mu, _ := clones.LoadOrStore(dir, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	return mu.(*sync.Mutex).Unlock
}

// startTicket (f, on a ticket): an agent starting it; the one on it
// already: said so
func (m *model) startTicket(r *board.Row) tea.Cmd {
	if r.Session != "" {
		m.say("An agent is on it already (enter: jump to it, s: prompt it)")
		return nil
	}
	return m.spawnOnTicket(r, fmt.Sprintf("Start the Linear ticket %s (%s): %s. Read it and its comments, "+
		"explore the code it is about, then tell me your plan before changing anything.", r.Ticket.ID, r.URL, r.Ticket.Title))
}

// promptTicket (s, on a ticket with no agent): an agent on it, on my first
// prompt
func (m *model) promptTicket(r *board.Row) tea.Cmd {
	return m.openAsk("First prompt for an agent on "+r.Ticket.ID, r.Home, func(text string) tea.Cmd {
		return m.spawnOnTicket(r, text)
	})
}
