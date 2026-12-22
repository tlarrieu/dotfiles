package main

import (
	"cmp"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"deck/board"
	"deck/clean"
)

// A Linear ticket's detail pane, its Ticket tab: what its row knows (see
// board.Ticket), then what linear_issue fetches as the pane
// opens on it: its description, the pull requests attached, what it blocks
// and what blocks it, its latest comments

// ticketDetail: a ticket's details, as linear_issue tells them
type ticketDetail struct {
	Issue struct {
		Description string
		Attachments []struct{ Title, URL string }
		// Its head, as a row's (a peek's own, not listed: see peekTicket)
		Title, Status, Team, Project, Assignee string
		StatusType                             string `json:"statusType"`
		CreatedBy                              string `json:"createdBy"`
		Priority                               struct{ Value int }
		Labels                                 []string
		CreatedAt                              time.Time `json:"createdAt"`
		StartedAt                              time.Time `json:"startedAt"`
		UpdatedAt                              time.Time `json:"updatedAt"`
		DueDate                                string    `json:"dueDate"`
		Relations                              struct {
			Blocks    []relation
			BlockedBy []relation `json:"blockedBy"`
		}
	}
	Comments []ticketComment

	fetched
}

type relation struct{ ID string }

// ticketComment: a comment on a ticket; a reply: its thread's first
// comment's id (Linear's threads, a level deep), its parent
type ticketComment struct {
	ID       string
	ParentID string `json:"parentId"`
	Author   struct {
		Name     string
		Username string `json:"displayName"` // (to mention them, see mentionsFor)
	}
	Body       string
	CreatedAt  time.Time  `json:"createdAt"`
	ResolvedAt *time.Time `json:"resolvedAt"` // (its thread's first comment's)
	Mine       bool       // I wrote it (see linear_issue)
}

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
	sh, kept := m.sh, m.keptDir
	return func() tea.Msg {
		out, err := sh("linear_issue", id)
		if err != nil {
			return ticketMsg{id: id, err: "Could not fetch it from Linear: " + firstLine(cmp.Or(out, err.Error()))}
		}
		var d ticketDetail
		if err := clean.Unmarshal([]byte(out), &d); err != nil {
			return ticketMsg{id: id, err: "Linear's answer made no sense: " + err.Error()}
		}
		keep(kept, board.TicketKey(id), out)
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

// ticketPane: the detail pane of a ticket's row: its Ticket tab, its
// Discussion tab (its comments, counted once fetched), and its agent's
// once one is on it (as an issue's, see issuePane)
func (m *model) ticketPane(r *board.Row, width, height int) string {
	d := m.tickets[r.Ticket.ID]
	fetching := d == nil || d.at.IsZero() && !d.static // (its spinner in it, each frame's)
	lines := func(tab int, build func() []string) func() []string {
		return func() []string {
			if fetching {
				return build()
			}
			return m.tabLines(r.Key, tab, width, build)
		}
	}
	talk := "Discussion"
	if !fetching && d.err == "" {
		talk += pillCount(len(d.Comments))
	}
	return m.pane(r, []paneTab{
		{tabMain, "Ticket", lines(tabMain, func() []string { return ticketTab(r, d, width, m.now, m.spin.View()) }), true},
		{tabDiscussion, talk, func() []string {
			if fetching {
				return ticketTalk(d, width, m.now, m.spin.View(), m.lookSince)
			}
			return m.tabStops(r.Key, tabDiscussion, width, func() ([]string, []stop) {
				return ticketTalkStops(d, r.URL, width, m.now, m.spin.View(), m.lookSince)
			})
		}, false},
	}, width, height)
}

// paneTab: a tab of a pane (see pane): the one it stands for (tabMain,
// tabDiscussion), its pill's name, its content (built only when shown),
// whether it's a card joined to the pane's head (see paneBody)
type paneTab struct {
	tab     int
	name    string
	content func() []string
	join    bool
}

// pane: a detail pane of a row with no pull request's tabs (an issue's, a
// ticket's): its tabs, the Agent tab (when it has something to show) and
// the Code tab of its agent's work (see codeShown) with them, always in the
// same order (see tabOrder)
func (m *model) pane(r *board.Row, tabs []paneTab, width, height int) string {
	shown := m.shownTab()
	if m.codeShown(r) {
		tabs = append(tabs, paneTab{tabDiff, "Code" + m.diffCount(r), func() []string { return m.diffContent(r, width) }, false})
	}
	if m.pendingShown(r) {
		tabs = append(tabs, paneTab{tabPending, "Pending" + m.pendingCount(r), func() []string { return m.pendingContent(r, width) }, false})
	}
	if m.jobsShown(r) {
		tabs = append(tabs, paneTab{tabJobs, "Jobs" + m.jobsCount(r), func() []string { return m.jobsContent(r, width) }, false})
	}
	byTab := map[int]paneTab{tabAgent: {tabAgent, "Agent", nil, false}}
	for _, t := range tabs {
		byTab[t.tab] = t
	}
	on, ok := byTab[shown]
	if !ok {
		on = tabs[0]
	}
	var ids []int
	for _, i := range m.tabOrder(r) {
		if _, ok := byTab[i]; ok {
			ids = append(ids, i)
		}
	}
	pills := m.tabBar(func(keys bool) []string {
		var pills []string
		for _, i := range ids {
			pills = append(pills, tabPill(i, byTab[i].name, i == on.tab, keys))
		}
		return pills
	}, ids, on.tab, width)
	head := m.rowHead(r, width)
	if on.tab == tabAgent {
		return m.paneBody(pills, head, false, m.agentContent(r, width), true, false, width, height)
	}
	return m.paneBody(pills, head, on.join, on.content(), false, on.tab == tabDiff || on.tab == tabPending, width, height)
}

// facts: a fact's parts, comma apart (see add)
type facts []span

// add: parts on f, after a comma (f not empty)
func (f *facts) add(parts ...span) {
	if len(*f) > 0 {
		*f = append(*f, lab(", "))
	}
	*f = append(*f, parts...)
}

// val, lab: a fact's spans (see ticketTab, issueTab): a value plain, what
// it is dimmed
func val(s string) span { return span{s, plain(), ""} }
func lab(s string) span { return span{s, dim, ""} }

// ticketTab: what the ticket is about: its title first; then, in a card,
// its state, priority, whom it's assigned to, its labels; its team and
// project; when due, how big, since when, what it blocks and what blocks
// it. Then the pull requests attached, its description (its comments: on
// the Discussion tab, see ticketTalk)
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
	// Whose it is: mine, my face in the accent, "me"; someone else's, theirs
	// dimmed and their name; no one's, gUnassigned
	switch {
	case t.Unassigned || t.Assignee == "":
		head = append(head, dim.Render(gUnassigned+" "))
	case t.Assignee == "me":
		head = append(head, accent.Render(gAssignee+" me"))
	default:
		head = append(head, dim.Render(gAssignee+" ")+plain().Render(t.Assignee))
	}
	if t.Delegate != "" { // the agent it's delegated to, its glyph as in the assign picker, its session's state
		head = append(head, sessionStyle(t.Session).Render(gAppUser+" ")+plain().Render(t.Delegate)+sessionSaid(t, now))
	}
	if len(t.Labels) > 0 { // its labels, as its row tags them
		head = append(head, dim.Render(gLabel+" ")+plain().Render(strings.Join(t.Labels, ", ")))
	}
	out = append(out, cut(strings.Join(head, sep), inner))

	var where facts
	add := where.add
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
	// Its dates: how old it is (not known, a cache from before it was
	// listed: left out), since when it's started, when it last changed;
	// each warmed by its age (see ageStyle)
	date := func(at time.Time) span { return span{ago(at, now), ageStyle(at, now), ""} }
	var dates []span
	if !t.Created.IsZero() {
		dates = append(dates, lab("created "), date(t.Created), lab(", "))
	}
	if !t.Started.IsZero() {
		dates = append(dates, lab("started "), date(t.Started), lab(", "))
	}
	fact(append(dates, lab("updated "), date(r.Since))...)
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
			if ref, n := pullRef(a.URL); n != "" { // a line each: its state's glyph, its title cut to fit, a link to it (a click opens it)
				line := prGlyph(t.PRs[ref]) + " #" + n
				title := dim.Render(cut(a.Title, max(inner-w(line)-1, 1)))
				prs = append(prs, prGlyph(t.PRs[ref])+" "+hyperlink("#"+n+" "+title, a.URL))
			}
		}
		if len(prs) > 0 {
			out = append(append(out, cardRule), prs...)
		}
	}
	// Its description last in it, under a rule (fetched); its title atop
	// the pane (see paneHead)
	card := out
	fetchedOK := d != nil && d.err == "" && (!d.at.IsZero() || d.static)
	if fetchedOK {
		desc := []string{dim.Render("No description")}
		if s := strings.TrimSpace(d.Issue.Description); s != "" {
			desc = markdown(s, inner, plain())
		}
		card = append(append(card, cardRule), desc...)
	}
	out = cardBox(card, width)

	return append(out, ticketState(d, width, spin)...)
}

// ticketState: a ticket's fetch, under its card: failing, why; under way,
// a spinner; done, nothing
func ticketState(d *ticketDetail, width int, spin string) []string {
	switch {
	case d != nil && d.err != "":
		return underCard(wrap(d.err, width-4, red), width)
	case d == nil || d.at.IsZero() && !d.static:
		return underCard([]string{spin + " " + blue.Render("fetching it from Linear")}, width)
	}
	return nil
}

// ticketTalk: a ticket's Discussion tab: its threads, as they came, each
// a card: its comments in full (see saidLines), each head ruled off, a
// rule between them; a resolved one, said on its head. A reply its thread's start not fetched
// (see linear_issue's limit): a card of its own. With none, so
func ticketTalk(d *ticketDetail, width int, now time.Time, spin string, seen time.Time) []string {
	lines, _ := ticketTalkStops(d, "", width, now, spin, seen)
	return lines
}

// ticketTalkStops: ticketTalk, a stop on each comment (see stop), its
// link off page (the ticket's: see commentLink)
func ticketTalkStops(d *ticketDetail, page string, width int, now time.Time, spin string, seen time.Time) ([]string, []stop) {
	if out := ticketState(d, width, spin); out != nil {
		return out, nil
	}
	if len(d.Comments) == 0 {
		return emptyCard(gComment, "No comments", width), nil
	}
	inner := max(width-4, 1)
	known := map[string]bool{}
	for _, c := range d.Comments {
		known[c.ID] = true
	}
	replies := map[string][]ticketComment{}
	for _, c := range d.Comments {
		if c.ParentID != "" && known[c.ParentID] {
			replies[c.ParentID] = append(replies[c.ParentID], c)
		}
	}
	told := func(c ticketComment) []string { // (said since my previous look: marked new)
		lines := saidLines(said{Author: c.Author.Name, Body: c.Body, At: c.CreatedAt}, inner, now, math.MaxInt)
		lines[0] = cut(lines[0]+newSince(c.CreatedAt, seen, c.Mine), inner)
		if len(lines) > 1 { // (its head ruled off, as a review thread's, see threadInlineStops)
			lines = slices.Insert(lines, 1, cardRule)
		}
		return lines
	}
	var out []string
	var stops []stop
	for group, c := range d.Comments {
		if c.ParentID != "" && known[c.ParentID] {
			continue // (in its thread's card)
		}
		reply := ticketThreadAnswer(d, c)
		lines := told(c)
		if c.ResolvedAt != nil {
			lines[0] = cut(lines[0]+dim.Render(" · "+gChecked+" resolved"), inner)
		}
		at := []stop{ticketStop(c, reply, page, 0, len(lines))}
		for _, r := range replies[c.ID] {
			lines = append(lines, cardRule)
			from := len(lines)
			lines = append(lines, told(r)...)
			at = append(at, ticketStop(r, reply, page, from, len(lines)))
		}
		for i := range at {
			at[i].group = group
		}
		stops = append(stops, boxed(at, len(out))...)
		out = append(out, cardBox(lines, width)...)
	}
	return out, stops
}

// underCard: what a detail tab tells of its content (its fetch under
// way, failing; none), apart by a line from what's above it (the
// pane's head, a card), each line centered: alike whatever the tab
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

// ageStyle: a date's, by how long ago it was: over two weeks, red; over
// one, yellow; else plain
func ageStyle(at, now time.Time) lipgloss.Style {
	switch age := now.Sub(at); {
	case age > 14*24*time.Hour:
		return red
	case age > 7*24*time.Hour:
		return yellow
	}
	return plain()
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
func (m *model) mainClone(dir string) string { return mainCloneOf(dir) }

// mainCloneOf: mainClone, asking git (off the loop)
func mainCloneOf(dir string) string {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if common := strings.TrimRight(string(out), "\n"); err == nil && common != "" {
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
	m.spawnFor(r, prompt)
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
		m.say("An agent is on it already (i: prompt it)")
		return nil
	}
	prompt := fmt.Sprintf("Start the Linear ticket %s (%s): %s. Read it and its comments, "+
		"explore the code it is about, then tell me your plan before changing anything.", r.Ticket.ID, r.URL, r.Ticket.Title)
	return m.toldAs(r, prompt, "deck: start "+r.Ticket.ID, m.spawnOnTicket(r, prompt))
}

// promptTicket (i, on a ticket with no agent): an agent on it, on my first
// prompt
func (m *model) promptTicket(r *board.Row) tea.Cmd {
	return m.openAgentAsk("agent on ", r.Ticket.ID, r.Home, func(text string) tea.Cmd {
		return m.spawnOnTicket(r, text)
	})
}

// sessionStyle: a Linear agent's session's color, as deck's own agents'
// faces (see agentFaces): running, done; none, dimmed
func sessionStyle(state string) lipgloss.Style {
	if f, ok := agentFaces[state]; ok {
		return f.style
	}
	return dim
}

// sessionSaid: a Linear agent's session on t, after its name: running
// for how long, done how long ago ("": none known)
func sessionSaid(t *board.Ticket, now time.Time) string {
	switch t.Session {
	case "running":
		return " " + sessionStyle(t.Session).Render("running") + dim.Render(" "+board.Span(now.Sub(t.SessionAt), true, false))
	case "done":
		return " " + sessionStyle(t.Session).Render("done") + dim.Render(" "+board.Span(now.Sub(t.SessionAt), false, false)+" ago")
	}
	return ""
}
