package main

import (
	"cmp"
	"deck/pullrequest"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

type detail struct {
	pullrequest.Details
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
	comments := func(l []pullrequest.Comment) {
		for _, c := range l {
			add("comment ", c.ID, " ", c.Acked, c.Draft, c.Hidden, c.Quiet)
		}
	}
	reviews := func(l []pullrequest.Review) {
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
	ci, running := pullrequest.CI(d.Checks)
	return (r.CI == "FAILURE" || r.CI == "PENDING" || r.CI == "SUCCESS") && (r.CI != ci || r.CIRunning != running)
}

// caughtUpMsg: key's row, its tracker rerun: the cache is written. failed:
// it isn't, the row still behind.
type caughtUpMsg struct {
	key    string
	failed bool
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
	d, err := pullrequest.Parse(data, now)
	if err != nil {
		return nil, err
	}
	return &detail{Details: *d}, nil
}
