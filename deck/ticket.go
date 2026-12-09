package main

import (
	"cmp"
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

	fetched
}

type relation struct{ ID string }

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
	var f *fetched
	if d := m.tickets[id]; d != nil {
		f = &d.fetched
	}
	if !m.toFetch(key, f, ticketFresh) {
		return nil
	}
	return m.fetchTicketNow(id)
}

// fetchTicketNow: fetches ticket id's details, whatever they are
func (m *model) fetchTicketNow(id string) tea.Cmd {
	m.fetching[board.TicketKey(id)] = true
	sh := m.sh
	return func() tea.Msg {
		out, err := sh("linear_issue", id)
		if err != nil {
			return ticketMsg{id: id, err: "Could not fetch it from Linear: " + firstLine(cmp.Or(out, err.Error()))}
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
	m.prefetched(board.TicketKey(msg.id))
	if msg.err != "" {
		d := m.tickets[msg.id]
		if d == nil {
			d = &ticketDetail{}
			m.tickets[msg.id] = d
		}
		d.failed(msg.err, m.now)
		return
	}
	msg.d.at = m.now
	m.tickets[msg.id] = msg.d
}

// ticketPane: the detail pane of a ticket's row: its Ticket tab, and its
// agent's once one is on it (as an issue's, see issuePane)
func (m *model) ticketPane(r *board.Row, width, height int) string {
	return m.pane(r, "Ticket", func() []string {
		d := m.tickets[r.Ticket.ID]
		build := func() []string { return ticketTab(r, d, width, m.now, m.spin.View()) }
		if d == nil || d.at.IsZero() && !d.static { // (its spinner in it, each frame's)
			return build()
		}
		return m.tabLines(r.Key, tabChecks, width, build)
	}, width, height)
}

// pane: a detail pane of two tabs, the Agent tab (when it has something to
// show) and name's, its content (built only when shown)
func (m *model) pane(r *board.Row, name string, content func() []string, width, height int) string {
	agent := m.shownTab() == tabAgent
	var tabs []string
	if m.agentTabShown(r) {
		tabs = append(tabs, tabPill("Agent", agent))
	}
	tabs = append(tabs, tabPill(name, !agent))
	if agent {
		return m.paneBody(tabs, m.agentContent(r, width), true, width, height)
	}
	return m.paneBody(tabs, content(), false, width, height)
}

// ticketComments: the comments shown, the latest ones; their lines, at
// most
const (
	ticketComments    = 5
	ticketCommentRows = 6
)

// val, lab: a fact's spans (see ticketTab, issueTab): a value plain, what
// it is dimmed
func val(s string) span { return span{s, plain(), ""} }
func lab(s string) span { return span{s, dim, ""} }

// ticketTab: what the ticket is about: its title first; then, in a card,
// its state, priority, whom it's assigned to, its labels; its team and
// project; when due, how big, since when, what it blocks and what blocks
// it. Then the pull requests attached, its description, its latest
// comments
func ticketTab(r *board.Row, d *ticketDetail, width int, now time.Time, spin string) []string {
	t := r.Ticket
	var out []string
	// Its facts, a card: in a rounded border, a cell in from it (see
	// cardBox)
	inner := max(width-4, 1)
	fact := func(parts ...span) { out = append(out, mdWrap(parts, inner, "", "")...) }
	sep := dim.Render(" · ")

	var head []string
	for _, name := range []string{r.CI, r.Review} {
		if f, ok := faces[name]; ok {
			if name == r.CI { // its state, named; its priority by its glyph alone
				head = append(head, f.style.Render(f.glyph+" ")+" "+f.style.Render(strings.ToLower(t.State)))
			} else {
				head = append(head, f.style.Render(f.glyph+" "))
			}
		}
	}
	// Whose it is: mine, my face in the accent; someone else's, theirs
	// dimmed and their name; no one's, gUnassigned
	switch {
	case t.Unassigned || t.Assignee == "":
		head = append(head, dim.Render(gUnassigned+" "))
	case t.Assignee == "me":
		head = append(head, accent.Render(gAssignee+" "))
	default:
		head = append(head, dim.Render(gAssignee+" ")+plain().Render(t.Assignee))
	}
	if len(t.Labels) > 0 { // its labels, as its row tags them
		head = append(head, dim.Render(gLabel+" ")+plain().Render(strings.Join(t.Labels, ", ")))
	}
	out = append(out, cut(strings.Join(head, sep), inner))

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
		add(lab("due "), span{t.Due.Format("Jan 2"), dueStyle(t.Due, now, plain()), ""})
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
	}
	// The pull requests attached, in its facts' card, under a rule
	if d != nil && d.err == "" {
		var prs []string
		for _, a := range d.Issue.Attachments {
			if ref, n := pullRef(a.URL); n != "" { // a line each: its state's glyph, its title cut to fit
				line := prGlyph(t.PRs[ref]) + " #" + n
				prs = append(prs, line+" "+dim.Render(cut(a.Title, max(inner-w(line)-1, 1))))
			}
		}
		if len(prs) > 0 {
			out = append(append(out, cardRule), prs...)
		}
	}
	// Its title first, atop the card, a rule under it; its description
	// last in it, under another (fetched)
	card := append(append(wrap(t.Title, inner, bold), cardRule), out...)
	fetchedOK := d != nil && d.err == "" && (!d.at.IsZero() || d.static)
	if fetchedOK {
		desc := []string{dim.Render("No description")}
		if s := strings.TrimSpace(d.Issue.Description); s != "" {
			desc = markdown(s, inner, plain())
		}
		card = append(append(card, cardRule), desc...)
	}
	out = cardBox(card, width)

	switch {
	case d != nil && d.err != "":
		out = append(out, underCard(wrap(d.err, width-4, red), width)...)
	case !fetchedOK:
		out = append(out, underCard([]string{spin + " " + blue.Render("fetching it from Linear")}, width)...)
	default:
		// Its comments, each a card (as the Discussion tab's, see
		// saidLines)
		comments := d.Comments
		if len(comments) > ticketComments {
			out = append(out, dim.Render(fmt.Sprintf("%d earlier comments, on Linear (o)", len(comments)-ticketComments)))
			comments = comments[len(comments)-ticketComments:]
		}
		for _, c := range comments {
			out = append(out, cardBox(saidLines(said{Author: c.Author.Name, Body: c.Body, At: c.CreatedAt}, inner, now, ticketCommentRows), width)...)
		}
	}
	return out
}

// underCard: what's told under a pane's card (its fetch under way,
// failing), apart from it by a line, each line centered
func underCard(lines []string, width int) []string {
	out := []string{""}
	for _, l := range lines {
		out = append(out, strings.Repeat(" ", max((width-w(l))/2, 0))+l)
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
// prGlyph: a pull request's, by its state, in its color (unknown: open's,
// dimmed)
func prGlyph(state string) string {
	glyph := gPullRequest
	switch state {
	case "MERGED":
		glyph = gMerged
	case "CLOSED":
		glyph = gPullClosed
	}
	return prStateStyle(state).Render(glyph + " ") // over the two cells kitty draws it (see faceGlyph)
}

func prStateStyle(state string) lipgloss.Style {
	switch state {
	case "MERGED":
		return magenta
	case "OPEN":
		return green
	case "CLOSED":
		return red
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
	fmt.Fprintf(&b, "State %s, priority %s, team %s", t.State, faces[r.Review].word, cmp.Or(t.Team, "?"))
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
			fmt.Fprintf(&b, "A comment by %s (%s):\n%s\n", cmp.Or(c.Author.Name, "someone"), c.CreatedAt.Format(time.RFC3339), c.Body)
		}
	} else {
		b.WriteString("Read it in full on Linear (its description, its comments): what is above is all deck knew.\n")
	}
	fmt.Fprintf(&b, "Name your branch tl/%s/<a few words of what it does>, and start the pull request's title with [%s].",
		strings.ToLower(t.ID), t.ID)
	return b.String()
}

// spawnOnTicket: an agent on the ticket, on its first prompt, told about it
// (see ticketContext), on its row (see board.TicketKey), fresh (see
// spawnFresh)
func (m *model) spawnOnTicket(r *board.Row, prompt string) tea.Cmd {
	if r.Home == "" || !dirExists(r.Home) {
		m.say("No main checkout here for an agent to work in (see ~/.project)")
		return nil
	}
	return m.spawnFresh(r, m.mainClone(r.Home), r.Ticket.ID, prompt, "AGENT_PR="+board.TicketKey(r.Ticket.ID),
		"AGENT_CONTEXT="+ticketContext(r, m.tickets[r.Ticket.ID]))
}

// mainClone: the main clone dir is a worktree of (dir itself: a clone)
func (m *model) mainClone(dir string) string { return mainCloneOf(m.sh, dir) }

// mainCloneOf: mainClone, asking git through sh (off the loop)
func mainCloneOf(sh func(string, ...string) (string, error), dir string) string {
	if common, err := sh("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil && common != "" {
		return filepath.Dir(common)
	}
	return dir
}

// spawnFresh: an agent for r (what: as the notes name it), on its first
// prompt, env added (AGENT_PR, AGENT_CONTEXT): in its own worktree of the
// clone home, at its default branch as on origin now (fetched first, see
// git_fresh_default). Not deck's one job at a time (see workOn): its egg
// tells it's on its way, other keys keep working meanwhile
func (m *model) spawnFresh(r *board.Row, home, what, prompt string, env ...string) tea.Cmd {
	m.spawnFor(r)
	env = append([]string{"AGENT_DIR=" + home}, env...)
	m.say("%s: fetching origin, then an agent on it", what)
	sh, key, asked := m.sh, r.Key, m.now
	return func() tea.Msg {
		unlock := lockClone(home)
		at, err := sh("git_fresh_default", home)
		unlock()
		if err != nil || at == "" {
			why := "no default branch"
			if err != nil {
				why = firstLine(err.Error())
			}
			return spawnMsg{key: key, at: asked, note: what + ": could not fetch origin: " + why}
		}
		return spawnMsg{key: key, at: asked, env: append(env, "AGENT_AT="+at), prompt: prompt, note: "An agent on " + what}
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

// clones: a lock each, by clone dir (see lockClone)
var clones sync.Map

// lockClone: one fetch at a time in a clone (git locks its refs: two at
// once, one fails), returning its unlock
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
