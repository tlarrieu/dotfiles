// Package board turns the trackers' records and the agents into rows: the
// agents and local work joined to the pull requests they're on (findAgents,
// findLocalWork, findLooseAgents), a row for each (agent, mine, local,
// review, addPlaces), and what needs me (needsMe). In sections: first,
// Plan: my Linear tickets no work is on yet (see tickets.go), then Errors:
// the Sentry issues followed (see issues.go); then Mine, Iterate, Review,
// Shipping. By group, see order; deck shows them in sections of its own
// (Errors and Review in the inbox with Plan, a review under way on the
// bench: see its sectionOf). The
// projects' view's rows apart, in Projects (see projects.go)
package board

import (
	"cmp"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"deck/source"
)

type Group int

const (
	Plan    Group = iota // my Linear tickets, no work on them yet
	Errors               // Sentry's issues, to triage
	Mine                 // nothing on GitHub yet: agents, local work
	Iterate              // mine, a pull request open
	Review
	Shipping // mine, auto-merging and approved, queued, deploying or deployed
	Projects // the projects' view's: my Linear projects' tickets, my teams' boards' (see projects.go)
)

// Stage is where a row stands, in order. A pull request's
// checkouts (children) take its stage
type Stage int

const (
	StAgent Stage = iota
	StOpen
	StLocal
	StReview
	StTeam
	StIssue
	StTicket
	StAuto
	StQueued
	StDeploying
	StDeployed
)

// Shipping ones go to the Outbox: needing nothing from me, but for a merge
// queue failing them
func (s Stage) Shipping() bool { return s >= StQueued }

// Merge: what the merge queue can do with one of my pull requests. Queue is
// out (ready to join it), page (not ready: its page's merge box) or in
// (queued: can leave it)
type Merge struct {
	Queue                    string
	CI, Review, State, Teams string
	Threads, Comments        int
}

type Row struct {
	Key    string // stable across reloads
	Group  Group
	Stage  Stage
	Child  bool // a pull request's other checkout, under its row
	Parent *Row // a child's: that pull request's row
	Pinned bool // my main checkout's (it, or a child of its)

	Repo          string
	Number        int
	Title, Author string
	Bot           bool   // a pull request a bot opened (its author: see isBot)
	Creator       string // who opened a pull request (me too), its login: atop its pane ("": not known)
	Project       string // where a pull request's CI and review show (agents, local work)

	CI, Review string // faces
	CIRunning  bool   // checks still running (a failing one's: not all done)
	Stack      string // its place in its stack: <position>/<size> ("": in none)
	Italic     bool
	Tint       string // the review face warmed by the wait: yellow, red
	Add, Del   int
	Sized      bool // shows its size (pull requests)
	PlainSize  bool // uncolored (on its way: nothing to weigh)

	Since   time.Time     // the time column: since then…
	ETA     time.Duration // …or time left to merge (queued)
	Seconds bool          // seconds under a minute (an agent's turn)

	Auto              bool
	QueuePos          int
	Threads, Comments int
	Drafts            int // comments in my pending review (only I see them, until I submit it)
	Ahead, Changed    int
	Lines             Lines // its changes', as last counted
	Tended            bool  // an agent works where its changes lie
	Agent             string
	Main              bool // my main checkout's own row: the pin

	NeedsMe bool     // its level lit (see SetLevel)
	Reasons []string // my pull request's, why it needs me (see openReasons: ci, conflict, queue...)
	Level   Level    // how much it needs me (see level)
	Faded   bool     // needs nothing from me (team reviews included)
	// A ticket of the projects' view's (see Spaces): another area's, by its
	// labels; its labels' glyphs, those set (see Labels)
	Elsewhere bool
	Glyphs    []string
	Blink     bool // a ticket to mark done: its pull requests merged, its sub-issues done (see Ticket.Ready)

	// Actions
	URL, QueueURL string
	QueueCommit   string // in the merge queue: its merge group's commit, whose checks matter now
	Task          string // agent-pr's: fix, review
	Session       string // the agent on it (Enter, prompts)
	Dir           string // Enter's terminal
	At            string // agent-pr --in
	Home          string // where a new agent starts, without a pull request
	Unpushed      bool   // its branch has commits GitHub hasn't
	Draft         bool   // a pull request of mine, open, as a draft (see s, prstatus.go)
	Closed        bool   // a pull request of mine closed from deck, until its rerun drops it (see prstatus.go)
	Space         string // the projects' view's: the space it's in (see Space.Key)
	Merge         *Merge
	Issue         *Issue  // a Sentry issue's (see issues.go)
	Ticket        *Ticket // a Linear ticket's (see tickets.go)
	Branch        string  // the branch it's on, its pull request's head ("": none known)

	Search string // what the filter matches: shown text and tags
}

// Label: #number, else its project
func (r *Row) Label() string {
	if r.Number != 0 {
		return fmt.Sprintf("#%d", r.Number)
	}
	return r.Project
}

// Inputs: everything Build reads (see Load)
type Inputs struct {
	Now                  time.Time
	Mine, Reviews, Work  []source.Record
	Issues               []source.Record          // sentry-issues'
	Tickets              []source.Record          // linear-issues'
	Projects             []source.Record          // linear-projects'
	Agents               []source.Record          // agent-list's
	AgentFiles           map[string]source.Record // state files, by session
	MainCheckout         string                   // ~/.project's worktree
	MainBranch, MainRepo string                   // as it is now
	ShortNames           map[string]string        // deck's agents.projects setting
	Bots                 map[string]bool          // deck's github.bots setting: logins, lowercased
	Titles               map[string]string        // agents' session titles
	Worktrees            map[string]Worktree      // agents' roots
	Failing              map[string]bool          // the running agents failing over and over (see transcript.Failing), by session
}

type Worktree struct{ Common, Branch string }

// Lines: uncommitted lines (none known: a cache from before they were, say)
type Lines struct{ Added, Changed, Removed int }

// linesOf: a local-work record's, added/changed/removed
func linesOf(s string) (l Lines) {
	if p := strings.Split(s, "/"); len(p) == 3 {
		l = Lines{num(p[0]), num(p[1]), num(p[2])}
	}
	return l
}

// work: a local-work record, as findLocalWork passes them around
type work struct {
	repo, clone, branch, worktree, upstream string
	ahead, changes                          int
	agent                                   string
	time                                    string
	lines                                   Lines
}

func workOf(r source.Record) work {
	return work{r.Get("repo"), r.Get("clone"), r.Get("branch"), r.Get("worktree"), r.Get("upstream"),
		num(r.Get("ahead")), num(r.Get("changes")), r.Get("agent"), r.Get("time"), linesOf(r.Get("lines"))}
}

func num(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func epoch(s string) time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || s == "-" {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// agentOn: the state of the agents on pull request pr (see best), or of
// the one its row r shows (on its head branch, started on something else:
// a ticket, an issue), whichever wants me more (see wants)
func (b *builder) agentOn(pr string, r *Row) string {
	if wants[r.Agent] > wants[b.best[pr]] {
		return r.Agent
	}
	return b.best[pr]
}

// stuckOn: whether the agent agentOn tells (pr's, or the one r shows) is
// stuck: at work StuckAfter or more since its turn started, or failing over
// and over (see Inputs.Failing)
func (b *builder) stuckOn(pr string, r *Row) bool {
	return b.stuckPR[pr] || r.Session != "" && b.stuck[r.Session]
}

// wants: which agent's state a pull request's row shows, of those on it
var wants = map[string]int{"attention": 4, "done": 3, "running": 2, "monitoring": 2, "idle": 1}

type builder struct {
	in        Inputs
	states    map[string]string // agent state, by session
	agentPRs  map[string]string // the pull request each works on
	best      map[string]string // the state shown, by pull request
	stuck     map[string]bool   // the agents stuck (see stuckOn), by session
	stuckPR   map[string]bool   // the pull requests one is stuck on
	headsAt   map[string]work
	places    map[string][]work
	localWork []work
	loose     []source.Record
	linked    map[string][]source.Record // Sentry issues, under the pull request linking them (see linkIssues)
	unlinked  []source.Record            // the others: in the inbox (Errors)
	rows      []*Row
	unitOf    []int           // each row's unit: a row of its own, and its children
	unit      map[*Row]int    // the same, by row
	listed    map[string]bool // what has rows of its own: pull requests (owner/repo#number), issues, tickets (their keys)
	mineKeys  map[string]bool // my pull requests (an agent's assigned to me too): never under Review
	asked     map[string]bool // those of mine a review is asked of me on (or a team of mine), not approved by me yet
}

func Build(in Inputs) []*Row {
	b := &builder{in: in, unit: map[*Row]int{}}
	b.findAgents()
	b.listed = b.list()
	b.findAsked()
	b.findLocalWork()
	b.findLooseAgents()
	b.linkIssues()

	for _, a := range b.loose {
		b.agent(a)
	}
	for _, r := range in.Mine {
		b.mine(r)
	}
	for _, w := range b.localWork {
		b.local(w)
	}
	for _, r := range bySize(in.Reviews) {
		if !r.Has("team") && !b.mineKeys[prKey(r.Get("repo"), r.Get("number"))] {
			b.review(r)
		}
	}
	for _, r := range in.Reviews {
		if r.Has("team") && !b.mineKeys[prKey(r.Get("repo"), r.Get("number"))] {
			b.review(r)
		}
	}
	for _, r := range b.unlinked {
		b.issue(r, nil)
	}
	b.tickets()
	return b.order()
}

func (b *builder) findAgents() {
	b.states, b.agentPRs, b.best = map[string]string{}, map[string]string{}, map[string]string{}
	b.stuck, b.stuckPR = map[string]bool{}, map[string]bool{}
	for _, a := range b.in.Agents {
		s, state, pr := a.Get("session"), a.Get("state"), a.Get("pr")
		b.states[s] = state
		if state == "running" {
			since := epoch(a.Get("since"))
			b.stuck[s] = b.in.Failing[s] || !since.IsZero() && b.in.Now.Sub(since) >= StuckAfter
		}
		if pr == "-" {
			continue
		}
		b.agentPRs[s] = pr
		if b.stuck[s] {
			b.stuckPR[pr] = true
		}
		if wants[state] > wants[b.best[pr]] {
			b.best[pr] = state
		}
	}
}

func prKey(repo, number string) string { return repo + "#" + number }

func (b *builder) mainAgent() string {
	agent := ""
	for _, s := range sortedKeys(b.states) {
		if b.in.MainCheckout != "" && b.in.AgentFiles[s].Get("root") == b.in.MainCheckout {
			agent = s
		}
	}
	return agent
}

func (b *builder) findLocalWork() {
	in := b.in
	b.headsAt, b.places = map[string]work{}, map[string][]work{}
	headOf, branchOf, listed, placed := map[string]string{}, map[string]string{}, b.listed, map[string]bool{}
	mainAgent := b.mainAgent()
	for _, r := range in.Mine {
		pr := prKey(r.Get("repo"), r.Get("number"))
		if r.Has("branch") {
			headOf[r.Get("repo")+"#"+r.Get("branch")] = pr
			branchOf[pr] = r.Get("branch")
		}
	}
	for _, r := range in.Work {
		w := workOf(r)
		// Gone since local-work's cache was made
		if _, ok := b.states[w.agent]; !ok {
			w.agent = "-"
		}
		// My main checkout, as it is now (local-work's cache lags)
		switch {
		case in.MainBranch != "" && w.worktree == in.MainCheckout && w.branch != in.MainBranch:
			w.worktree, w.agent = "-", "-"
		case in.MainBranch != "" && strings.EqualFold(w.repo, in.MainRepo) && w.branch == in.MainBranch:
			w.worktree, w.agent = in.MainCheckout, cmp.Or(mainAgent, "-")
		}
		pr := ""
		if w.branch != "-" {
			pr = headOf[w.repo+"#"+w.branch]
		}
		_, held := b.headsAt[pr]
		switch {
		case pr != "" && !held:
			b.headsAt[pr] = w
		case pr != "": // its head branch in another clone too: a checkout of it, under it
			b.places[pr] = append(b.places[pr], w)
		case w.agent != "-" && b.agentPRs[w.agent] != "" && listed[b.agentPRs[w.agent]]:
			pr = b.agentPRs[w.agent]
			b.places[pr] = append(b.places[pr], w)
		default:
			b.localWork = append(b.localWork, w)
			continue
		}
		placed[w.agent] = w.agent != "-"
		placed[w.worktree] = w.worktree != "-"
	}
	// Not in local-work's cache (a branch just created): my main checkout
	// all the same, for the pull request it's the head branch of
	if pr := headOf[in.MainRepo+"#"+in.MainBranch]; in.MainBranch != "" && pr != "" && !placed[in.MainCheckout] {
		b.headsAt[pr] = work{in.MainRepo, in.MainCheckout, in.MainBranch, in.MainCheckout, "-", 0, 0, cmp.Or(mainAgent, "-"), "-", Lines{}}
		placed[in.MainCheckout] = true
		placed[mainAgent] = mainAgent != ""
	}
	// The agents on one, in a worktree none of local-work's records holds:
	// its head branch's, else one of its other checkouts
	for _, s := range sortedKeys(b.agentPRs) {
		pr := b.agentPRs[s]
		if !listed[pr] || placed[s] {
			continue
		}
		root := b.in.AgentFiles[s].Get("root")
		wt, ok := b.in.Worktrees[root]
		if root == "-" || !ok || placed[root] {
			continue
		}
		repo, _, _ := strings.Cut(pr, "#")
		w := work{repo, filepath.Dir(wt.Common), cmp.Or(wt.Branch, "-"), root, "-", 0, 0, s, "-", Lines{}}
		// (its head branch checked out nowhere, as local-work's cache
		// lagging tells it: the agent's worktree has it now)
		if h, held := b.headsAt[pr]; wt.Branch != "" && wt.Branch == branchOf[pr] && (!held || h.worktree == "-") {
			b.headsAt[pr] = w
		} else {
			b.places[pr] = append(b.places[pr], w)
		}
		placed[root], placed[s] = true, true
	}
}

var slot = regexp.MustCompile(`-[0-9]+$`)

// list: what has rows of its own (see builder.listed)
func (b *builder) list() map[string]bool {
	listed := map[string]bool{}
	for _, r := range append(append([]source.Record{}, b.in.Mine...), b.in.Reviews...) {
		listed[prKey(r.Get("repo"), r.Get("number"))] = true
	}
	for _, r := range b.in.Issues {
		listed[IssueKey(r.Get("id"))] = true
	}
	for _, r := range b.in.Tickets {
		listed[TicketKey(r.Get("id"))] = true
	}
	return listed
}

// findAsked: my pull requests, and those of them a review is asked of me
// on: an agent's, assigned to me (see merge-queue), its
// review requested of me or of a team of mine (see review-queue). Their row
// under Iterate alone (I pilot them), flagged until I approve
func (b *builder) findAsked() {
	b.mineKeys, b.asked = map[string]bool{}, map[string]bool{}
	for _, r := range b.in.Mine {
		b.mineKeys[prKey(r.Get("repo"), r.Get("number"))] = true
	}
	for _, r := range b.in.Reviews {
		if pr := prKey(r.Get("repo"), r.Get("number")); b.mineKeys[pr] && r.Get("approved") != "yes" {
			b.asked[pr] = true
		}
	}
}

func (b *builder) findLooseAgents() {
	listed, onWork := b.listed, map[string]bool{}
	for _, w := range b.localWork {
		onWork[w.agent] = w.agent != "-"
	}
	for _, w := range b.headsAt {
		onWork[w.agent] = onWork[w.agent] || w.agent != "-"
	}
	for _, ws := range b.places {
		for _, w := range ws {
			onWork[w.agent] = onWork[w.agent] || w.agent != "-"
		}
	}
	for _, a := range b.in.Agents {
		s, pr := a.Get("session"), a.Get("pr")
		if onWork[s] {
			continue
		}
		if pr != "-" {
			if listed[pr] {
				continue
			}
		}
		b.loose = append(b.loose, a)
	}
}

func (b *builder) onMain(dir string) bool {
	return b.in.MainCheckout != "" && dir == b.in.MainCheckout
}

func (b *builder) shortName(name string) string {
	if s := b.in.ShortNames[name]; s != "" {
		return s
	}
	if i := strings.LastIndex(name, "-"); i > 0 && slot.MatchString(name) {
		if s := b.in.ShortNames[name[:i]]; s != "" {
			return s + name[i:]
		}
	}
	return name
}

func (b *builder) localName(w work) string {
	if w.worktree != "-" {
		return b.shortName(filepath.Base(w.worktree))
	}
	return b.shortName(filepath.Base(w.clone))
}

// add: r, in the unit of the row under (after what it holds already, see
// order), else (nil) in a unit of its own
func (b *builder) add(r *Row, under *Row) {
	if !r.NeedsMe {
		r.Faded = true
	}
	unit := len(b.rows)
	if under != nil {
		unit = b.unit[under]
	}
	b.unit[r] = unit
	b.rows = append(b.rows, r)
	b.unitOf = append(b.unitOf, unit)
}

// Tag sets what the filter matches on r: its shown text, the tags given
// ("": none), and those its group and needing me make (:todo, :mine, …)
func Tag(r *Row, tags ...string) {
	var t []string
	for _, tag := range tags {
		if tag != "" {
			t = append(t, tag)
		}
	}
	if r.NeedsMe {
		t = append(t, ":todo")
	}
	switch r.Group {
	case Mine, Iterate:
		t = append(t, ":mine")
	case Shipping:
		t = append(t, ":mine", ":shipping")
	}
	text := strings.Join([]string{r.Label(), r.Repo, r.Title, r.Author, r.Project}, " ")
	r.Search = strings.ToLower(text + " " + strings.Join(t, " "))
}

func (b *builder) agent(a source.Record) {
	s, state, pr := a.Get("session"), a.Get("state"), a.Get("pr")
	file := b.in.AgentFiles[s]
	home := file.Get("root")
	if home == "-" {
		home = ""
	}
	title := b.in.Titles[s]
	main := b.onMain(home)
	// In my main checkout: the branch it's on first
	if main {
		branch := cmp.Or(b.in.Worktrees[home].Branch, "detached HEAD")
		if title != "" {
			title = branch + " · " + title
		} else {
			title = branch
		}
	}
	r := &Row{Key: "agent:" + s, Group: Mine, Stage: StAgent, Project: b.shortName(a.Get("project")),
		Title: cmp.Or(title, "new session"), Agent: state, Main: main, Pinned: main,
		Session: s, Dir: home, Home: home, Branch: b.in.Worktrees[home].Branch}
	if state == "running" || state == "monitoring" {
		r.Since, r.Seconds = epoch(a.Get("since")), true
	}
	if repo, n, ok := strings.Cut(pr, "#"); ok { // a pull request's (not an issue's, gone from the view)
		r.URL = "https://github.com/" + repo + "/pull/" + n
	}
	r.SetLevel(level(state, b.stuck[s]))
	Tag(r, ":agent")
	b.add(r, nil)
}

// ticket: a branch up to its ticket's segment (tl/api-529/map-… →
// tl/api-529), else as it is
var ticket = regexp.MustCompile(`^[A-Za-z]+-[0-9]+$`)

// BranchTicket: branch up to the ticket it's named for ("tl/taxco-576/
// sync-teledec" → "tl/taxco-576"; none: branch whole)
func BranchTicket(branch string) string {
	parts := strings.Split(branch, "/")
	for i, p := range parts {
		if ticket.MatchString(p) {
			return strings.Join(parts[:i+1], "/")
		}
	}
	return branch
}

func openReasons(r source.Record) []string {
	var out []string
	ci, state, review, kind := r.Get("ci"), r.Get("state"), r.Get("review"), r.Get("kind")
	if ci == "FAILURE" || state == "CHECKS_FAILING" || state == "BOT_REVIEW_FAILED" || review == "BOT_REVIEW_FAILED" {
		out = append(out, "ci")
	}
	for _, s := range []string{review, state} {
		switch s {
		case "CHANGES_REQUESTED":
			out = append(out, "feedback")
		case "CONFLICT":
			out = append(out, "conflict")
		case "DRAFT":
			out = append(out, "draft")
		case "NO_REVIEWER":
			out = append(out, "reviewer")
		}
	}
	if num(r.Get("threads")) > 0 {
		out = append(out, "threads")
	}
	if num(r.Get("comments")) > 0 {
		out = append(out, "comments")
	}
	if kind == "ready" && r.Get("auto") != "auto" && r.Get("team_approved") != "no" {
		out = append(out, "ready")
	}
	if r.Get("teams") == "no" {
		out = append(out, "team")
	}
	return out
}

func (b *builder) mine(rec source.Record) {
	kind, repo, number := rec.Get("kind"), rec.Get("repo"), rec.Get("number")
	pr := prKey(repo, number)
	stage := StOpen
	switch kind {
	case "queued":
		stage = StQueued
	case "deploying":
		stage = StDeploying
	case "deployed":
		stage = StDeployed
	default:
		if rec.Get("auto") == "auto" {
			stage = StAuto
		}
	}
	ci, review, state := rec.Get("ci"), rec.Get("review"), rec.Get("state")
	threads, comments, queueURL := num(rec.Get("threads")), num(rec.Get("comments")), rec.Get("queue_url")
	group := Iterate
	if stage.Shipping() {
		group = Shipping
	}
	r := &Row{Key: "pr:" + pr, Group: group, Stage: stage, Repo: repo, Number: num(number), Title: rec.Get("title"),
		Add: num(rec.Get("additions")), Del: num(rec.Get("deletions")), Sized: true, PlainSize: stage != StOpen,
		Auto: rec.Get("auto") == "auto", URL: rec.Get("url"), Task: "fix", Branch: dash(rec.Get("branch")),
		Author: dash(rec.Get("author")), // (an agent's, one of my tickets delegated to it: see merge-queue)
		Bot:    b.isBot(dash(rec.Get("author"))), Creator: dash(rec.Get("creator")),
		Draft: (stage == StOpen || stage == StAuto) && state == "DRAFT"} // (its first blocker, see merge-queue)
	switch kind {
	case "queued":
		if s := rec.Get("time"); s != "-" {
			r.ETA = time.Duration(num(s)) * time.Second
		}
	case "ready":
	default:
		r.Since = epoch(rec.Get("time"))
	}
	// In the queue: its merge group's checks are the run that matters now
	if stage == StQueued {
		review, ci = "QUEUED", "SUCCESS"
		if q := rec.Get("queue_ci"); q == "FAILURE" || q == "PENDING" {
			ci = q
		}
		r.QueuePos = num(rec.Get("position"))
		r.QueueCommit = dash(rec.Get("queue_commit"))
	}
	if stage == StDeploying || stage == StDeployed {
		review, ci, queueURL, threads, comments = state, "", "-", 0, 0
	}
	face := review
	if rec.Get("teams") == "no" && review == "REVIEW_REQUIRED" {
		face = "NO_TEAM"
	}
	if rec.Get("team_approved") == "no" && review == "APPROVED" {
		face = "APPROVED_ELSEWHERE"
	}
	if state == "UNKNOWN" {
		face, r.Italic = "UNKNOWN", true
	}
	r.CI, r.Review, r.Threads, r.Comments = dash(ci), dash(face), threads, comments
	if stage != StDeploying && stage != StDeployed {
		r.Drafts = num(rec.Get("drafts"))
	}
	r.CIRunning, r.Stack = rec.Get("ci_running") == "yes", dash(rec.Get("stack"))
	if queueURL != "-" {
		r.QueueURL = queueURL
	}
	// Its head branch, as local work: where it's checked out, its agent,
	// what's to push
	h, held := b.headsAt[pr]
	if held {
		hState := ""
		if h.agent != "-" {
			hState = b.states[h.agent]
		}
		r.Ahead, r.Changed, r.Lines, r.Tended, r.Agent = h.ahead, h.changes, h.lines, hState != "", hState
		if hState != "" {
			r.Session = h.agent
		}
		if h.worktree != "-" {
			r.Dir, r.At = h.worktree, h.worktree
		}
		r.Home = h.clone
		r.Unpushed = h.ahead > 0 && stage != StDeploying && stage != StDeployed
		r.Author = BranchTicket(h.branch) // where a review's author shows
		r.Main = b.onMain(r.Dir)
		r.Pinned = r.Main
	}
	var reasons []string
	switch stage {
	case StOpen, StAuto:
		reasons = openReasons(rec)
		if r.CIRunning { // (a draft's, a reviewer's: once its checks are done)
			reasons = slices.DeleteFunc(reasons, func(s string) bool { return s == "draft" || s == "reviewer" || s == "team" })
		}
		if b.asked[pr] { // (my review asked: in Iterate still, see findAsked)
			reasons = append(reasons, "asked")
		}
		if kind == "ready" {
			r.Merge = &Merge{Queue: "out", CI: ci, Review: rec.Get("review"), State: state, Teams: rec.Get("teams"),
				Threads: threads, Comments: comments}
		} else {
			r.Merge = &Merge{Queue: "page"}
		}
	case StQueued:
		if rec.Get("queue_ci") == "FAILURE" {
			reasons = []string{"queue"}
		}
		r.Merge = &Merge{Queue: "in"}
	}
	agent := b.agentOn(pr, r)
	r.Reasons = reasons
	r.SetLevel(level(agent, b.stuckOn(pr, r), reasons...))
	// Auto-merging, approved, nothing in its way nor to push: it'll join the
	// queue on its own, its checks done
	if stage == StAuto && rec.Get("review") == "APPROVED" && rec.Get("team_approved") != "no" &&
		rec.Get("teams") != "no" && len(reasons) == 0 && !r.Unpushed {
		r.Group = Shipping
	}
	tag := ":open"
	if stage == StQueued || stage == StDeploying || stage == StDeployed {
		tag = ":" + kind
	}
	Tag(r, tag, ifs(agent != "", ":agent"), ifs(r.Stack != "", ":stacked"), ifs(held || len(b.places[pr]) > 0, ":local"),
		ifs(r.Unpushed, ":unpushed"), "#"+number, h.branch)
	b.add(r, nil)
	b.addPlaces(r, pr)
	b.addIssues(r, pr)
}

func dash(s string) string {
	if s == "-" {
		return ""
	}
	return s
}

func ifs(ok bool, s string) string {
	if ok {
		return s
	}
	return ""
}

func workTitle(w work, child bool) string {
	title := w.branch
	if w.branch == "-" {
		title = "detached HEAD"
	}
	if child && w.worktree == "-" {
		title += " (checked out nowhere)"
	}
	return title
}

// A local work row, or a pull request's checkout (child)
func (b *builder) workRow(w work, parent *Row) *Row {
	state := ""
	if w.agent != "-" {
		state = b.states[w.agent]
	}
	r := &Row{Group: Mine, Stage: StLocal, Repo: w.repo, Title: workTitle(w, parent != nil), Project: b.localName(w), Branch: dash(w.branch),
		Since: epoch(w.time), Ahead: w.ahead, Changed: w.changes, Lines: w.lines, Tended: w.agent != "-", Agent: state, Home: w.clone}
	if w.agent != "-" {
		r.Session = w.agent
	}
	if w.worktree != "-" {
		r.Dir = w.worktree
		r.Main = b.onMain(w.worktree)
		r.Pinned = r.Main
	}
	r.Unpushed = w.branch != "-" && w.ahead > 0
	// Changes: left behind (no agent, or an idle one), not under way
	left := w.agent == "-" || state == "idle"
	r.SetLevel(level(state, w.agent != "-" && b.stuck[w.agent], ifs(w.ahead > 0, "unpushed"), ifs(w.changes > 0 && left, "changes")))
	return r
}

// fold: the first of places, when an agent's, on r (its agent, its
// worktree: no line of its own); the others returned, and the one folded
// (nil: none)
func (b *builder) fold(r *Row, places []work) ([]work, *work) {
	if len(places) == 0 || places[0].agent == "-" {
		return places, nil
	}
	w := places[0]
	r.Agent, r.Tended, r.Session, r.Changed, r.Lines = b.states[w.agent], true, w.agent, w.changes, w.lines
	if w.worktree != "-" {
		r.Dir = w.worktree
	}
	return places[1:], &w
}

func (b *builder) addPlaces(parent *Row, pr string) {
	for _, w := range b.places[pr] {
		r := b.workRow(w, parent)
		r.Key = parent.Key + ":" + w.worktree + ":" + w.branch
		r.Child, r.Parent, r.Group, r.Stage = true, parent, parent.Group, parent.Stage
		r.URL, r.QueueURL, r.Task, r.Merge, r.Number = parent.URL, parent.QueueURL, parent.Task, parent.Merge, 0
		r.At = r.Dir
		Tag(r, ":local", ifs(r.Unpushed, ":unpushed"), ifs(r.Agent != "", ":agent"), parent.Search)
		r.Search = strings.ReplaceAll(r.Search, ":todo", "")
		if r.NeedsMe {
			r.Search += " :todo"
		}
		b.add(r, parent)
	}
}

func urlPath(p string) string {
	return strings.NewReplacer("%", "%25", "#", "%23", "?", "%3F", "&", "%26", "+", "%2B").Replace(p)
}

func (b *builder) local(w work) {
	r := b.workRow(w, nil)
	r.Key = "local:" + w.clone + ":" + w.branch + ":" + w.worktree
	if w.branch != "-" && w.upstream == "yes" {
		r.URL = "https://github.com/" + w.repo + "/compare/" + urlPath(w.branch) + "?expand=1"
		r.Review = "NO_PR"
	}
	Tag(r, ":local", ifs(r.Unpushed, ":unpushed"), ifs(r.Agent != "", ":agent"), w.branch)
	b.add(r, nil)
}

// PrSize: XS under 20 lines, S under 100, M under 250, L under 1000, else
// XL (deletions count for half: quicker to review)
func PrSize(add, del int) string {
	switch n := add + del/2; {
	case n < 20:
		return "XS"
	case n < 100:
		return "S"
	case n < 250:
		return "M"
	case n < 1000:
		return "L"
	}
	return "XL"
}

var sizeRank = map[string]int{"XS": 1, "S": 2, "M": 3, "L": 4, "XL": 5}

func bySize(records []source.Record) []source.Record {
	out := append([]source.Record{}, records...)
	sort.SliceStable(out, func(i, j int) bool {
		return sizeRank[PrSize(num(out[i].Get("additions")), num(out[i].Get("deletions")))] <
			sizeRank[PrSize(num(out[j].Get("additions")), num(out[j].Get("deletions")))]
	})
	return out
}

// isBot: whether login is a bot's: one GitHub sees as a user (deck's
// github.bots), or an app's (<name>[bot])
func (b *builder) isBot(login string) bool {
	return login != "" && (b.in.Bots[strings.ToLower(login)] || strings.HasSuffix(login, "[bot]"))
}

func (b *builder) review(rec source.Record) {
	repo, number, ci := rec.Get("repo"), rec.Get("number"), rec.Get("ci")
	pr := prKey(repo, number)
	team := rec.Has("team")
	at := epoch(rec.Get("at"))
	waited := b.in.Now.Sub(at)
	r := &Row{Key: "pr:" + pr, Group: Review, Stage: StReview, Repo: repo, Number: num(number), Title: rec.Get("title"),
		Author: rec.Get("author"), Creator: rec.Get("author"), Bot: b.isBot(rec.Get("author")), CI: dash(ci), CIRunning: rec.Get("ci_running") == "yes", Stack: dash(rec.Get("stack")), Review: "REVIEW_REQUIRED", Since: at, Sized: true,
		Add: num(rec.Get("additions")), Del: num(rec.Get("deletions")),
		Threads: num(rec.Get("threads")), Comments: num(rec.Get("comments")), Drafts: num(rec.Get("drafts")), URL: rec.Get("url"), Task: "review",
		QueuePos: num(rec.Get("position"))} // in the merge queue already: its position, as mine show
	green := ci != "FAILURE" && ci != "PENDING"
	changed := !team && rec.Get("changed") == "yes" // reviewed by me, not approved, changed since (see review-queue)
	if changed {
		r.Review = "REVIEW_CHANGED"
	}
	if team {
		r.Stage, r.Review = StTeam, "REVIEW_TEAM"
	} else if waited >= 24*time.Hour {
		r.Tint = "red"
	} else if waited >= 4*time.Hour {
		r.Tint = "yellow"
	}
	// Its first checkout, an agent's: the agent on the row (as an issue's,
	// a ticket's), its other checkouts under it
	places, w := b.fold(r, b.places[pr])
	if w != nil {
		r.At, r.Home = r.Dir, w.clone
	}
	b.places[pr] = places
	agent := b.agentOn(pr, r)
	r.SetLevel(level(agent, b.stuckOn(pr, r), ifs(!team && green, "requested")))
	Tag(r, ifs(team, ":team"), ifs(!team, ":review"), ifs(changed, ":changed"), ifs(agent != "", ":agent"), ifs(r.Stack != "", ":stacked"),
		ifs(len(places) > 0, ":local"), "#"+number)
	b.add(r, nil)
	b.addPlaces(r, pr)
	b.addIssues(r, pr)
}

// order: by section (Plan, Errors, Mine, Iterate, Review, Shipping). Within a
// section, by unit (a row and its children): not shipping before shipping
// (by stage), Plan's by project (see PlanProject), my main checkout's
// first, then those needing me, then the rest, each by stage
func (b *builder) order() []*Row {
	type unit struct {
		rows []*Row
		pos  int
	}
	var units []*unit
	byStart := map[int]*unit{}
	for i, r := range b.rows {
		u := byStart[b.unitOf[i]]
		if u == nil {
			u = &unit{pos: len(units)}
			byStart[b.unitOf[i]] = u
			units = append(units, u)
		}
		u.rows = append(u.rows, r)
	}
	// Plan's: by project (see PlanProject), those with a ticket needing me
	// first, then the latest updated; those of none last
	projects := map[string]int{}
	{
		type project struct {
			name       string
			needs, pos int
		}
		var list []*project
		seen := map[string]*project{}
		for _, u := range units {
			if u.rows[0].Group != Plan {
				continue
			}
			name := PlanProject(u.rows[0])
			p := seen[name]
			if p == nil {
				p = &project{name: name, needs: 1, pos: u.pos}
				seen[name] = p
				list = append(list, p)
			}
			for _, r := range u.rows {
				if r.NeedsMe {
					p.needs = 0
				}
			}
		}
		sort.SliceStable(list, func(i, j int) bool {
			a, b := list[i], list[j]
			if (a.name == "") != (b.name == "") {
				return b.name == ""
			}
			if a.needs != b.needs {
				return a.needs < b.needs
			}
			return a.pos < b.pos
		})
		for i, p := range list {
			projects[p.name] = i
		}
	}
	rank := func(u *unit) [5]int {
		head := u.rows[0]
		shipping, pinned, needs := 0, 1, 1
		if head.Stage.Shipping() {
			shipping = int(head.Stage)
		}
		for _, r := range u.rows {
			if r.Pinned {
				pinned = 0
			}
			if r.NeedsMe {
				needs = 0
			}
		}
		project := 0
		if head.Group == Plan {
			project = projects[PlanProject(head)]
		}
		return [5]int{int(head.Group), shipping, project, pinned, needs}
	}
	sort.SliceStable(units, func(i, j int) bool {
		a, b := rank(units[i]), rank(units[j])
		for k := range a {
			if a[k] != b[k] {
				return a[k] < b[k]
			}
		}
		return false
	})
	var out []*Row
	for _, u := range units {
		out = append(out, u.rows...)
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Span: a duration on a single unit, to keep the time column narrow: 42s
// (with seconds), 42m, 5h, 12d. Rounded down, or up (time left: never 60m)
func Span(d time.Duration, seconds, up bool) string {
	n := int64(d / time.Second)
	if n < 0 {
		n = 0
	}
	if seconds && n < 60 {
		return fmt.Sprintf("%ds", n)
	}
	div := func(by int64) int64 {
		if up {
			return (n + by - 1) / by
		}
		return n / by
	}
	if n = div(60); n < 60 {
		return fmt.Sprintf("%dm", n)
	}
	if n = div(60); n < 24 {
		return fmt.Sprintf("%dh", n)
	}
	return fmt.Sprintf("%dd", div(24))
}
