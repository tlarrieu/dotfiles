package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"deck/archive"
	"deck/board"
)

const archivedKey, archivedPR = "pr:acme/api#4120", "acme/api#4120"

// archiving: the demo's board at 15:00, a row of the key archived
func archiving(t *testing.T, key string) (*model, *stubs) {
	t.Helper()
	m, s := demoModel(t)
	resize(m, 160, 50)
	m.now = time.Date(2026, 12, 29, 15, 0, 0, 0, time.Local)
	m.setRows(m.rows, m.status, false)
	pickKey(t, m, key)
	press(m, "e")
	return m, s
}

func rowOf(t *testing.T, m *model, key string) *board.Row {
	t.Helper()
	i := slices.IndexFunc(m.rows, func(r *board.Row) bool { return r.Key == key })
	if i < 0 {
		t.Fatalf("no row %s", key)
	}
	return m.rows[i]
}

func again(m *model) { m.setRows(m.rows, m.status, true) }

func TestArchive(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
	m.now = time.Date(2026, 12, 29, 15, 0, 0, 0, time.Local)
	r := m.visible[pickKey(t, m, archivedKey)]
	r.Asked, r.Mention, r.Said, r.Spoken = archive.Me, "c9", 500, 400
	next := "pr:acme/web#975" // past the issue under it
	needing := len(m.ranking())
	press(m, "e")
	if m.visibleAt(archivedKey) >= 0 || m.selected().Key != next {
		t.Fatalf("listed still, or on %s, not %s", m.selected().Key, next)
	}
	wantIn(t, m.note, "#4120 archived till tomorrow 06:00 · ge: see them")
	for _, want := range []string{"github_acknowledge_mention c9", "github_acknowledge acme/api 4120 500"} {
		if !slices.Contains(s.called, want) {
			t.Errorf("%s: not called: %q", want, s.called)
		}
	}
	if s.last(s.reran) != "review-queue" {
		t.Errorf("reran %q", s.reran)
	}
	if n := len(m.ranking()); n != needing-2 { // its issue too
		t.Errorf("needing me: %d, not %d", n, needing-2)
	}
	wantIn(t, ansi.Strip(m.viewList(140)), "1 archived · ge")
	press(m, "u")
	if m.visibleAt(archivedKey) >= 0 || strings.Contains(ansi.Strip(m.viewList(140)), "archived") {
		t.Error("told in the focus view")
	}
	press(m, "u")

	m.filter.SetValue("exchange rates")
	m.refilter()
	wantIn(t, ansi.Strip(m.viewList(140)), "1 archived matches · ge")
	m.filter.SetValue("")
	m.refilter()

	press(m, "g", "e")
	if m.mode != archiveMode || len(m.visible) != 2 || m.selected().Key != archivedKey || m.treeOver(m.visible[1]) != m.selected() { // its issue under it
		t.Fatalf("mode %v, %d there", m.mode, len(m.visible))
	}
	view := ansi.Strip(m.viewList(140))
	wantIn(t, view, "Others'", "back 06:00 · ")
	if strings.Contains(view, "Mine") {
		t.Errorf("none of mine:\n%s", view)
	}
	press(m, "j", "e") // from its issue
	if len(m.visible) != 0 || len(m.archived) != 0 {
		t.Error("not back")
	}
	wantIn(t, ansi.Strip(m.viewList(140)), "Nothing archived")
	press(m, "q")
	if m.mode != stagesMode || m.visibleAt(archivedKey) < 0 {
		t.Errorf("q: mode %v, or not back on the list", m.mode)
	}
}

func TestArchiveLimits(t *testing.T) {
	for name, c := range map[string]struct {
		key    string
		change func(r *board.Row)
		dated  bool
	}{
		"mine":                          {"pr:acme/api#4133", func(*board.Row) {}, true},
		"my ticket":                     {"linear:INV-31", func(*board.Row) {}, true},
		"my ticket, done and talked on": {"linear:INV-31", func(r *board.Row) { r.Ticket.Type, r.Ticket.Talk = "completed", "c" }, false},
		"asked by name":                 {archivedKey, func(r *board.Row) { r.Asked = archive.Me }, true},
		"asked by name, a draft":        {archivedKey, func(r *board.Row) { r.Asked, r.Review = archive.Me, "DRAFT" }, false},
		"changed since my review":       {archivedKey, func(r *board.Row) { r.Review = "REVIEW_CHANGED" }, true},
		"changed since, approved":       {archivedKey, func(r *board.Row) { r.Review, r.Approved = "REVIEW_CHANGED", true }, false},
		"asked of my team":              {"pr:acme/api#4111", func(r *board.Row) { r.Asked = archive.Team }, false},
		"there for its mention":         {archivedKey, func(r *board.Row) { r.Review = "OPEN" }, false},
	} {
		m, _ := demoModel(t)
		pickKey(t, m, c.key)
		c.change(m.selected())
		press(m, "e")
		e, ok := m.archived[c.key]
		if !ok || !e.Until.IsZero() != c.dated || strings.Contains(m.note, "till") != c.dated {
			t.Errorf("%s: %+v, said %q", name, e, m.note)
		}
	}
}

func TestArchiveRefused(t *testing.T) {
	for key, why := range map[string]string{"pr:acme/api#4127": "an agent is on it", "pr:acme/web#981": "work not pushed", "linear:INV-31": "an agent is on it"} {
		m, s := demoModel(t)
		pickKey(t, m, key)
		switch r := m.selected(); r.Label() {
		case "#981":
			r.Ahead = 1
		case "INV-31":
			r.Session = "7"
		}
		press(m, "e")
		if len(m.archived) != 0 || len(s.called) != 0 || !strings.Contains(m.note, "not archived: "+why) {
			t.Errorf("%s: archived, or %q", key, m.note)
		}
	}
	m, s := demoModel(t)
	for _, r := range m.visible {
		if archiveKey(r) == "" {
			pickKey(t, m, r.Key)
			press(m, "e")
		}
	}
	if len(m.archived) != 0 || len(s.called) != 0 {
		t.Errorf("an issue, local work: %v, %q", m.archived, s.called)
	}
}

func TestArchiveBack(t *testing.T) {
	for name, c := range map[string]struct {
		change func(m *model, r *board.Row)
		back   bool
	}{
		"nothing":          {func(*model, *board.Row) {}, false},
		"a push":           {func(_ *model, r *board.Row) { r.CI, r.Add = "PENDING", 999 }, false},
		"a bot":            {func(_ *model, r *board.Row) { r.Said += 1000 }, false},
		"someone's word":   {func(_ *model, r *board.Row) { r.Said += 10; r.Spoken += 10 }, true},
		"asked again":      {func(_ *model, r *board.Row) { r.Since = r.Since.Add(time.Minute) }, true},
		"an agent":         {func(_ *model, r *board.Row) { r.Session = "9" }, true},
		"the next night":   {func(m *model, _ *board.Row) { m.now = m.now.Add(14 * time.Hour) }, false},
		"the next morning": {func(m *model, _ *board.Row) { m.now = m.now.Add(15 * time.Hour) }, true},
	} {
		m, _ := demoModel(t)
		resize(m, 160, 50)
		m.now = time.Date(2026, 12, 29, 15, 0, 0, 0, time.Local)
		r := rowOf(t, m, archivedKey)
		r.Asked, r.Said, r.Spoken = archive.Me, 1000, 1000
		again(m)
		pickKey(t, m, archivedKey)
		press(m, "e")
		c.change(m, r)
		again(m)
		if back := m.visibleAt(archivedKey) >= 0; back != c.back || back == m.isAway(r) {
			t.Errorf("%s: back %v", name, back)
		}
		if c.back && !m.unseen(r) {
			t.Errorf("%s: not marked new", name)
		}
	}
}

// deck open meanwhile: back on the second
func TestArchiveMorning(t *testing.T) {
	m, _ := archiving(t, "pr:acme/api#4133")
	saved := -1
	m.saveArchive = func(all map[string]archive.Entry) error { saved = len(all); return nil }
	m.Update(clockMsg(time.Date(2026, 12, 30, 5, 59, 59, 0, time.Local)))
	if m.visibleAt("pr:acme/api#4133") >= 0 || saved >= 0 {
		t.Error("back early")
	}
	m.Update(clockMsg(time.Date(2026, 12, 30, 6, 0, 0, 0, time.Local)))
	if m.visibleAt("pr:acme/api#4133") < 0 || saved != 0 {
		t.Error("not back")
	}
	m.saveArchive = func(map[string]archive.Entry) error { return errors.New("full") }
	pickKey(t, m, "pr:acme/api#4133")
	m.keepArchive()
	wantIn(t, m.note, "isn't saved: full")
}

// A ticket's comments, told once it's archived: against its last update shown
func TestArchiveTicketSaid(t *testing.T) {
	const key = "linear:INV-31"
	m, _ := archiving(t, key)
	r := rowOf(t, m, key)
	shown := r.Since
	r.Spoken, r.Since = shown.Unix(), shown.Add(time.Hour) // moved, no one's word
	again(m)
	if m.visibleAt(key) >= 0 {
		t.Error("back for a comment shown")
	}
	r.Spoken = shown.Unix() + 60 // before it was archived, not fetched then
	again(m)
	if m.visibleAt(key) < 0 {
		t.Error("not back")
	}
}

// A comment Linear dates its ticket's update before: shown when fetched since,
// or brought it back already
func TestArchiveTicketSaidLate(t *testing.T) {
	const key = "linear:INV-31"
	for name, c := range map[string]struct {
		fetched time.Duration // after the ticket's update; 0: not known
		known   bool          // the comment's time
		back    bool
	}{
		"fetched since":  {time.Hour, false, false},
		"fetched before": {10 * time.Second, false, true},
		"not known":      {0, false, true},
		"back for it":    {0, true, false},
	} {
		m, _ := demoModel(t)
		resize(m, 160, 50)
		m.now = time.Date(2026, 12, 29, 15, 0, 0, 0, time.Local)
		r := rowOf(t, m, key)
		said := r.Since.Unix() + 29
		if c.fetched > 0 {
			m.status.TicketsAt = r.Since.Add(c.fetched)
		}
		if c.known {
			r.Spoken = said
		}
		m.setRows(m.rows, m.status, false)
		pickKey(t, m, key)
		press(m, "e")
		r.Spoken = said
		again(m)
		if back := m.visibleAt(key) >= 0; back != c.back {
			t.Errorf("%s: back %v", name, back)
		}
	}
}

// Gone from the archive once its work's over, or told no more for good; never
// while the trackers fail
func TestArchiveOver(t *testing.T) {
	m, _ := archiving(t, "pr:acme/api#4133")
	r := rowOf(t, m, "pr:acme/api#4133")
	r.Stage, r.Group = board.StDeploying, board.Shipping
	again(m)
	if len(m.archived) != 0 || m.visibleAt(r.Key) < 0 || m.unseen(r) {
		t.Error("merged: archived still, or new")
	}

	m, _ = archiving(t, archivedKey)
	rest := slices.DeleteFunc(slices.Clone(m.rows), func(r *board.Row) bool { return r.Key == archivedKey })
	all, down := m.rows, m.status
	down.Stale = "HTTP 502"
	step := func(rows []*board.Row, st board.Status, after time.Duration, kept bool) {
		t.Helper()
		m.now = m.now.Add(after)
		m.setRows(rows, st, true)
		if _, ok := m.archived[archivedKey]; ok != kept {
			t.Errorf("%v later: kept %v", after, ok)
		}
	}
	step(rest, down, 0, true)
	step(rest, down, 2*time.Hour, true)
	step(rest, m.status, 0, true)
	m.status.Stale = ""
	step(rest, board.Status{}, time.Minute, true)
	step(all, board.Status{}, 30*time.Minute, true)
	step(rest, board.Status{}, time.Hour, true)
	step(rest, board.Status{}, 59*time.Minute, true)
	step(rest, board.Status{}, 2*time.Minute, false)
}

// joinedRows: a ticket over two pull requests of mine, a sub-issue of it
func joinedRows() (ticket, sub, one, two *board.Row) {
	pr := func(n int) *board.Row {
		return &board.Row{Key: "pr:o/api#" + itoa(n), Group: board.Iterate, Stage: board.StOpen, Repo: "o/api", Number: n, Title: "Change " + itoa(n), Review: "REVIEW_REQUIRED", NeedsMe: true}
	}
	one, two = pr(1), pr(2)
	two.Search = "change 2"
	one.Joined, two.Joined, one.Shares, two.Shares = one, one, true, true
	row := func(id string, under *board.Row) *board.Row {
		return &board.Row{Key: board.TicketKey(id), Group: board.Iterate, Stage: board.StOpen, Project: id, Title: "T " + id, Child: true, Parent: under,
			Ticket: &board.Ticket{ID: id, Type: "started", Assignee: "me"}, Since: time.Unix(1000, 0)}
	}
	ticket = row("X-1", one)
	return ticket, row("X-2", ticket), one, two
}

func TestArchiveTree(t *testing.T) {
	open := func() (*model, []*board.Row) {
		m, _ := demoModel(t)
		resize(m, 160, 50)
		ticket, sub, one, two := joinedRows()
		rows := []*board.Row{ticket, sub, one, two}
		m.setRows(rows, m.status, false)
		return m, rows
	}
	listed := func(m *model, want ...string) {
		t.Helper()
		var got []string
		for _, r := range m.visible {
			got = append(got, r.Label())
		}
		if !slices.Equal(got, want) {
			t.Errorf("listed %q, want %q", got, want)
		}
	}
	m, rows := open()
	listed(m, "X-1", "X-2", "#1", "#2")
	pickKey(t, m, "pr:o/api#1")
	press(m, "e")
	listed(m, "X-1", "X-2", "#2") // its first pull request gone, the ticket stays over the other
	m.View()
	pickKey(t, m, "pr:o/api#2")
	press(m, "e")
	listed(m)
	wantIn(t, m.note, "#2 archived, X-1, X-2 with it, till")
	rows[1].Spoken = m.now.Unix() // the sub-issue: with those archived with it
	again(m)
	listed(m, "X-1", "X-2", "#2")

	m, _ = open()
	pickKey(t, m, "linear:X-1")
	press(m, "e")
	listed(m)
	wantIn(t, ansi.Strip(m.viewList(140)), "1 archived · ge")
	press(m, "g", "e")
	listed(m, "X-1", "X-2", "#1", "#2")
	if n := strings.Count(ansi.Strip(m.viewList(140)), "back 06:00"); n != 1 {
		t.Errorf("a tree's time told %d times", n)
	}
	for i, want := range []bool{false, true, true, true} {
		if over := m.treeOver(m.visible[i]) == m.visible[0]; over != want {
			t.Errorf("%s: under X-1 %v", m.visible[i].Label(), over)
		}
	}
	m.filter.SetValue("change 2")
	m.refilter()
	listed(m, "X-1", "X-2", "#1", "#2")
	m.filter.SetValue("")
	m.refilter()
	pickKey(t, m, "linear:X-2") // any of them: all back
	press(m, "e")
	listed(m)
	wantIn(t, m.note, "X-2 back on the list, #1, #2, X-1 with it")
	press(m, "g", "e")
	listed(m, "X-1", "X-2", "#1", "#2")

	rowOf(t, m, "linear:X-1").Spoken = m.now.Unix() // back, the cursor there
	again(m)
	m.View()
	if len(m.archived) != 0 {
		t.Error("someone's word: archived still")
	}

	// Archived one by one: a tree each
	m, _ = open()
	pickKey(t, m, "pr:o/api#1")
	press(m, "e")
	m.now = m.now.Add(time.Minute)
	pickKey(t, m, "pr:o/api#2")
	press(m, "e")
	press(m, "g", "e")
	listed(m, "X-1", "X-2", "#2", "#1")
	if m.treeOver(m.visible[3]) != nil || m.treeOver(m.visible[2]) != m.visible[0] {
		t.Error("the one archived alone drawn with the others")
	}
	pickKey(t, m, "pr:o/api#2")
	press(m, "e")
	listed(m, "#1")

	m, rows = open()
	pickKey(t, m, "linear:X-1")
	press(m, "e")
	fresh := *rows[1]
	fresh.Key, fresh.Ticket, fresh.Project = "linear:X-3", &board.Ticket{ID: "X-3", Type: "started", Assignee: "me"}, "X-3"
	m.setRows(append(slices.Clone(rows), &fresh), m.status, true)
	if m.visibleAt("linear:X-1") < 0 || m.visibleAt("linear:X-3") < 0 || m.visibleAt("linear:X-2") >= 0 {
		t.Error("a new sub-issue: not shown under it")
	}
	pickKey(t, m, "linear:X-1")
	press(m, "e")
	if len(m.archived) != 0 {
		t.Error("e on one shown for another: not back")
	}
}

// Done, its talk handled: out of the inbox, za or not, listed again as someone
// comments; archived, in the archive still
func TestDoneTalkHandled(t *testing.T) {
	const key = "linear:INV-31"
	m, _ := demoModel(t)
	resize(m, 160, 50)
	r := rowOf(t, m, key)
	r.Ticket.Type, r.Ticket.Talk = "completed", "c9"
	again(m)
	pickKey(t, m, key)
	press(m, " ")
	m.move(0)
	if m.visibleAt(key) >= 0 {
		t.Error("listed still")
	}
	if strings.Contains(ansi.Strip(m.viewList(140)), "done") {
		t.Error("told as done")
	}
	press(m, "z", "a")
	if m.visibleAt(key) >= 0 {
		t.Error("za: listed")
	}
	press(m, "z", "a")
	r.Ticket.Talk = "c10"
	again(m)
	pickKey(t, m, key)
	press(m, "e")
	r.Ticket.Talk = ""
	again(m)
	if view := ansi.Strip(m.viewList(140)); !strings.Contains(view, "1 archived · ge") || strings.Contains(view, "1 done") {
		t.Errorf("archived:\n%s", view)
	}
	press(m, "g", "e")
	if m.visibleAt(key) < 0 {
		t.Error("not in the archive")
	}
}
