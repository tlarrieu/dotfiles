package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/pullrequest"
	"deck/ui"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// instantModel: a review with my draft, bob's thread and a mention of me, its
// details as fetched (not the demo's); a ticket
func instantModel(t *testing.T) (*model, *stubs) {
	m, s := demoModel(t)
	resize(m, 160, 50)
	r := rowOf(t, m, "pr:acme/api#4120")
	r.Threads, r.Comments, r.Drafts, r.Mention = 1, 1, 2, "c9"
	m.details[detailKey(r)] = &detail{
		Details: pullrequest.Details{Threads: []pullrequest.Thread{
			{ID: "t1", Comment: "k1", Review: "r1", Path: "a.rb", Line: 3, Author: "bob", Body: "Why?", Mine: false,
				Comments: []pullrequest.Comment{{ID: "k2", Author: "me", Body: "So", Mine: true, Draft: true}}},
			{ID: "t2", Comment: "k3", Review: "r2", Path: "a.rb", Line: 9, Author: "me", Body: "Name it", Mine: true, Draft: true}},
			Comments:  []pullrequest.Comment{{ID: "c1", Author: "bob", Body: "Ready"}},
			Reviewers: []pullrequest.Reviewer{{Name: "me", State: "REQUESTED"}}},
		fetched: fetched{at: m.now}}
	return m, s
}

// told: what r's row and its tabs show
func (m *model) toldOf(r *board.Row) string {
	out := m.marks(r, false, plainly, 0) + "|" + r.Title + "|" + r.CI + "|" + r.Review + "|" + fmt.Sprint(r.Answered, r.Closed, r.Group, r.Stage, r.QueuePos, r.Since, r.Faded, r.NeedsMe, r.Merge, m.sectionKey(r))
	if r.Ticket != nil {
		d := m.tickets[r.Ticket.ID]
		return out + fmt.Sprintf("%+v %+v %s", *r.Ticket, d.Comments, d.Issue.Description)
	}
	d := m.details[detailKey(r)]
	return out + fmt.Sprintf("%+v %+v %+v %+v %s", d.Threads, d.Reviews, d.Comments, d.Reviewers, d.Description)
}

// Each action: on the row and in its tabs as I press, whatever its tracker
// tells meanwhile; all of it as it was should it fail
func TestInstant(t *testing.T) {
	const pr, ticket = "pr:acme/api#4120", "linear:INV-31"
	icons := func(want, not string) func(*model, *board.Row) bool {
		return func(m *model, r *board.Row) bool {
			got := m.marks(r, false, plainly, 0)
			return (want == "" || strings.Contains(got, want)) && (not == "" || !strings.Contains(got, not))
		}
	}
	for name, c := range map[string]struct {
		key  string
		do   func(m *model, r *board.Row) tea.Cmd
		want func(m *model, r *board.Row) bool
	}{
		"a review": {pr, func(m *model, r *board.Row) tea.Cmd { return m.postReview(r, r, "APPROVE", "Good", "") }, func(m *model, r *board.Row) bool {
			d := m.details[detailKey(r)]
			return icons("", glyphs.DraftComment)(m, r) && !r.Asks() && len(d.Reviews) == 1 && d.Reviews[0].ID == "r2" && d.Reviewers[0].State == "APPROVED"
		}},
		"a review discarded": {pr, func(m *model, r *board.Row) tea.Cmd {
			m.confirmDiscard(r, r, 2)
			return m.confirm.onYes()
		}, func(m *model, r *board.Row) bool {
			return icons("", glyphs.DraftComment)(m, r) && len(m.details[detailKey(r)].Threads) == 1
		}},
		"a draft deleted": {pr, func(m *model, r *board.Row) tea.Cmd {
			m.confirmDrop(r, "k3")
			return m.confirm.onYes()
		}, icons(glyphs.DraftComment+" 1", "")},
		"a draft reply":      {pr, func(m *model, r *board.Row) tea.Cmd { return m.draftReply(r, nil, "t1", "And") }, icons(glyphs.DraftComment+" 3", "")},
		"a comment":          {pr, func(m *model, r *board.Row) tea.Cmd { return m.sendComment(r, nil, "Hi") }, func(m *model, r *board.Row) bool { return !r.Asks() }},
		"acknowledged":       {pr, func(m *model, r *board.Row) tea.Cmd { r.Mention = ""; return m.acknowledge(r) }, icons("", glyphs.Thread)},
		"a mention":          {pr, func(m *model, r *board.Row) tea.Cmd { return m.acknowledge(r) }, func(m *model, r *board.Row) bool { return !r.Asks() }},
		"a ticket's comment": {ticket, func(m *model, r *board.Row) tea.Cmd { return m.postComment(r, nil, "INV-31", "c1", "On it") }, icons("", glyphs.Comment)},
		"a ticket's edited": {ticket, func(m *model, r *board.Row) tea.Cmd { return m.saveEdit(r, nil, "INV-31", "c2", "Better") }, func(m *model, r *board.Row) bool {
			return m.tickets["INV-31"].Comments[1].Body == "Better"
		}},
		"a ticket's status": {ticket, func(m *model, r *board.Row) tea.Cmd {
			m.openStates(r, []string{"s1\tTodo\tunstarted", "s2\tIn Progress\tstarted"})
			return m.picker.OnDone([]ui.PickItem{{Label: "In Progress", Value: "s2"}})
		}, func(m *model, r *board.Row) bool {
			return r.Ticket.State == "In Progress" && r.CI == board.TicketFace(r.Ticket)
		}},
		"a ticket's title": {ticket, func(m *model, r *board.Row) tea.Cmd {
			return m.describeSave(r, "INV-31", "Renamed", func() {}, func() {}, "linear_save", "INV-31", "{}")
		}, func(m *model, r *board.Row) bool { return r.Title == "Renamed" && r.Ticket.Title == "Renamed" }},
		"queued": {"pr:acme/api#4127", func(m *model, r *board.Row) tea.Cmd { return m.concerns(r, nil) }, func(m *model, r *board.Row) bool {
			return r.Stage == board.StQueued && r.Review == "QUEUED" && r.Merge.Queue == "in"
		}},
		"out of the queue": {"pr:acme/api#4102", func(m *model, r *board.Row) tea.Cmd { return m.toggleQueue(r, "in") }, func(m *model, r *board.Row) bool {
			return r.Stage == board.StOpen && r.Review == "APPROVED" && r.QueuePos == 0 && m.sectionKey(r) == groupNames[board.Iterate]
		}},
		"reviewers": {pr, func(m *model, r *board.Row) tea.Cmd {
			m.openReviewers(r, []string{"user\tcarol\tCarol\tteammate"}, nil)
			return m.picker.OnDone([]ui.PickItem{{Label: "Carol", Value: "user:carol"}})
		}, func(m *model, r *board.Row) bool {
			all := m.details[detailKey(r)].Reviewers
			return len(all) == 2 && all[1].Name == "carol" && all[1].State == "REQUESTED"
		}},
	} {
		for _, fails := range []bool{true, false} {
			m, _ := instantModel(t)
			sh := m.sh
			m.sh = func(helper string, args ...string) (string, error) {
				if fails && !slices.Contains([]string{"github_pr_details", "linear_issue"}, helper) {
					return "", errors.New("no network")
				}
				return sh(helper, args...)
			}
			r := rowOf(t, m, c.key)
			if name == "acknowledged" {
				r.Mention = ""
			}
			tracked := *r // as its tracker tells, all along
			before := m.toldOf(r)
			cmd := c.do(m, r)
			if !c.want(m, r) {
				t.Errorf("%s: not at once: %s", name, m.toldOf(r))
			}
			rows := slices.Clone(m.rows)
			again := tracked
			rows[slices.Index(rows, r)] = &again
			m.setRows(rows, m.status, true)
			r = rowOf(t, m, c.key)
			if !c.want(m, r) {
				t.Errorf("%s, its tracker behind: %s", name, m.toldOf(r))
			}
			if !fails {
				continue
			}
			for _, msg := range msgsOf(cmd) {
				m.Update(msg)
			}
			if got := m.toldOf(rowOf(t, m, c.key)); got != before {
				t.Errorf("%s, failed:\n%s\nwas:\n%s", name, got, before)
			}
			if len(m.edits)+len(m.editing)+len(m.unedited)+len(m.touched)+len(m.syncing) != 0 {
				t.Errorf("%s, failed: left %v %v %v %v %v", name, m.edits, m.editing, m.unedited, m.touched, m.syncing)
			}
		}
	}
}

// msgsOf: cmd's own messages, not what they start
func msgsOf(cmd tea.Cmd) (out []tea.Msg) {
	if cmd == nil {
		return nil
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			out = append(out, msgsOf(c)...)
		}
	case doneMsg, commentedMsg:
		out = append(out, msg)
	}
	return out
}

// A fetch begun before a review is sent, landing after: not shown, asked again
func TestInstantOvertaken(t *testing.T) {
	m, _ := instantModel(t)
	r := rowOf(t, m, "pr:acme/api#4120")
	key := detailKey(r)
	behind := func() detailMsg {
		return detailMsg{key: key, id: key, d: &detail{Details: pullrequest.Details{Threads: []pullrequest.Thread{{ID: "t2", Mine: true, Draft: true}}}}}
	}
	drafts := func() bool { return strings.Contains(m.marks(r, false, plainly, 0), glyphs.DraftComment) }
	m.fetching[key] = true
	cmd := m.postReview(r, r, "COMMENT", "", "")
	m.gotDetails(behind())
	if drafts() || !m.details[key].old {
		t.Error("landed as it's sent: drafts again, or not to fetch again")
	}
	m.fetching[key] = true
	for _, msg := range msgsOf(cmd) {
		m.Update(msg)
	}
	m.gotDetails(behind())
	if drafts() || !m.details[key].old {
		t.Error("landed once sent: drafts again, or not to fetch again")
	}
	m.now = m.now.Add(time.Second)
	m.gotDetails(behind())
	if !drafts() {
		t.Error("fetched since: not shown")
	}
}

// Two edits in a row: the first one's trackers over don't take the second back
func TestInstantTwice(t *testing.T) {
	m, _ := instantModel(t)
	r := rowOf(t, m, "linear:INV-31")
	key, was := syncKey(r), r.Title
	m.editNow(key, func(r *board.Row) { r.Ticket.State = "Doing" })
	undo := m.editNow(key, func(r *board.Row) { r.Title = "Renamed" })
	m.Update(syncedMsg{key: key, edit: true})
	m.setRows(m.rows, m.status, true)
	if r.Title != "Renamed" || r.Ticket.State != "Doing" {
		t.Errorf("the first listed: %q, %s", r.Title, r.Ticket.State)
	}
	if undo(); r.Title != was || len(m.edits)+len(m.editing)+len(m.unedited) != 0 {
		t.Errorf("the second failed: %q, left %v %v", r.Title, m.edits, m.editing)
	}
}

// Queued: in the Outbox at once, the cursor going on down the list; back where
// it was should GitHub refuse it
func TestInstantQueue(t *testing.T) {
	r := func(key string) *board.Row {
		return &board.Row{Key: key, Group: board.Iterate, Stage: board.StOpen, Repo: "o/r", Number: len(key), Title: key, Merge: &board.Merge{Queue: "out"}}
	}
	m := newModel([]*board.Row{r("a"), r("bb"), r("ccc")}, board.Status{}, "")
	resize(m, 100, 30)
	m.sh = func(string, ...string) (string, error) { return "", errors.New("refused") }
	m.notify = func(bool, string) {}
	m.move(1)
	cmd := m.concerns(m.selected(), nil)
	if got := keys(m); got != "a ccc bb" || m.selected().Key != "ccc" {
		t.Errorf("listed %s, on %s", got, m.selected().Key)
	}
	for _, msg := range msgsOf(cmd) {
		m.Update(msg)
	}
	if got := keys(m); got != "a bb ccc" || len(m.syncing)+len(m.edits)+len(m.editing) != 0 {
		t.Errorf("refused: listed %s", got)
	}
}

// Two edits in a row, the first refused: the second stays; refused too: as it
// was
func TestInstantFirstFails(t *testing.T) {
	m, _ := instantModel(t)
	r := rowOf(t, m, "linear:INV-31")
	key, title, state := syncKey(r), r.Title, r.Ticket.State
	first := m.editNow(key, func(r *board.Row) { r.Ticket.State = "Doing" })
	second := m.editNow(key, func(r *board.Row) { r.Title = "Renamed" })
	if first(); r.Title != "Renamed" || r.Ticket.State != state {
		t.Errorf("the first refused: %q, %s", r.Title, r.Ticket.State)
	}
	m.setRows(m.rows, m.status, true)
	if r.Title != "Renamed" || r.Ticket.State != state {
		t.Errorf("reloaded: %q, %s", r.Title, r.Ticket.State)
	}
	if second(); r.Title != title || r.Ticket.State != state || len(m.edits)+len(m.editing)+len(m.unedited) != 0 {
		t.Errorf("both refused: %q, %s, left %v %v", r.Title, r.Ticket.State, m.edits, m.editing)
	}
}

// Two changes to details, whichever fails first: neither's left on them, nor
// the other's taken back unseen
func TestDetailsUndone(t *testing.T) {
	change := func(d *detail, i int) func() {
		undo := d.keep()
		d.Comments[i].Acked = true
		return undo
	}
	fresh := func() *detail {
		return &detail{Details: pullrequest.Details{Comments: []pullrequest.Comment{{ID: "a"}, {ID: "b"}}}}
	}
	d := fresh()
	first, second := change(d, 0), change(d, 1)
	second()
	first()
	if d.Comments[0].Acked || d.Comments[1].Acked || d.old {
		t.Errorf("the last one first: %+v, asked for again: %v", d.Comments, d.old)
	}
	d = fresh()
	first, _ = change(d, 0), change(d, 1)
	if first(); !d.Comments[1].Acked || !d.old {
		t.Errorf("the first one: %+v, asked for again: %v", d.Comments, d.old)
	}
}
