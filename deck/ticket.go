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

type ticketDetail struct {
	Issue struct {
		Description string
		Attachments []struct{ Title, URL string }
		// Its head, as a row's; the peek's own is not listed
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
		Username string `json:"displayName"` // to mention them
	}
	Body       string
	CreatedAt  time.Time  `json:"createdAt"`
	ResolvedAt *time.Time `json:"resolvedAt"` // its thread's first comment's
	Mine       bool       // I wrote it
}

const ticketFresh = 2 * time.Minute

type ticketMsg struct {
	id  string
	d   *ticketDetail
	err string
}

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
	landed(m.tickets, msg.id, msg.d, msg.err, m.now)
}

// ticketPane: its Discussion tab counted once fetched
func (m *model) ticketPane(r *board.Row, width, height int) string {
	d := m.tickets[r.Ticket.ID]
	fetching := d == nil || d.at.IsZero() && !d.static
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

// paneTab: its pill's name, its content (built only when shown), whether
// it's a card joined to the pane's head
type paneTab struct {
	tab     int
	name    string
	content func() []string
	join    bool
}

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

type facts []span

func (f *facts) add(parts ...span) {
	if len(*f) > 0 {
		*f = append(*f, lab(", "))
	}
	*f = append(*f, parts...)
}

func val(s string) span { return span{s, plain(), ""} }
func lab(s string) span { return span{s, dim, ""} }

func ticketTab(r *board.Row, d *ticketDetail, width int, now time.Time, spin string) []string {
	t := r.Ticket
	var out []string
	inner := max(width-4, 1)
	fact := func(parts ...span) { out = append(out, mdWrap(parts, inner, "", "")...) }
	sep := dim.Render(" · ")

	var head []string
	for _, name := range []string{r.CI, r.Review} {
		if f, ok := faces[name]; ok {
			if name == r.CI {
				head = append(head, f.style.Render(f.glyph+" ")+" "+f.style.Render(strings.ToLower(t.State)))
			} else {
				head = append(head, f.style.Render(f.glyph+" "))
			}
		}
	}
	switch {
	case t.Unassigned || t.Assignee == "":
		head = append(head, dim.Render(gUnassigned+" "))
	case t.Assignee == "me":
		head = append(head, accent.Render(gAssignee+" me"))
	default:
		head = append(head, dim.Render(gAssignee+" ")+plain().Render(t.Assignee))
	}
	if t.Delegate != "" {
		head = append(head, sessionStyle(t.Session).Render(gAppUser+" ")+plain().Render(t.Delegate)+sessionSaid(t, now))
	}
	if len(t.Labels) > 0 {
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
	// Its dates, each warmed by its age. Not known (a cache from before it
	// was listed): left out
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

func ticketState(d *ticketDetail, width int, spin string) []string {
	switch {
	case d != nil && d.err != "":
		return underCard(wrap(d.err, width-4, red), width)
	case d == nil || d.at.IsZero() && !d.static:
		return underCard([]string{spin + " " + blue.Render("fetching it from Linear")}, width)
	}
	return nil
}

// ticketTalk: a ticket's Discussion tab, its threads as cards. A reply whose
// thread's start is not fetched: a card of its own
func ticketTalk(d *ticketDetail, width int, now time.Time, spin string, seen time.Time) []string {
	lines, _ := ticketTalkStops(d, "", width, now, spin, seen)
	return lines
}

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
	told := func(c ticketComment) []string { // said since my previous look: marked new
		lines := saidLines(said{Author: c.Author.Name, Body: c.Body, At: c.CreatedAt}, inner, now, math.MaxInt)
		lines[0] = cut(lines[0]+newSince(c.CreatedAt, seen, c.Mine), inner)
		if len(lines) > 1 { // its head ruled off, as a review thread's
			lines = slices.Insert(lines, 1, cardRule)
		}
		return lines
	}
	var out []string
	var stops []stop
	for group, c := range d.Comments {
		if c.ParentID != "" && known[c.ParentID] {
			continue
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

func prGlyph(state string) string {
	glyph := gPullRequest
	switch state {
	case "MERGED":
		glyph = gMerged
	case "CLOSED":
		glyph = gPullClosed
	}
	return prStateStyle(state).Render(glyph + " ") // over the two cells kitty draws it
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

func ageStyle(at, now time.Time) lipgloss.Style {
	switch age := now.Sub(at); {
	case age > 14*24*time.Hour:
		return red
	case age > 7*24*time.Hour:
		return yellow
	}
	return plain()
}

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
// prompt; its description and comments only when fetched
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

func (m *model) spawnOnTicket(r *board.Row, prompt string) tea.Cmd {
	if r.Home == "" || !dirExists(r.Home) {
		m.say("No main checkout here for an agent to work in (see ~/.project)")
		return nil
	}
	return m.spawnFresh(r, m.mainClone(r.Home), r.Ticket.ID, prompt, "AGENT_PR="+board.TicketKey(r.Ticket.ID),
		"AGENT_CONTEXT="+ticketContext(r, m.tickets[r.Ticket.ID]))
}

// mainClone: the clone dir is a worktree of, or dir itself if a clone
func (m *model) mainClone(dir string) string { return mainCloneOf(dir) }

// mainCloneOf: asks git, off the loop
func mainCloneOf(dir string) string {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if common := strings.TrimRight(string(out), "\n"); err == nil && common != "" {
		return filepath.Dir(common)
	}
	return dir
}

// spawnFresh: an agent for r (what: as the notes name it), on its first
// prompt, env added (AGENT_PR, AGENT_CONTEXT): in its own worktree of the
// clone home, at its default branch as on origin now (fetched first). Not
// one job at a time: its egg shows it's on its way, other keys keep working
func (m *model) spawnFresh(r *board.Row, home, what, prompt string, env ...string) tea.Cmd {
	m.spawnFor(r, prompt)
	env = append([]string{"AGENT_DIR=" + home}, env...)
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
		return spawnMsg{key: key, at: asked, env: append(env, "AGENT_AT="+at), prompt: prompt}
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

// notSpawned: the spawn begun at at, unless another one was since
func (m *model) notSpawned(key string, at time.Time) {
	if began, ok := m.spawns[key]; ok && began.Equal(at) {
		delete(m.spawns, key)
	}
}

func (m *model) gotSpawn(msg spawnMsg) {
	if msg.prompt == "" {
		m.notSpawned(msg.key, msg.at)
		m.failed("%s", msg.note)
		return
	}
	m.run(msg.env, "agent-spawn", msg.prompt)
}

var clones sync.Map

// lockClone: one fetch at a time in a clone (git locks its refs: two at
// once, one fails), returning its unlock
func lockClone(dir string) func() {
	mu, _ := clones.LoadOrStore(dir, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	return mu.(*sync.Mutex).Unlock
}

func (m *model) startTicket(r *board.Row) tea.Cmd {
	if r.Session != "" {
		m.say("An agent is on it already (i: prompt it)")
		return nil
	}
	prompt := fmt.Sprintf("Start the Linear ticket %s (%s): %s. Read it and its comments, "+
		"explore the code it is about, then tell me your plan before changing anything.", r.Ticket.ID, r.URL, r.Ticket.Title)
	return m.toldAs(r, prompt, "deck: start "+r.Ticket.ID, m.spawnOnTicket(r, prompt))
}

func (m *model) promptTicket(r *board.Row) tea.Cmd {
	return m.openAgentAsk("agent on ", r.Ticket.ID, r.Home, func(text string) tea.Cmd {
		return m.spawnOnTicket(r, text)
	})
}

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
