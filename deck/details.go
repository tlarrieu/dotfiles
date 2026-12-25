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

// The Checks and Discussion tabs: a pull request's details, fetched
// from GitHub as the pane opens on it (github_pr_details),
// again once they're detailsFresh old, or on r

// What the detail tabs show beyond the row
type detail struct {
	Checks    []check
	Reviewers []reviewer // atop the Checks tab
	// The approvals its base branch requires (0: none), those given; the
	// code owners still asked, their approval required (see github_pr_details)
	ApprovalsRequired, Approvals, OwnersMissing int
	Threads                                     []thread
	Reviews                                     []review  // those submitted, for the Discussion tab
	Comments                                    []comment // those on the pull request
	// The reviews and comments hidden on GitHub (comments: State ""): in
	// the Discussion tab alone, folded, why told (see hiddenCard); out of
	// what waits on me, of what's answered, edited, mentioned
	Hidden      []review
	Description string   // its body, markdown
	History     []pushed // its commits, its force-pushes, oldest first (the Discussion tab's, see pushCards)

	fetched
}

// fetched: how a pane's details (a pull request's, a Sentry issue's event,
// a ticket's) came: when (zero: not yet, or failed only), the last fetch's
// failure, never (static: the demo's)
type fetched struct {
	at     time.Time
	err    string
	static bool
}

// errRetry: how long a failure holds, before fetching again
const errRetry = 15 * time.Second

// toFetch: whether to fetch the details of key (f: what came of them, nil:
// nothing yet) now: the pane open on them (not its Agent tab), not under
// way, missing or older than fresh (failed: than errRetry)
func (m *model) toFetch(key string, f *fetched, fresh time.Duration) bool {
	if !m.detailShown() || m.shownTab() == tabAgent || m.fetching[key] {
		return false
	}
	return m.stale(f, fresh)
}

// stale: whether f is to be fetched again: never fetched, failed past
// errRetry, fetched past fresh; never, static
func (m *model) stale(f *fetched, fresh time.Duration) bool {
	switch {
	case f == nil:
		return true
	case f.static:
		return false
	case f.err != "":
		return m.now.Sub(f.at) >= errRetry
	}
	return m.now.Sub(f.at) >= fresh
}

// failed: f, its fetch failed (why), now
func (f *fetched) failed(why string, now time.Time) { f.err, f.at = why, now }

// stale: f, to fetch again when shown (r), shown meanwhile
func (f *fetched) stale() {
	if !f.static && !f.at.IsZero() {
		f.at = f.at.Add(-24 * time.Hour)
	}
}

type check struct {
	Name, State string // State: SUCCESS, FAILURE, CANCELLED, PENDING, SKIPPED
	Took        time.Duration
	Running     bool // Took: how long it's been running
	Ignored     bool // left out of the CI's state (see ignoredCheck in deck/github)
	Queue       bool // its merge group's (in the merge queue), not the pull request's
	URL         string
	Log         []logLine // why it failed (see checklog.go)
}

// reviewer: a team or a person asked for a review, or who reviewed (State:
// REQUESTED, APPROVED, CHANGES_REQUESTED, COMMENTED, DISMISSED)
type reviewer struct {
	Name      string
	Team, Bot bool
	CodeOwner bool       // asked as a code owner (a team still asked: GitHub tells no more)
	State     string     // a team's: its review's, REQUESTED while asked
	Stale     bool       // a review of an older commit than the head
	Again     bool       // asked again since its review
	Members   []reviewer // a team's: those it auto-assigned, those who reviewed on its behalf
}

// rawRequest, rawReview: github_pr_details's reviewers, as it tells them
type rawRequest struct {
	Team, Name, Login string
	Bot               bool
	CodeOwner         bool `json:"code_owner"`
	At                string
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// teamAsk: a team asked for a review, when (all of them, those asked no
// more too)
type teamAsk struct{ Slug, At string }

// assignedBy: the team that auto-assigned the person asked (q), as far as
// GitHub tells (it doesn't, quite): one asked up to 15 seconds before them,
// that they are a member of (members: their teams among those), the first
// whose auto-assignment isn't known yet (marked so), else the first (one
// assigning several); "": none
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

// reviewers: who reviews, as GitHub's sidebar shows them: the teams (code
// owners first), each with the members reviewing for it (on its behalf,
// else asked as it auto-assigned them, see assignedBy), then the people on
// their own, bots last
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
	asked, reviewed := map[string]bool{}, map[string]bool{} // people asked, people who reviewed
	for _, q := range requests {
		if q.Team == "" {
			asked[q.Login] = true
		}
	}
	var people []reviewer
	for _, v := range reviews {
		if v.State == "PENDING" { // a review not submitted yet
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
	assigned := map[string]bool{}                                                                     // the teams whose auto-assignment is known
	slices.SortStableFunc(requests, func(a, b rawRequest) int { return strings.Compare(a.At, b.At) }) // (RFC 3339: in order)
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
	for _, t := range teams { // those asked first, as GitHub lists them
		slices.SortStableFunc(t.Members, func(a, b reviewer) int {
			return cmp.Compare(boolInt(a.State != "REQUESTED"), boolInt(b.State != "REQUESTED"))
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

// thread: a review thread: where (Start: its first line, a comment on
// several; Side: LEFT, on the old file's), its first comment (Author,
// Body, At), the code it's on (Hunk: its diff's last lines, the first's
// numbers in the old file and the new: HunkOld, HunkNew, 0 not known), the
// replies (Replies of them, Comments those told), the review it came in
// (its id)
type thread struct {
	MarkOnly  bool   // its lines' bar alone, no card: a box open on them, a draft left (see lineMarks)
	ID        string // GitHub's (a reply's: see github_draft_reply)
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
	Draft     bool       // started in my pending review: only I see it, until I submit it
	Mine      bool       // its first comment mine
	Comment   string     // its first comment's id (see editComment)
	Acked     bool       // open, its latest comment acknowledged (see acknowledge): not counted, till a reply
	URL       string     // its first comment's page
	Unfolded  bool       // resolved, shown in full all the same: comment mode's cursor on it (see unfolded)
	Reactions []reaction // its first comment's
	Sending   bool       // its first comment, edited here, not yet taken by GitHub (see saveEdit, sending)
	Note      int        // a note of mine on an agent's work, its id: deck's alone, no GitHub's (see worknotes.go)
	NoteSent  bool       // that note sent to the agent (dimmed)
}

// reaction: one of GitHub's on a comment (Content: THUMBS_UP, HEART…, see
// reactionFaces), how many gave it, whether I did
type reaction struct {
	Content string
	Count   int
	Mine    bool
}

// comment: a reply in a thread, a comment on the pull request
type comment struct {
	ID        string // GitHub's (see editComment)
	Author    string
	Bot       bool
	Body      string
	At        time.Time
	Acked     bool   // acknowledged (see acknowledge): shown, not counted
	Draft     bool   // a reply in my pending review (see thread)
	Mine      bool   // I wrote it
	Hidden    string // hidden on GitHub: why (its minimizedReason: outdated, resolved, off-topic…), see detail.Hidden
	URL       string // its page
	Reactions []reaction
	Sending   bool // edited here, not yet taken by GitHub (see saveEdit)
}

// pushed: a commit on a pull request (Kind "commit": Oid, its subject,
// when committed: GitHub tells no push's time), a force-push ("force": Oid
// the head after it, Before the one before, when)
type pushed struct {
	Kind, Oid, Before, Headline, Author, URL string
	At                                       time.Time
}

// review: a review submitted, its summary (Body, "": none), for the
// Discussion tab (see discussionStops), its threads by its id
type review struct {
	ID, Author, State, Body string
	Bot                     bool
	At                      time.Time
	Acked                   bool   // its summary acknowledged (see acknowledge)
	Mine                    bool   // I wrote it
	Hidden                  string // hidden on GitHub: why, as a comment's
	URL                     string // its page
	Reactions               []reaction
}

// detailsFresh: how long fetched details hold, while shown
const detailsFresh = time.Minute

type detailMsg struct {
	key string
	d   *detail
	err string
}

// detailRow: the row whose pull request's details a row shows: its own, a
// child's parent's
func detailRow(r *board.Row) *board.Row {
	if r != nil && r.Child && r.Parent != nil {
		return r.Parent
	}
	return r
}

// detailKey: the pull request a row's details are of ("": none)
func detailKey(r *board.Row) string {
	r = detailRow(r)
	if r == nil || r.Number == 0 || r.Repo == "" {
		return ""
	}
	return fmt.Sprintf("pr:%s#%d", r.Repo, r.Number)
}

// fetchDetails: fetches the selected row's pull request's details, when the
// pane shows one of their tabs and they're missing or stale (nil otherwise);
// its diff, its Code tab shown (see fetchDiff)
func (m *model) fetchDetails() tea.Cmd {
	return tea.Batch(m.fetchDiff(), m.fetchPending(), m.fetchRowDetails())
}

// fetchRowDetails: the shown row's details (but its diff: see fetchDiff)
func (m *model) fetchRowDetails() tea.Cmd {
	r := m.selected()
	if r != nil && r.Issue != nil { // a Sentry issue's, instead
		return m.fetchIssue(r)
	}
	if r != nil && r.Ticket != nil { // a Linear ticket's
		return m.fetchTicket(r)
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

// fetchPR: fetches r's pull request's details (detailKey), whatever they are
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
			return detailMsg{key: key, err: "Could not fetch it from GitHub: " + firstLine(cmp.Or(out, err.Error()))}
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
	if msg.err != "" {
		d := m.details[msg.key]
		if d == nil {
			d = &detail{}
			m.details[msg.key] = d
		}
		d.failed(msg.err, m.now)
		return
	}
	msg.d.at = m.now
	m.details[msg.key] = msg.d
}

// rowBehind: a pull request's row behind its details just fetched (its
// checks failing, done, since its tracker last ran): its tracker rerun,
// the row catching up (then its details fetched again, see setRows); once
// a minute at most (see caughtUp), lest the two never agree. An open one's
// alone: a queued one's CI, its merge group's
func (m *model) rowBehind(key string) tea.Cmd {
	d := m.details[key]
	if d == nil || d.err != "" || d.static {
		return nil
	}
	for _, r := range m.rows {
		if detailKey(r) != key || r.Group != board.Review && r.Stage != board.StOpen && r.Stage != board.StAuto {
			continue
		}
		ci, running := checksCI(d.Checks)
		if r.CI == ci && r.CIRunning == running || r.CI != "FAILURE" && r.CI != "PENDING" && r.CI != "SUCCESS" {
			return nil
		}
		tracker := fmt.Sprintf("merge-queue --pr %s#%d", r.Repo, r.Number) // (mine: see board.Inputs.Mine)
		if r.Group == board.Review {
			tracker = "review-queue"
		}
		if at, ok := m.caughtUp[tracker]; ok && m.now.Sub(at) < time.Minute {
			return nil
		}
		if m.caughtUp == nil {
			m.caughtUp = map[string]time.Time{}
		}
		m.caughtUp[tracker] = m.now
		rerun := m.refresh(tracker)
		return func() tea.Msg { // (its own message: refreshedMsg tells r's refresh over)
			rerun()
			return caughtUpMsg{}
		}
	}
	return nil
}

// caughtUpMsg: a tracker rerun for a row behind its details, over (its
// row reloads as the tracker writes its cache: nothing to do)
type caughtUpMsg struct{}

// checksCI: a pull request's CI, as its tracker tells it (see CI and
// CIRunning in deck/github): FAILURE, one failing (cancelled too: it blocks merging
// all the same); PENDING, one running; else SUCCESS. Its own checks
// counted, not those the CI leaves out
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

// staleDetails: the details fetched go stale (r): fetched again when shown,
// shown meanwhile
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
}

// staleWork: r's pull request's details, its ticket's, stale
func (m *model) staleWork(r *board.Row) {
	if d := m.details[detailKey(r)]; d != nil {
		d.stale()
	}
	if r.Ticket != nil && m.tickets[r.Ticket.ID] != nil {
		m.tickets[r.Ticket.ID].stale()
	}
}

// staleRow: the details of what a row's work was about (see syncKey) go
// stale, every row showing it: fetched again, shown now
func (m *model) staleRow(key string) tea.Cmd {
	for _, r := range m.rows {
		if syncKey(r) != key {
			continue
		}
		m.staleWork(r)
		if r.Issue != nil && m.issues[r.Issue.ID] != nil {
			m.issues[r.Issue.ID].stale()
		}
	}
	return m.fetchDetails()
}

// labelOf: the label of a row showing what key is about (see syncKey),
// the key itself without one
func (m *model) labelOf(key string) string {
	for _, r := range m.rows {
		if syncKey(r) == key {
			return r.Label()
		}
	}
	return key
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return l
}

// parseDetails reads github_pr_details's JSON
func parseDetails(data []byte, now time.Time) (*detail, error) {
	type rawCheck struct {
		Name, URL, State string
		Started          *time.Time
		Completed        *time.Time
		Ignored          bool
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
		DiscussionReviews []review  `json:"discussion_reviews"`
		Conversation      []comment // the comments on the pull request
		History           []pushed
		Requests          []rawRequest
		Reviews           []rawReview
		TeamRequests      []teamAsk           `json:"team_requests"`
		Memberships       map[string][]string // the people asked, their teams among those asked just before

		ApprovalsRequired int `json:"approvals_required"`
		Approvals         int
		OwnersMissing     int `json:"owners_missing"`
	}
	if err := clean.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	d := &detail{Description: raw.Description, Reviewers: reviewers(raw.Requests, raw.Reviews, raw.TeamRequests, raw.Memberships),
		ApprovalsRequired: raw.ApprovalsRequired, Approvals: raw.Approvals, OwnersMissing: raw.OwnersMissing}
	for _, r := range raw.DiscussionReviews { // (hidden ones apart, see detail.Hidden)
		if r.Hidden != "" {
			d.Hidden = append(d.Hidden, r)
		} else {
			d.Reviews = append(d.Reviews, r)
		}
	}
	for _, c := range raw.Conversation {
		if c.Hidden != "" {
			d.Hidden = append(d.Hidden, review{ID: c.ID, Author: c.Author, Bot: c.Bot, Body: c.Body, At: c.At, Mine: c.Mine, Hidden: c.Hidden, URL: c.URL,
				Reactions: c.Reactions})
		} else {
			d.Comments = append(d.Comments, c)
		}
	}
	d.History = raw.History
	queue := len(raw.QueueChecks)
	for i, c := range append(raw.QueueChecks, raw.Checks...) {
		ch := check{Name: c.Name, State: c.State, Ignored: c.Ignored, URL: c.URL, Queue: i < queue}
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
