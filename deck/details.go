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

const detailsFresh = time.Minute

type detailMsg = fetchedMsg[detail]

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
	d := m.detailsOf(m.selected())
	if d.key == "" || !m.toFetch(d.key, d.f, d.fresh) {
		return nil
	}
	return d.fetch()
}

func (m *model) fetchPR(r *board.Row) tea.Cmd {
	key, pr, now := detailKey(r), detailRow(r), m.now
	args := []string{pr.Repo, strconv.Itoa(pr.Number)}
	if pr.QueueCommit != "" { // its merge group's checks too
		args = append(args, pr.QueueCommit)
	}
	return fetch(m, query[detail]{key: key, id: key, what: "it", from: "GitHub", keep: true, fn: "github_pr_details", args: args,
		read: func(out []byte) (*detail, error) { return parseDetails(out, now) }})
}

func (m *model) gotDetails(msg detailMsg) {
	was := m.details[msg.id]
	if land(m, m.details, msg) && msg.err == "" && (was == nil || !was.has() || was.told() != msg.d.told()) {
		m.markBehind(msg.id)
	}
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
