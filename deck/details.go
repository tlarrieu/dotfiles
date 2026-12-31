package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/clean"
)

type detail struct {
	Checks    []check
	Reviewers []reviewer
	// Approvals its base branch requires (0: none), and given.
	// OwnersMissing: code owners still asked.
	ApprovalsRequired, Approvals, OwnersMissing int
	Threads                                     []thread
	Reviews                                     []review
	Comments                                    []comment
	// Reviews and comments hidden on GitHub (comments: State ""). Folded in
	// the Activity tab alone, not counted as waiting or answered.
	Hidden      []review
	Description string   // its body, markdown
	History     []pushed // commits and force-pushes, oldest first

	fetched
}

// fetched: when the details came (zero: not yet, or failed only), the last
// failure since, when. old: to fetch again, whatever its age. static: the
// demo's, never stale.
type fetched struct {
	at     time.Time
	err    string
	tried  time.Time
	old    bool
	static bool
	kept   bool // from another run: its row knows better
	edits  int  // shown before they're saved, one over another
}

// undoing: restore, for a change just shown, unless another was made since,
// that it would take back: asked for again instead
func (f *fetched) undoing(restore func()) (undo func()) {
	f.edits++
	at := f.edits
	return func() {
		if f.edits != at {
			f.stale()
			return
		}
		f.edits--
		restore()
	}
}

// has: there's something to show, a later fetch failed or not
func (f *fetched) has() bool { return !f.at.IsZero() || f.static && f.err == "" }

const errRetry = 15 * time.Second

func (m *model) toFetch(key string, f *fetched, fresh time.Duration) bool {
	if !m.detailShown() || m.shownTab() == tabAgent || m.fetching[key] {
		return false
	}
	return m.stale(f, fresh)
}

func (m *model) stale(f *fetched, fresh time.Duration) bool {
	switch {
	case f == nil:
		return true
	case f.static:
		return false
	case f.old:
		return true
	case f.err != "":
		return m.now.Sub(f.tried) >= errRetry
	}
	return m.now.Sub(f.at) >= fresh
}

func (f *fetched) failed(why string, now time.Time) { f.err, f.tried, f.old = why, now, false }

func (f *fetched) came(now time.Time) { f.at = now }

// landed: got kept under key; failed: why, on what was there
func landed[T any, P interface {
	*T
	failed(string, time.Time)
	came(time.Time)
}](kept map[string]P, key string, got P, why string, now time.Time) {
	if why == "" {
		got.came(now)
		kept[key] = got
		return
	}
	if kept[key] == nil {
		kept[key] = new(T)
	}
	kept[key].failed(why, now)
}

func (f *fetched) stale() {
	f.old = !f.static
}

type check struct {
	Name, State  string // State: SUCCESS, FAILURE, CANCELLED, PENDING, SKIPPED
	Took         time.Duration
	Running      bool // Took: so far
	Ignored      bool // left out of the CI's state
	Queue        bool // its merge group's checks, not the pull request's
	URL          string
	Workflow     string // empty: another app's check
	Log          []logLine
	Done, Shards int // several on one line, see foldShards: how many finished (passed, once all did), of how many
}

// State: REQUESTED, APPROVED, CHANGES_REQUESTED, COMMENTED, DISMISSED.
type reviewer struct {
	Name      string
	Team, Bot bool
	CodeOwner bool   // a team still asked: GitHub tells no more
	State     string // a team's review state; REQUESTED while asked
	Stale     bool
	Again     bool
	Members   []reviewer // a team's: those auto-assigned, those who reviewed for it
}

// rawRequest, rawReview: the reviewers as github_pr_details gives them.
type rawRequest struct {
	Team, Name, Login string
	Bot               bool
	CodeOwner         bool `json:"code_owner"`
	At                string
}

// teamAsk: a team asked for a review, and when; those no more asked too.
type teamAsk struct{ Slug, At string }

// assignedBy: the team that auto-assigned q, as GitHub tells it, which isn't
// quite: a team asked up to 15s before q, with q as member. "": none.
func assignedBy(q rawRequest, asks []teamAsk, members map[string][]string, assigned map[string]bool) string {
	at, err := time.Parse(time.RFC3339, q.At)
	if err != nil {
		return ""
	}
	var first string
	for _, a := range asks {
		t, err := time.Parse(time.RFC3339, a.At)
		if d := at.Sub(t); err != nil || d < 0 || d > 15*time.Second || !slices.Contains(members[q.Login], a.Slug) {
			continue
		}
		if !assigned[a.Slug] {
			assigned[a.Slug] = true
			return a.Slug
		}
		first = cmp.Or(first, a.Slug)
	}
	return first
}

type rawReview struct {
	Login, State string
	Bot, Stale   bool
	Teams        []struct{ Slug, Name string }
}

// reviewers: in the order of GitHub's sidebar.
func reviewers(requests []rawRequest, reviews []rawReview, asks []teamAsk, members map[string][]string) []reviewer {
	var teams []*reviewer
	bySlug := map[string]*reviewer{}
	team := func(slug, name string) *reviewer {
		if t := bySlug[slug]; t != nil {
			return t
		}
		t := &reviewer{Name: cmp.Or(name, slug), Team: true}
		bySlug[slug] = t
		teams = append(teams, t)
		return t
	}
	for _, q := range requests {
		if q.Team != "" {
			t := team(q.Team, q.Name)
			t.State, t.CodeOwner = "REQUESTED", q.CodeOwner
		}
	}
	asked, reviewed := map[string]bool{}, map[string]bool{}
	for _, q := range requests {
		if q.Team == "" {
			asked[q.Login] = true
		}
	}
	var people []reviewer
	for _, v := range reviews {
		if v.State == "PENDING" {
			continue
		}
		reviewed[v.Login] = true
		p := reviewer{Name: v.Login, Bot: v.Bot, State: v.State, Stale: v.Stale, Again: asked[v.Login]}
		if len(v.Teams) == 0 {
			people = append(people, p)
		}
		for _, on := range v.Teams {
			t := team(on.Slug, on.Name)
			if t.State == "" {
				t.State = v.State
			}
			t.Members = append(t.Members, p)
		}
	}
	assigned := map[string]bool{}
	slices.SortStableFunc(requests, func(a, b rawRequest) int { return strings.Compare(a.At, b.At) }) // RFC 3339, so strings compare in time order
	for _, q := range requests {
		if q.Team != "" || reviewed[q.Login] {
			continue
		}
		p := reviewer{Name: q.Name, Bot: q.Bot, State: "REQUESTED", CodeOwner: q.CodeOwner}
		if t := bySlug[assignedBy(q, asks, members, assigned)]; t != nil {
			t.Members = append(t.Members, p)
			continue
		}
		people = append(people, p)
	}
	for _, t := range teams {
		slices.SortStableFunc(t.Members, func(a, b reviewer) int {
			return cmp.Compare(b2i(a.State != "REQUESTED"), b2i(b.State != "REQUESTED"))
		})
	}
	var out []reviewer
	for _, owner := range []bool{true, false} {
		for _, t := range teams {
			if t.CodeOwner == owner {
				out = append(out, *t)
			}
		}
	}
	for _, bot := range []bool{false, true} {
		for _, p := range people {
			if p.Bot == bot {
				out = append(out, p)
			}
		}
	}
	return out
}

// thread: a review thread. Side: LEFT, on the old file. Hunk: the diff's
// last lines, first line numbers old and new (0: not known). Comments: those
// told.
type thread struct {
	MarkOnly  bool   // its lines' bar alone, no card: a box open, a draft left
	ID        string // GitHub's. A reply's comes from github_draft_reply.
	Path      string
	Line      int
	Start     int
	Side      string
	Author    string
	Body      string
	At        time.Time
	Replies   int
	Resolved  bool
	Outdated  bool
	Hunk      []string
	HunkOld   int
	HunkNew   int
	Comments  []comment
	Review    string
	Draft     bool // in my pending review: only I see it until I submit
	Mine      bool
	Comment   string
	Acked     bool // open, latest comment acknowledged: not counted till a reply
	URL       string
	Unfolded  bool // resolved, shown in full all the same
	Reactions []reaction
	Sending   bool // edited here, not yet taken by GitHub
	Note      int  // a note of mine on an agent's work, its id; deck's alone, not GitHub's
	NoteSent  bool // that note sent, dimmed
	ToAgent   bool // MarkOnly: a note's lines
}

// reaction: one of GitHub's on a comment. Content: THUMBS_UP, HEART…
// (reactionFaces).
type reaction struct {
	Content string
	Count   int
	Mine    bool
}

type comment struct {
	ID        string
	Author    string
	Bot       bool
	Body      string
	At        time.Time
	Acked     bool // shown, not counted
	Draft     bool
	Mine      bool
	Hidden    string // why, as GitHub's minimizedReason: outdated, resolved, off-topic…
	Quiet     bool   // by one muted, or a bot with nothing to say: folded, as a hidden one
	URL       string
	Reactions []reaction
	Sending   bool
}

// pushed: a commit ("commit", Oid), or a force-push ("force": Oid after it,
// Before the one before). GitHub tells only the commits' times.
type pushed struct {
	Kind, Oid, Before, Headline, Author string
	At                                  time.Time
}

// review: a submitted review. Body: its summary, "": none.
type review struct {
	ID, Author, State, Body string
	Bot                     bool
	At                      time.Time
	Acked                   bool
	Mine                    bool
	Hidden                  string
	Quiet                   bool
	URL                     string
	Reactions               []reaction
}

const detailsFresh = time.Minute

type detailMsg struct {
	key string
	d   *detail
	err string
}

func detailRow(r *board.Row) *board.Row {
	if r != nil && r.Child && r.Parent != nil && !r.Backup && !prRow(r) { // (a ticket's pull request: its own)
		return r.Parent
	}
	return r
}

// detailKey: "": none.
func detailKey(r *board.Row) string {
	r = detailRow(r)
	if r == nil || r.Number == 0 || r.Repo == "" {
		return ""
	}
	return fmt.Sprintf("pr:%s#%d", r.Repo, r.Number)
}

func (m *model) fetchDetails() tea.Cmd {
	return tea.Batch(m.seeFirst(), m.fetchDiff(), m.fetchWork(), m.fetchNew(), m.fetchRowDetails())
}

// fetchRowDetails: the shown row's details, but not its diff.
func (m *model) fetchRowDetails() tea.Cmd {
	r := m.selected()
	if r != nil && r.Issue != nil {
		return m.fetchIssue(r)
	}
	if r != nil && r.Ticket != nil {
		return m.fetchTicket(r)
	}
	if r != nil && r.Head != nil {
		return m.fetchProject(r)
	}
	key := detailKey(r)
	var f *fetched
	if d := m.details[key]; d != nil {
		f = &d.fetched
	}
	if key == "" || !m.toFetch(key, f, detailsFresh) {
		return nil
	}
	return m.fetchPR(r)
}

func (m *model) fetchPR(r *board.Row) tea.Cmd {
	key := detailKey(r)
	m.fetching[key] = true
	pr := detailRow(r)
	sh, now, kept := m.sh, m.now, m.keptDir
	args := []string{pr.Repo, strconv.Itoa(pr.Number)}
	if pr.QueueCommit != "" { // its merge group's checks too
		args = append(args, pr.QueueCommit)
	}
	return func() tea.Msg {
		out, err := sh("github_pr_details", args...)
		if err != nil {
			return detailMsg{key: key, err: "Could not fetch it from GitHub: " + whyOf(out, err)}
		}
		d, err := parseDetails([]byte(out), now)
		if err != nil {
			return detailMsg{key: key, err: "GitHub's answer made no sense: " + err.Error()}
		}
		keep(kept, key, out)
		return detailMsg{key: key, d: d}
	}
}

func (m *model) gotDetails(msg detailMsg) {
	delete(m.fetching, msg.key)
	m.prefetched(msg.key)
	was := m.details[msg.key]
	if was != nil && m.outrun(msg.key, &was.fetched) {
		return
	}
	if msg.err == "" && (was == nil || !was.has() || was.told() != msg.d.told()) {
		m.markBehind(msg.key)
	}
	landed(m.details, msg.key, msg.d, msg.err, m.now)
}

// told: what its row tells too (icons, counts, whether it needs me), but the
// CI, compared as is: the rest is worked out by the trackers alone.
func (d *detail) told() string {
	var b strings.Builder
	add := func(v ...any) { fmt.Fprintf(&b, "%q\n", fmt.Sprint(v...)) }
	comments := func(l []comment) {
		for _, c := range l {
			add("comment ", c.ID, " ", c.Acked, c.Draft, c.Hidden, c.Quiet)
		}
	}
	reviews := func(l []review) {
		for _, r := range l {
			add("review ", r.ID, " ", r.State, r.Acked, r.Hidden, r.Quiet)
		}
	}
	for _, r := range d.Reviewers {
		add("reviewer ", r)
	}
	add("approvals ", d.ApprovalsRequired, " ", d.Approvals, " ", d.OwnersMissing)
	for _, t := range d.Threads {
		add("thread ", t.ID, " ", t.Replies, " ", t.Resolved, t.Outdated, t.Draft, t.Acked)
		comments(t.Comments)
	}
	comments(d.Comments)
	reviews(d.Reviews)
	reviews(d.Hidden)
	for _, p := range d.History {
		add("pushed ", p.Oid)
	}
	return b.String()
}

func (m *model) markBehind(key string) {
	if m.behind == nil {
		m.behind = map[string]time.Time{}
	}
	m.behind[key] = m.now
}

// rowsBehind: those whose tracker couldn't be rerun yet, or failed
func (m *model) rowsBehind() tea.Cmd {
	var cmds []tea.Cmd
	for key := range m.behind {
		cmds = append(cmds, m.rowBehind(key))
	}
	return tea.Batch(cmds...)
}

// rowBehind: a row's pull request behind its just-fetched details reruns its
// tracker, at most once a minute, lest the two never agree. Its CI: open ones
// only, a queued one's is its merge group's.
func (m *model) rowBehind(key string) tea.Cmd {
	d := m.details[key]
	if d == nil || d.err != "" || d.static {
		return nil
	}
	for _, r := range m.rows {
		if detailKey(r) != key || r.Group != board.Review && r.Stage != board.StOpen && r.Stage != board.StAuto && r.Stage != board.StQueued {
			continue
		}
		tracker := fmt.Sprintf("merge-queue --pr %s#%d", r.Repo, r.Number)
		if r.Group == board.Review {
			tracker = "review-queue"
		}
		at, ran := m.caughtUp[tracker]
		since, behind := m.behind[key]
		if behind && ran && at.After(since) { // rerun for another row, this one with it
			delete(m.behind, key)
			behind = false
		}
		if !behind && (r.Stage == board.StQueued || !ciBehind(r, d)) || ran && m.now.Sub(at) < time.Minute {
			return nil
		}
		delete(m.behind, key)
		if m.caughtUp == nil {
			m.caughtUp = map[string]time.Time{}
		}
		m.caughtUp[tracker] = m.now
		rerun := m.refresh(tracker)
		return func() tea.Msg {
			msg, _ := rerun().(refreshedMsg)
			return caughtUpMsg{key: key, failed: len(msg.failed) > 0}
		}
	}
	delete(m.behind, key)
	return nil
}

func ciBehind(r *board.Row, d *detail) bool {
	ci, running := checksCI(d.Checks)
	return (r.CI == "FAILURE" || r.CI == "PENDING" || r.CI == "SUCCESS") && (r.CI != ci || r.CIRunning != running)
}

// caughtUpMsg: key's row, its tracker rerun: the cache is written. failed:
// it isn't, the row still behind.
type caughtUpMsg struct {
	key    string
	failed bool
}

// checksCI: the CI as its tracker tells it.
func checksCI(checks []check) (string, bool) {
	failed, pending := 0, 0
	for _, c := range checks {
		if c.Queue || c.Ignored {
			continue
		}
		switch c.State {
		case "FAILURE", "CANCELLED":
			failed++
		case "PENDING":
			pending++
		}
	}
	switch {
	case failed > 0:
		return "FAILURE", pending > 0
	case pending > 0:
		return "PENDING", true
	}
	return "SUCCESS", false
}

func (m *model) staleDetails() {
	for _, d := range m.details {
		d.stale()
	}
	for _, ev := range m.issues {
		ev.stale()
	}
	for _, d := range m.tickets {
		d.stale()
	}
	for _, d := range m.projects {
		d.stale()
	}
}

func (m *model) staleWork(r *board.Row) {
	if d := m.details[detailKey(r)]; d != nil {
		d.stale()
	}
	if d := m.linearTalk(r); d != nil {
		d.stale()
	}
}

func (m *model) staleRow(key string) tea.Cmd {
	for _, r := range m.everyRow() {
		if syncKey(r) != key {
			continue
		}
		m.staleWork(r)
		if r.Issue != nil && m.issues[r.Issue.ID] != nil {
			m.issues[r.Issue.ID].stale()
		}
	}
	return tea.Batch(m.fetchDetails(), m.peekFetch())
}

func (m *model) labelOf(key string) string {
	for _, r := range m.everyRow() {
		if syncKey(r) == key {
			return r.Label()
		}
	}
	return key
}

// whyOf: why a helper failed: what it printed, else its error
func whyOf(out string, err error) string {
	return firstLine(cmp.Or(strings.TrimSpace(out), err.Error()))
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return l
}

func parseDetails(data []byte, now time.Time) (*detail, error) {
	type rawCheck struct {
		Name, URL, State, Workflow string
		Started                    *time.Time
		Completed                  *time.Time
		Ignored                    bool
	}
	var raw struct {
		Checks      []rawCheck
		QueueChecks []rawCheck `json:"queue_checks"`
		Threads     []struct {
			ID, Path, Author, Body string
			Line, Start            int
			Side                   string
			HunkOld                int `json:"hunk_old"`
			HunkNew                int `json:"hunk_new"`
			Resolved, Outdated     bool
			Replies                int
			At                     time.Time
			Review                 string
			CommentID              string `json:"comment_id"`
			Draft, Mine, Acked     bool
			Hunk                   []string
			Comments               []comment
			URL                    string
			Reactions              []reaction
		}
		Description       string
		DiscussionReviews []review `json:"discussion_reviews"`
		Conversation      []comment
		History           []pushed
		Requests          []rawRequest
		Reviews           []rawReview
		TeamRequests      []teamAsk           `json:"team_requests"`
		Memberships       map[string][]string // people asked, with the teams asked just before

		ApprovalsRequired int `json:"approvals_required"`
		Approvals         int
		OwnersMissing     int `json:"owners_missing"`
	}
	if err := clean.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	d := &detail{Description: raw.Description, Reviewers: reviewers(raw.Requests, raw.Reviews, raw.TeamRequests, raw.Memberships),
		ApprovalsRequired: raw.ApprovalsRequired, Approvals: raw.Approvals, OwnersMissing: raw.OwnersMissing}
	for _, r := range raw.DiscussionReviews {
		if r.Hidden != "" || r.Quiet {
			d.Hidden = append(d.Hidden, r)
		} else {
			d.Reviews = append(d.Reviews, r)
		}
	}
	for _, c := range raw.Conversation {
		if c.Hidden != "" || c.Quiet {
			d.Hidden = append(d.Hidden, review{ID: c.ID, Author: c.Author, Bot: c.Bot, Body: c.Body, At: c.At, Mine: c.Mine, Hidden: c.Hidden, Quiet: c.Quiet, URL: c.URL,
				Reactions: c.Reactions})
		} else {
			d.Comments = append(d.Comments, c)
		}
	}
	d.History = raw.History
	queue := len(raw.QueueChecks)
	for i, c := range append(raw.QueueChecks, raw.Checks...) {
		ch := check{Name: c.Name, State: c.State, Ignored: c.Ignored, URL: c.URL, Queue: i < queue, Workflow: c.Workflow}
		switch {
		case c.Started != nil && c.Completed != nil:
			ch.Took = max(c.Completed.Sub(*c.Started), 0)
		case c.Started != nil && c.State == "PENDING":
			ch.Took, ch.Running = max(now.Sub(*c.Started), 0), true
		}
		d.Checks = append(d.Checks, ch)
	}
	for _, t := range raw.Threads {
		d.Threads = append(d.Threads, thread{ID: t.ID, Path: t.Path, Line: t.Line, Start: t.Start, Side: t.Side, Author: t.Author, Body: t.Body, At: t.At,
			Replies: max(t.Replies, 0), Resolved: t.Resolved, Outdated: t.Outdated, Hunk: t.Hunk, HunkOld: t.HunkOld, HunkNew: t.HunkNew, Comments: t.Comments,
			Review: t.Review, Draft: t.Draft, Mine: t.Mine, Comment: t.CommentID, Acked: t.Acked, URL: t.URL, Reactions: t.Reactions})
	}
	return d, nil
}
