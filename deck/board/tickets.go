package board

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"deck/archive"
	"deck/source"
)

// Ticket: a Linear ticket of mine, or one a pull request names, whoever's:
// that one linked, under it only.
type Ticket struct {
	ID, Title   string // ID: API-123
	State, Type string // its state's name (In Review), its type: triage, backlog, unstarted, started, completed, canceled, duplicate; trashed: deleted
	Priority    int    // 0 none, 1 urgent, 2 high, 3 medium, 4 low
	Estimate    string
	Due         time.Time // zero: none
	Team        string
	Project     string
	Parent      string
	Labels      []string
	Started     time.Time
	Created     time.Time         // zero: not known (an older cache)
	Creator     string            // who filed it, by name ("": not known)
	Cycle       string            // yes: in its team's current one, no; "": its team has none
	PRs         map[string]string // the pull requests attached (owner/repo#number): their state, OPEN, MERGED, CLOSED
	Landing     bool              // merged, not deployed yet: in the Outbox
	Done, Subs  int               // its sub-issues done (canceled, duplicate ones too), all of them (whoever's)
	Mine        int               // its sub-issues assigned to me, open (under it, or under the work naming them)
	Unassigned  bool              // no one's: an open sub-issue of one listed, listed too
	Assignee    string            // me, someone else's name (linear-projects'), "" no one
	Delegate    string            // the agent it's delegated to (Linear's, by name), "" none
	Session     string            // its agent's latest session: running, done (as deck's own agents), "" none
	SessionAt   time.Time         // since when: its thread opened or last spoken in, the agent's reply
	Talk        string            // done lately, others' comments since, unanswered: listed again, to answer; the latest's id ("": none)
}

// Waits: on others (in validation): never needing me for its state
func (t *Ticket) Waits() bool { return TicketFace(t) == "TICKET_VALIDATION" }

// Trashed: deleted, in Linear's trash still
func (t *Ticket) Trashed() bool { return t.Type == "trashed" }

func (t *Ticket) Closed() bool {
	return t.Trashed() || t.Type == "completed" || t.Type == "canceled" || t.Type == "duplicate"
}

// Ready: likely done, to mark so
func (t *Ticket) Ready() bool { return t.Shipped() && !t.Landing && t.Done >= t.Subs }

func (b *builder) landing(t *Ticket) bool {
	for _, r := range b.rows {
		if r.Stage == StDeploying && t.PRs[prKey(r.Repo, strconv.Itoa(r.Number))] == "MERGED" {
			return true
		}
	}
	return false
}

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

// TicketKey: AGENT_PR's, for an agent on a ticket
func TicketKey(id string) string { return archive.Ticket(id) }

// ticketMention: a ticket's id, as branches and titles name them
// (tl/api-529/…, [API-466] …, OPS-1395: …)
var ticketMention = regexp.MustCompile(`(?i)\b([a-z][a-z0-9]*-[0-9]+)\b`)

// Which rows a ticket goes under first
var linkRank = map[Group]int{Iterate: 0, Mine: 1, Review: 2, Shipping: 3}

// tickets: each goes with (listed over: join) the pull request Linear links it
// to (one Linear doesn't know yet, or no pull request: whose branch or title
// names it), the least far along; on another row in each other section with some
// (twin), on the Bench too while one more is coming (underway), in the inbox
// too for those there to tell where it stands (pulls); else under its
// parent ticket (flat, under its topmost one); else in Plan. A merged one's: as
// faded as it while it deploys, then on its own at the top, to mark done
func (b *builder) tickets() {
	if len(b.in.Tickets) == 0 {
		return
	}
	known := map[string]bool{}
	for _, rec := range b.in.Tickets {
		known[strings.ToUpper(rec.Get("id"))] = true
	}
	attached := attachedTo(b.in.Tickets)
	under := map[string]int{}    // ticket id: the row it goes under (its index)
	naming := map[string][]int{} // ticket id: all those it could
	for i, r := range b.rows {
		rank, ok := linkRank[r.Group]
		if r.Child || !ok || r.Ticket != nil || r.Issue != nil || r.Stage == StDeployed {
			continue
		}
		pr := prKey(r.Repo, strconv.Itoa(r.Number))
		for _, id := range ticketsNamed(b.in.Links, pr, r.Branch+" "+r.Title, attached[pr]) {
			if !known[id] {
				continue
			}
			naming[id] = append(naming[id], i)
			if j, seen := under[id]; !seen || rank < linkRank[b.rows[j].Group] {
				under[id] = i
			}
		}
	}
	coming := map[string]bool{}
	for _, rec := range b.in.Tickets {
		id := strings.ToUpper(rec.Get("id"))
		if _, ok := under[id]; ok && b.underway(rec) {
			coming[id] = true
		}
	}
	b.join(under, naming)
	kids := map[string][]source.Record{}
	mine := map[string]int{}
	var roots []source.Record
	for _, rec := range b.in.Tickets {
		id, parent := strings.ToUpper(rec.Get("id")), strings.ToUpper(dash(rec.Get("parent")))
		if a := dash(rec.Get("assignee")); known[parent] && (a == "me" || a == "") { // no field: mine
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
	elsewhere := func(of *Row, rec source.Record) { // its pull requests of the other sections
		id := strings.ToUpper(rec.Get("id"))
		told := map[section]bool{b.rows[under[id]].section(): true}
		for _, i := range naming[id] {
			if r := b.rows[i]; r.Number != 0 && !told[r.section()] {
				told[r.section()] = true
				b.twin(of, rec, TwinKey(id)+":"+twinParts[r.section()], r.Joined)
			}
		}
		if pulls := b.pulls(rec); of.reviewed() && len(pulls) > 0 { // none at work there: not on the Bench with it
			key := TwinKey(id) + ":" + twinParts[section{Review, false}]
			at := slices.IndexFunc(b.rows, func(r *Row) bool { return r.Key == key })
			if at < 0 {
				at = len(b.rows)
				b.twin(of, rec, key, nil)
			}
			b.addPulls(b.rows[at], pulls)
		}
	}
	for _, rec := range roots {
		id := strings.ToUpper(rec.Get("id"))
		if coming[id] {
			at := len(b.rows)
			place(rec, -1, false)
			b.twin(b.rows[at], rec, TwinKey(id), b.rows[under[id]])
			elsewhere(b.rows[at], rec)
		} else if i, ok := under[id]; ok {
			at := len(b.rows)
			place(rec, i, false)
			elsewhere(b.rows[at], rec)
		} else if len(kids[id]) == 0 && b.settled(rec) { // in the projects' view alone
			done[id] = true
		} else if b.alone(rec) { // linked: there for its pull request alone
			place(rec, -1, false)
		}
	}
	for _, rec := range b.in.Tickets { // in a cycle of parents: on their own
		if b.alone(rec) {
			place(rec, -1, false)
		}
	}
}

// attachedTo: the tickets' ids, by the pull request (owner/repo#number) they
// tell attached
func attachedTo(tickets []source.Record) map[string][]string {
	attached := map[string][]string{}
	for _, rec := range tickets {
		for _, pr := range strings.Split(dash(rec.Get("prs")), ",") {
			if ref, _, _ := strings.Cut(pr, ":"); ref != "" {
				attached[ref] = append(attached[ref], strings.ToUpper(rec.Get("id")))
			}
		}
	}
	return attached
}

// ticketsNamed: the ids of those pr goes with: as Linear links it, else those
// text (its branch, its title) names and those attached to it
func ticketsNamed(links map[string][]string, pr, text string, attached []string) []string {
	if ids, told := links[pr]; told {
		return ids
	}
	var ids []string
	for _, m := range ticketMention.FindAllStringSubmatch(text, -1) {
		ids = append(ids, strings.ToUpper(m[1]))
	}
	return append(ids, attached...)
}

// TwinKey: a ticket's other row's, over its pull requests while it's on the Bench
func TwinKey(id string) string { return "prs:" + id }

// TwinKeys: all those it can have
func TwinKeys(id string) []string {
	keys := []string{TwinKey(id)}
	for _, part := range twinParts {
		keys = append(keys, TwinKey(id)+":"+part)
	}
	return keys
}

// twinParts: what ends the key of the one in each other section
var twinParts = map[section]string{{Iterate, false}: "audit", {Review, false}: "reviews", {Review, true}: "reviewing", {Shipping, false}: "outbox"}

// section: where pull requests are listed together; started: Row's
type section struct {
	group   Group
	started bool
}

func (r *Row) section() section { return section{r.Group, r.started()} }

// reviewed: a ticket under a review on the Bench
func (r *Row) reviewed() bool { return r.Child && r.Parent != nil && r.Parent.started() }

// twin: of's other row, with the pull request p (nil: on its own, in the
// inbox). Never needing me: of does, for all of them
func (b *builder) twin(of *Row, rec source.Record, key string, p *Row) {
	t := *of.Ticket
	group, stage, label := Review, StReview, ""
	if p != nil {
		group, stage, label = p.Group, p.Stage, p.Label()
	}
	r := ticketRow(key, group, &t, rec)
	r.Twin, r.Child, r.Parent, r.Stage, r.Home, r.Italic = of, p != nil, p, stage, of.Home, of.Italic
	Tag(r, ":linear", ":"+t.Type, t.State, t.Team, t.Project, strings.Join(t.Labels, " "), label)
	b.add(r, p)
}

// underway: whether an agent on the ticket has work of its own there, in none
// of its pull requests: at it, or left behind. One more to come
func (b *builder) underway(rec source.Record) bool {
	if ticketOf(rec).Closed() {
		return false
	}
	return slices.ContainsFunc(b.places[TicketKey(rec.Get("id"))], func(w work) bool {
		switch b.states[w.agent] {
		case "running", "monitoring", "attention":
			return true
		}
		return w.agent != "-" && (w.ahead > 0 || w.changes > 0)
	})
}

// join: the pull requests of a same section sharing a ticket (one alone too),
// one unit, that ticket under the first of them (listed over them all: order).
// Those sharing tickets with one of these too: all their tickets under that first
func (b *builder) join(under map[string]int, naming map[string][]int) {
	first := map[int]int{} // by pull request joined: another, up to the first
	find := func(i int) int {
		for {
			j, ok := first[i]
			if !ok || j == i {
				return i
			}
			i = j
		}
	}
	for _, id := range slices.Sorted(maps.Keys(naming)) {
		in := map[section]int{}
		for _, i := range naming[id] {
			r := b.rows[i]
			if r.Number == 0 {
				continue
			}
			if _, ok := in[r.section()]; !ok {
				in[r.section()] = i
			}
			x, y := find(i), find(in[r.section()])
			first[max(x, y)] = min(x, y)
		}
	}
	size := map[int]int{} // by first: how many joined
	for i := range first {
		size[find(i)]++
	}
	for i := range b.rows {
		if f := find(i); size[f] > 0 {
			b.rows[i].Joined, b.rows[i].Shares = b.rows[f], size[f] > 1
		}
	}
	for i, r := range b.rows { // their own children with them
		head := r
		for head.Child && head.Parent != nil {
			head = head.Parent
		}
		if head.Joined != nil {
			b.unit[r] = b.unit[head.Joined]
			b.unitOf[i] = b.unit[r]
		}
	}
	for id, i := range under {
		if f := find(i); naming[id] != nil && size[f] > 0 {
			under[id] = f
		}
	}
}

// alone: listed with no row of its work's to go under
func (b *builder) alone(rec source.Record) bool {
	key := TicketKey(rec.Get("id"))
	return rec.Get("linked") != "yes" || b.onDuty(rec) || len(b.toEnable(key)) > 0 || b.best[key] != "" // an agent: never unseen
}

func (b *builder) onDuty(rec source.Record) bool {
	return b.in.Duty.Has(rec.Get("project"), rec.Get("team"))
}

// addDuty: the open tickets of the projects I'm on duty for, those not
// listed already (linear-issues tells more of its own)
func (b *builder) addDuty() {
	if !b.in.Duty.On() {
		return
	}
	known := map[string]bool{}
	for _, rec := range b.in.Tickets {
		known[strings.ToUpper(rec.Get("id"))] = true
	}
	tickets := slices.Clone(b.in.Tickets)
	for _, rec := range b.in.Projects {
		if rec.Get("kind") != "ticket" || known[strings.ToUpper(rec.Get("id"))] || !b.onDuty(rec) || ticketOf(rec).Closed() {
			continue
		}
		if dash(rec.Get("assignee")) == "" { // linear-issues' way: no assignee there is mine
			rec = maps.Clone(rec)
			rec["assignee"] = "none"
		}
		tickets = append(tickets, rec)
	}
	b.in.Tickets = tickets
}

func (b *builder) settled(rec source.Record) bool {
	if a := dash(rec.Get("assignee")); a != "me" && a != "" {
		return false
	}
	t := ticketOf(rec)
	key := TicketKey(t.ID)
	return len(b.toEnable(key)) == 0 && t.Waits() && t.Shipped() && !b.landing(t) && t.Talk == "" && (!rec.Has("mention") || rec.Get("answered") == "yes") && b.best[key] == "" && t.Session == "" &&
		len(b.places[key]) == 0
}

// ticket: parent: the row it goes under; mine: its sub-issues of mine listed.
// In validation, never needing me but for its agent. With an agent in a
// worktree of its own, or delegated to one of Linear's: on the Bench (but one
// I'm on duty for, or mentioned on, not mine: whoever delegated it follows it).
func (b *builder) ticket(rec source.Record, parent int, sub bool, mine int) int {
	t := ticketOf(rec)
	t.Mine, t.Unassigned = mine, rec.Get("assignee") == "none"
	t.Landing = b.landing(t)
	if !t.Unassigned {
		t.Assignee = dash(rec.Get("assignee")) // me, else (a linked one's) someone else's name
		if t.Assignee == "" {
			t.Assignee = "me" // no assignee field: mine, as linear-issues listed them first
		}
	}
	key := TicketKey(t.ID)
	r := ticketRow(key, Plan, t, rec)
	duty := b.onDuty(rec)
	if t.Delegate != "" && !t.Closed() && (t.Assignee == "me" || !duty && r.Mention == "") {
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
	// Work under way (a pull request, a worktree): needing me through it alone
	// (its agent, its pull request), but once shipped
	lead := b.leads[key]
	busy := worked || len(places) > 0 || lead.pr != ""
	coming := b.underway(rec)
	// An agent's worktree on it, no branch naming it yet (detached): under
	// way, on the Bench, as a delegated one
	if (len(places) > 0 || lead.pr != "") && !worked && !t.Closed() {
		r.Group, r.Stage = Mine, StAgent
	}
	idle := t.Type == "started" && TicketFace(t) == "TICKET_STARTED" && !busy
	places, left := b.foldLeft(r, places)
	switch {
	case lead.apart:
		_, left = b.foldLeft(r, []work{lead.work})
	case lead.pr != "": // its changes: told on the pull request, being that one's
		r.Agent, r.Session, r.Dir = b.states[lead.agent], lead.agent, dash(lead.worktree)
		for _, p := range b.rows {
			if p.Key == "pr:"+lead.pr {
				p.Lead = r
			}
		}
	}
	needs := func(reasons ...string) { r.SetLevel(level(agent, b.stuckOn(key, r), append(reasons, left...)...)) }
	soon := !t.Due.IsZero() && t.Due.Sub(b.in.Now) < 48*time.Hour
	waiting := t.Cycle == "yes" && (t.Type == "unstarted" || t.Type == "backlog" || t.Type == "triage")
	open := !t.Closed() && !t.Waits() // nothing to do on it, nothing to mark done
	needs(ifs(open && (!busy && (t.Priority == 1 || soon || waiting || idle || t.Type == "triage") || t.Shipped() && !t.Landing && !coming) || t.Talk != "", "ticket"))
	r.Blink = open && t.Ready() && !coming && !t.Unassigned && t.Assignee == "me"
	if t.Unassigned {
		needs(ifs(duty && open && !busy, "ticket"))
		r.Italic = !duty
	}
	if t.Assignee != "me" && !t.Unassigned { // someone else's (linked, on duty)
		needs()
		r.Faded = len(left) == 0 || !r.NeedsMe
	}
	label := ""
	if parent >= 0 {
		p := b.rows[parent]
		r.Child, r.Parent, r.Group, r.Stage, label = true, p, p.Group, p.Stage, p.Label()
		faded := p.Faded
		for _, x := range b.rows {
			if p.Joined != nil && x.Joined == p.Joined && !x.Faded {
				faded = false
			}
		}
		if faded && !sub {
			needs()
		}
	}
	if r.Asks() { // whoever's it is
		if b.best[key] == "" {
			agent = "" // Linear's own agent at work on it doesn't answer for me
		}
		needs("mention")
		r.Faded = false
	}
	if r.ToEnable = b.toEnable(key); len(r.ToEnable) > 0 { // mine to do, whoever's it is, done or not
		needs("flag")
		r.Faded = false
	}
	// Its state's name plain (Todo's: not :todo, needing me), its type a tag
	Tag(r, ":linear", ":"+t.Type, t.State, ifs(r.Session != "", ":agent"), ifs(r.Unpushed, ":unpushed"), ifs(t.Unassigned, ":unassigned"), ifs(duty, ":duty"), ifs(r.Mention != "", ":mention"), ifs(len(r.ToEnable) > 0, ":flag"), t.Team, t.Project, strings.Join(t.Labels, " "), label)
	at := len(b.rows)
	var under *Row
	if parent >= 0 {
		under = b.rows[parent]
	}
	b.add(r, under)
	if len(places) > 0 {
		b.places[key] = places
		b.addPlaces(r, key)
	}
	if !r.reviewed() { // else on its other row
		b.addPulls(r, b.pulls(rec))
	}
	return at
}

type pull struct {
	PR, State, Title, Author string
	Add, Del                 int
	At                       int64
}

// pulls: the pull requests of a ticket not mine, mentioning me or that I'm on
// duty for, those closed too, but those with a row already
func (b *builder) pulls(rec source.Record) []pull {
	var pulls []pull
	if json.Unmarshal([]byte(rec.Get("pulls")), &pulls) != nil { // -: none
		return nil
	}
	return slices.DeleteFunc(pulls, func(p pull) bool {
		return slices.ContainsFunc(b.rows, func(r *Row) bool { return r.Key == "pr:"+p.PR })
	})
}

// addPulls: rows under it, telling where it stands. Never needing me
func (b *builder) addPulls(of *Row, pulls []pull) {
	for _, p := range pulls {
		repo, number, _ := strings.Cut(p.PR, "#")
		key := "pr:" + p.PR
		r := &Row{Key: key, Group: Review, Stage: StReview, Child: true, Parent: of, Repo: repo, Number: num(number), Title: p.Title,
			Author: p.Author, Creator: p.Author, Bot: b.isBot(p.Author), Review: p.State, Since: time.Unix(p.At, 0), Sized: true,
			Add: p.Add, Del: p.Del, URL: "https://github.com/" + repo + "/pull/" + number, Task: "review"}
		Tag(r, "#"+number, of.Ticket.ID)
		b.add(r, of)
	}
}

// PlanProject: "": no project, or not a ticket's
func PlanProject(r *Row) string {
	for r.Child && r.Parent != nil {
		r = r.Parent
	}
	if r.Ticket == nil {
		return ""
	}
	return r.Ticket.Project
}

func ticketOf(rec source.Record) *Ticket {
	t := &Ticket{ID: rec.Get("id"), Title: dash(rec.Get("title")), State: dash(rec.Get("state")), Type: rec.Get("type"),
		Priority: num(rec.Get("priority")), Estimate: dash(rec.Get("estimate")), Team: dash(rec.Get("team")),
		Project: dash(rec.Get("project")), Parent: dash(rec.Get("parent")), Started: epoch(rec.Get("started")),
		Created: epoch(rec.Get("created")), Cycle: dash(rec.Get("cycle")), Delegate: dash(rec.Get("delegate")),
		Creator: dash(rec.Get("creator")), Talk: dash(rec.Get("talk"))}
	if rec.Get("heard") == "yes" { // acknowledged: done, no more
		t.Talk = ""
	}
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

func subsOf(rec source.Record) (done, all int) {
	d, n, _ := strings.Cut(rec.Get("subs"), "/")
	return num(d), num(n)
}

// prsOf: a record's pull requests (owner/repo#number:STATE, comma
// separated); nil: none.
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

func ticketRow(key string, g Group, t *Ticket, rec source.Record) *Row {
	return &Row{Key: key, Group: g, Stage: StTicket, Project: t.ID, Title: t.Title, Author: t.ID,
		CI: TicketFace(t), Review: PriorityFace(t.Priority), Since: epoch(rec.Get("updated")), URL: rec.Get("url"),
		Ticket: t, Mention: dash(rec.Get("mention")), Answered: rec.Get("answered") == "yes"}
}

// TicketFace: started ones are told apart by their names: Linear's MCP tells
// no state's color or place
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

// StateRank: by type; started ones by their names, Linear telling no
// position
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

var qaWord = regexp.MustCompile(`(?i)\bQA\b`)

func PriorityFace(p int) string {
	if f, ok := map[int]string{1: "URGENT", 2: "HIGH", 3: "MEDIUM", 4: "LOW"}[p]; ok {
		return f
	}
	return "NO_PRIORITY"
}
