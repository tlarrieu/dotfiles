package board

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"deck/source"
)

// Ticket: a Linear ticket assigned to me, as linear-issues lists it (its
// fields there; or one a pull request listed names, whoever's: linked,
// under it only): what its row and its Ticket tab tell
type Ticket struct {
	ID, Title   string // ID: API-123
	State, Type string // its state's name (In Review), its type: triage, backlog, unstarted, started (closed, in the projects' view: completed, canceled, duplicate)
	Priority    int    // 0 none, 1 urgent, 2 high, 3 medium, 4 low
	Estimate    string
	Due         time.Time // zero: none
	Team        string
	Project     string
	Parent      string // its parent ticket's ID
	Labels      []string
	Started     time.Time
	Created     time.Time         // zero: not known (a cache from before it was listed)
	Creator     string            // who filed it, by name ("": not known)
	Cycle       string            // yes: in its team's current one, no; "": its team has none
	PRs         map[string]string // the pull requests attached (owner/repo#number): their state, OPEN, MERGED, CLOSED
	Landing     bool              // one merged still on its way: in the Outbox, not deployed yet (see landing)
	Done, Subs  int               // its sub-issues done (canceled, duplicate ones too), all of them (whoever's)
	Mine        int               // its sub-issues assigned to me, open (under it, or under the work naming them)
	Unassigned  bool              // no one's: an open sub-issue of one listed, listed too (see linear-issues)
	Assignee    string            // me, someone else's name (linear-projects'), "" no one
	Delegate    string            // the agent it's delegated to (Linear's, by name), "" none
	Session     string            // its agent's latest session: running, done (as deck's own agents), "" none
	SessionAt   time.Time         // since when: its thread opened or last spoken in, the agent's reply
	Talk        string            // done lately, others' comments since, unanswered (see linear-issues): listed again, to answer; the latest's id ("": none)
}

// Waits: whether t waits on others, nothing for me to do on it (in
// validation): never needing me for its state, nor to mark done
func (t *Ticket) Waits() bool { return TicketFace(t) == "TICKET_VALIDATION" }

// Closed: whether t is done, canceled or a duplicate (the projects' view
// lists those closed lately, see linear-projects)
func (t *Ticket) Closed() bool {
	return t.Type == "completed" || t.Type == "canceled" || t.Type == "duplicate"
}

// Ready: whether t is likely done, to mark so: shipped (see Shipped) and
// landed (none still deploying, see Landing), its sub-issues (if any) done
func (t *Ticket) Ready() bool { return t.Shipped() && !t.Landing && t.Done >= t.Subs }

// landing: whether one of t's merged pull requests is still on its way:
// its row in the Outbox, not deployed yet (deployed, or not there at all: landed)
func (b *builder) landing(t *Ticket) bool {
	for _, r := range b.rows {
		if r.Stage == StDeploying && t.PRs[prKey(r.Repo, strconv.Itoa(r.Number))] == "MERGED" {
			return true
		}
	}
	return false
}

// Shipped: whether all the pull requests attached to t are done with, one
// merged at least: the ticket itself likely done
func (t *Ticket) Shipped() bool {
	merged := false
	for _, state := range t.PRs {
		switch state {
		case "MERGED":
			merged = true
		case "CLOSED":
		default:
			return false
		}
	}
	return merged
}

// TicketKey: what an agent on ticket id works on, as a pull request's
// agent its owner/repo#number (AGENT_PR, see agent-spawn)
func TicketKey(id string) string { return "linear:" + id }

// ticketMention: a ticket's id, as branches and titles name them
// (tl/api-529/…, [API-466] …, OPS-1395: …)
var ticketMention = regexp.MustCompile(`(?i)\b([a-z][a-z0-9]*-[0-9]+)\b`)

// Which rows a ticket goes under first: my pull requests open, then my
// work not on GitHub yet, reviews, those on their way
var linkRank = map[Group]int{Iterate: 0, Mine: 1, Review: 2, Shipping: 3}

// tickets: each ticket under the row (not a child: a pull request, local
// work, an agent) whose branch or title names it, or whose pull request
// it's attached to (as Linear tells), a merged one's while it deploys
// alone (as faded as it, nothing to do yet; deployed: done with, the
// ticket on its own, at the top, to mark done), else under its parent
// ticket (a sub-issue of it, listed: flat under its topmost one, in tree
// order), else in Plan
func (b *builder) tickets() {
	if len(b.in.Tickets) == 0 {
		return
	}
	known := map[string]bool{}
	for _, rec := range b.in.Tickets {
		known[strings.ToUpper(rec.Get("id"))] = true
	}
	attached := map[string][]string{} // a pull request (owner/repo#number): the tickets attached to it
	for _, rec := range b.in.Tickets {
		for _, pr := range strings.Split(dash(rec.Get("prs")), ",") {
			if ref, _, _ := strings.Cut(pr, ":"); ref != "" {
				attached[ref] = append(attached[ref], strings.ToUpper(rec.Get("id")))
			}
		}
	}
	under := map[string]int{} // ticket id: the row it goes under (its index)
	for i, r := range b.rows {
		rank, ok := linkRank[r.Group]
		if r.Child || !ok || r.Ticket != nil || r.Issue != nil || r.Stage == StDeployed {
			continue
		}
		var ids []string
		for _, m := range ticketMention.FindAllStringSubmatch(r.Branch+" "+r.Title, -1) {
			ids = append(ids, strings.ToUpper(m[1]))
		}
		if r.Number != 0 {
			ids = append(ids, attached[prKey(r.Repo, strconv.Itoa(r.Number))]...)
		}
		for _, id := range ids {
			if j, seen := under[id]; known[id] && (!seen || rank < linkRank[b.rows[j].Group]) {
				under[id] = i
			}
		}
	}
	// The sub-issues not named by any work, under their parent's row
	kids := map[string][]source.Record{}
	mine := map[string]int{}
	var roots []source.Record
	for _, rec := range b.in.Tickets {
		id, parent := strings.ToUpper(rec.Get("id")), strings.ToUpper(dash(rec.Get("parent")))
		if a := dash(rec.Get("assignee")); known[parent] && (a == "me" || a == "") { // (no field: mine)
			mine[parent]++
		}
		if _, worked := under[id]; !worked && known[parent] && parent != id {
			kids[parent] = append(kids[parent], rec)
		} else {
			roots = append(roots, rec)
		}
	}
	done := map[string]bool{}
	var place func(rec source.Record, parent int, sub bool)
	place = func(rec source.Record, parent int, sub bool) {
		id := strings.ToUpper(rec.Get("id"))
		if done[id] {
			return
		}
		done[id] = true
		at := b.ticket(rec, parent, sub, mine[id])
		for _, k := range kids[id] {
			place(k, at, true)
		}
	}
	for _, rec := range roots {
		id := strings.ToUpper(rec.Get("id"))
		if i, ok := under[id]; ok {
			place(rec, i, false)
		} else if len(kids[id]) == 0 && b.settled(rec) { // (in the projects' view alone)
			done[id] = true
		} else if rec.Get("linked") != "yes" { // (linked: there for its pull request alone)
			place(rec, -1, false)
		}
	}
	for _, rec := range b.in.Tickets { // in a cycle of parents: on their own
		if rec.Get("linked") != "yes" {
			place(rec, -1, false)
		}
	}
}

// settled: whether a ticket of mine, on its own (no work naming it), has
// nothing for me: waiting on others (in validation, see Waits), its pull
// requests shipped (see Shipped) and landed (see landing), no one else's
// word last (Talk), no agent on it (mine, nor Linear's), no worktree: not
// in the list, in the projects' view alone (its tickets: linear-projects')
func (b *builder) settled(rec source.Record) bool {
	if a := dash(rec.Get("assignee")); a != "me" && a != "" {
		return false
	}
	t := ticketOf(rec)
	key := TicketKey(t.ID)
	return t.Waits() && t.Shipped() && !b.landing(t) && t.Talk == "" && b.best[key] == "" && t.Session == "" &&
		len(b.places[key]) == 0
}

// ticket: a ticket's row, in Plan (under the row at index parent, its unit's
// last: as faded as it, but for its agent needing me; a sub-issue under its
// parent ticket's, sub: as it is), its id where a pull request's author
// shows; where it is, returned. mine: its sub-issues of mine listed. Its faces: its state, its priority. Needing me:
// urgent, due within two days (or overdue), in triage, in the current
// cycle and not started, started (not in review) with no work on it: no
// branch nor pull request naming it, no agent; or shipped (see Shipped)
// and landed (see landing): to mark done; done, but talked about since
// (Talk): to answer. In validation (see Waits): never but for that (its
// talk then: someone else's word last); shipped and landed, nothing for
// me: not listed at all (see settled). No one's: never, but for its agent. An agent on it in its
// own worktree: on the row (see fold), the ticket on the Bench. Delegated to an agent (Linear's):
// on the Bench, as work under way (its pull request, once attached and shown:
// under it, see tickets), never needing me while its session runs (as my
// own agents; done: see deck's sessions, its seen marks telling)
func (b *builder) ticket(rec source.Record, parent int, sub bool, mine int) int {
	t := ticketOf(rec)
	t.Mine, t.Unassigned = mine, rec.Get("assignee") == "none"
	t.Landing = b.landing(t)
	if !t.Unassigned {
		t.Assignee = dash(rec.Get("assignee")) // me, else (a linked one's) someone else's name
		if t.Assignee == "" {
			t.Assignee = "me" // (no assignee field: mine, as linear-issues listed them first)
		}
	}
	key := TicketKey(t.ID)
	r := ticketRow(key, Plan, t, rec)
	if t.Delegate != "" && !t.Closed() {
		r.Group, r.Stage = Mine, StAgent
	}
	agent := b.best[key]
	if agent == "" && t.Session == "running" {
		agent = "running"
	}
	if b.in.MainCheckout != "" {
		r.Home = b.in.MainCheckout
	}
	places := b.places[key]
	worked := parent >= 0 && !sub // under the work naming it
	// Its work under way (a pull request, a worktree on it): needing me
	// through it alone (its agent, its pull request), but once shipped
	busy := worked || len(places) > 0
	// An agent's worktree on it, no branch naming it yet (detached): under
	// way, on the Bench, as a delegated one
	if len(places) > 0 && !worked && !t.Closed() {
		r.Group, r.Stage = Mine, StAgent
	}
	idle := t.Type == "started" && TicketFace(t) == "TICKET_STARTED" && !busy
	places, _ = b.fold(r, places)
	soon := !t.Due.IsZero() && t.Due.Sub(b.in.Now) < 48*time.Hour
	waiting := t.Cycle == "yes" && (t.Type == "unstarted" || t.Type == "backlog" || t.Type == "triage")
	stuck := b.stuckPR[key] || r.Session != "" && b.stuck[r.Session]
	open := !t.Closed() && !t.Waits() // (closed, waiting on others: nothing to do on it, nothing to mark done)
	r.SetLevel(level(agent, stuck, ifs(open && (!busy && (t.Priority == 1 || soon || waiting || idle || t.Type == "triage") || t.Shipped() && !t.Landing) || t.Talk != "", "ticket")))
	r.Blink = open && t.Ready() && !t.Unassigned && t.Assignee == "me"
	if t.Unassigned { // no one's: in italics, needing me only for an agent on it
		r.SetLevel(level(agent, stuck))
		r.Italic = true
	}
	if t.Assignee != "me" && !t.Unassigned { // someone else's (linked): faded, as their row in the projects' view
		r.SetLevel(level(agent, stuck))
		r.Faded = true
	}
	label := ""
	if parent >= 0 {
		p := b.rows[parent]
		r.Child, r.Parent, r.Group, r.Stage, label = true, p, p.Group, p.Stage, p.Label()
		if p.Faded && !sub {
			r.SetLevel(level(agent, stuck))
		}
	}
	// Its state's name plain (Todo's: not :todo, needing me), its type a tag
	Tag(r, ":linear", ":"+t.Type, t.State, ifs(r.Session != "", ":agent"), ifs(t.Unassigned, ":unassigned"), t.Team, t.Project, strings.Join(t.Labels, " "), label)
	at := len(b.rows)
	var under *Row
	if parent >= 0 {
		under = b.rows[parent]
	}
	b.add(r, under)
	if len(places) > 0 { // its other agents' worktrees: under it, in its unit
		b.places[key] = places
		b.addPlaces(r, key)
	}
	return at
}

// PlanProject: the project of the ticket heading r's unit in Plan, as Plan
// is ordered by ("": none, a ticket of no project, or not a ticket's)
func PlanProject(r *Row) string {
	for r.Child && r.Parent != nil {
		r = r.Parent
	}
	if r.Ticket == nil {
		return ""
	}
	return r.Ticket.Project
}

// ticketOf: a ticket, its fields as linear-issues and linear-projects
// list them
func ticketOf(rec source.Record) *Ticket {
	t := &Ticket{ID: rec.Get("id"), Title: dash(rec.Get("title")), State: dash(rec.Get("state")), Type: rec.Get("type"),
		Priority: num(rec.Get("priority")), Estimate: dash(rec.Get("estimate")), Team: dash(rec.Get("team")),
		Project: dash(rec.Get("project")), Parent: dash(rec.Get("parent")), Started: epoch(rec.Get("started")),
		Created: epoch(rec.Get("created")), Cycle: dash(rec.Get("cycle")), Delegate: dash(rec.Get("delegate")),
		Creator: dash(rec.Get("creator")), Talk: dash(rec.Get("talk"))}
	if state, at, ok := strings.Cut(rec.Get("session"), ":"); ok && (state == "running" || state == "done") {
		t.Session, t.SessionAt = state, epoch(at)
	}
	if d, err := time.ParseInLocation("2006-01-02", rec.Get("due"), time.Local); err == nil {
		t.Due = d
	}
	if l := dash(rec.Get("labels")); l != "" {
		t.Labels = strings.Split(l, ",")
	}
	t.Done, t.Subs = subsOf(rec)
	t.PRs = prsOf(rec)
	return t
}

// subsOf: a record's sub-issues (done/total): those done, all of them
func subsOf(rec source.Record) (done, all int) {
	d, n, _ := strings.Cut(rec.Get("subs"), "/")
	return num(d), num(n)
}

// prsOf: a record's pull requests (owner/repo#number:STATE, comma
// separated), by reference, their state; nil: none
func prsOf(rec source.Record) map[string]string {
	prs := dash(rec.Get("prs"))
	if prs == "" {
		return nil
	}
	out := map[string]string{}
	for _, pr := range strings.Split(prs, ",") {
		ref, state, _ := strings.Cut(pr, ":")
		out[ref] = state
	}
	return out
}

// ticketRow: ticket t's row, under key, in group g: its id where a pull
// request's author shows, its faces its state and priority
func ticketRow(key string, g Group, t *Ticket, rec source.Record) *Row {
	return &Row{Key: key, Group: g, Stage: StTicket, Project: t.ID, Title: t.Title, Author: t.ID,
		CI: TicketFace(t), Review: PriorityFace(t.Priority), Since: epoch(rec.Get("updated")), URL: rec.Get("url"),
		Ticket: t}
}

// TicketFace: the face of a ticket's state: its type, those in review, on
// hold and in validation apart (started ones, to Linear, which tells no
// state's color or place to its MCP: their names told instead)
func TicketFace(t *Ticket) string {
	if t.Type == "started" {
		switch state := strings.ToLower(t.State); {
		case strings.Contains(state, "review"):
			return "TICKET_REVIEW"
		case strings.Contains(state, "hold"):
			return "TICKET_HOLD"
		case strings.Contains(state, "validation"):
			return "TICKET_VALIDATION"
		}
	}
	return "TICKET_" + strings.ToUpper(t.Type)
}

// StateRank: where a status goes among its team's, in Linear's order: by
// type, then (started ones, Linear telling no position) in progress, on
// hold, in review, then validation, verification, QA: by their names (as
// linear_states sorts them; a list kept from before, sorted again)
func StateRank(name, typ string) [2]int {
	types := map[string]int{"triage": 0, "backlog": 1, "unstarted": 2, "started": 3, "completed": 4, "canceled": 5, "duplicate": 6}
	t, ok := types[typ]
	if !ok {
		t = len(types)
	}
	started := 0
	switch n := strings.ToLower(name); {
	case strings.Contains(n, "validat") || strings.Contains(n, "verif") || qaWord.MatchString(name):
		started = 3
	case strings.Contains(n, "review"):
		started = 2
	case strings.Contains(n, "hold"):
		started = 1
	}
	return [2]int{t, started}
}

// qaWord: QA, a word of a status's name
var qaWord = regexp.MustCompile(`(?i)\bQA\b`)

// PriorityFace: the face of a ticket's priority
func PriorityFace(p int) string {
	if f, ok := map[int]string{1: "URGENT", 2: "HIGH", 3: "MEDIUM", 4: "LOW"}[p]; ok {
		return f
	}
	return "NO_PRIORITY"
}
