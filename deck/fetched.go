package main

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/clean"
)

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
func landed[T any, P details[T]](kept map[string]P, key string, got P, why string, now time.Time) {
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

// state: f, from what it's part of
func (f *fetched) state() *fetched { return f }

// details: a pointer to one kind of them: a pull request's, a ticket's…
type details[T any] interface {
	*T
	state() *fetched
	failed(string, time.Time)
	came(time.Time)
}

// fetchedOf: nil: never asked for
func fetchedOf[T any, P details[T]](kept map[string]P, id string) *fetched {
	if d := kept[id]; d != nil {
		return d.state()
	}
	return nil
}

// query: details to ask for: key: as being fetched, kept on disk; id: among
// its kind. what, from: as a failure tells them
type query[T any] struct {
	key, id, what, from string
	keep                bool
	fn                  string
	args                []string
	read                func(out []byte) (*T, error) // nil: as they come
}

// fetchedMsg: err: why not, d nil then
type fetchedMsg[T any] struct {
	key, id string
	d       *T
	err     string
}

func fetch[T any](m *model, q query[T]) tea.Cmd {
	m.fetching[q.key] = true
	sh, dir := m.sh, m.keptDir
	read := q.read
	if read == nil {
		read = func(out []byte) (*T, error) {
			d := new(T)
			return d, clean.Unmarshal(out, d)
		}
	}
	return func() tea.Msg {
		msg := fetchedMsg[T]{key: q.key, id: q.id}
		out, err := sh(q.fn, q.args...)
		if err != nil {
			msg.err = "Could not fetch " + q.what + " from " + q.from + ": " + whyOf(out, err)
			return msg
		}
		d, err := read([]byte(out))
		if err != nil {
			msg.err = q.from + "'s answer made no sense: " + err.Error()
			return msg
		}
		if q.keep {
			keep(dir, q.key, out)
		}
		msg.d = d
		return msg
	}
}

// land: false: from before what's shown, dropped
func land[T any, P details[T]](m *model, kept map[string]P, msg fetchedMsg[T]) bool {
	delete(m.fetching, msg.key)
	m.prefetched(msg.key)
	if f := fetchedOf(kept, msg.id); f != nil && m.outrun(msg.key, f) {
		return false
	}
	landed(kept, msg.id, P(msg.d), msg.err, m.now)
	return true
}

// rowDetails: a row's own, whichever kind. key "": none; f: as they are, nil:
// never asked for; fresh: how long they hold while shown
type rowDetails struct {
	key   string
	f     *fetched
	fresh time.Duration
	fetch func() tea.Cmd
}

func (m *model) detailsOf(r *board.Row) rowDetails {
	switch {
	case r == nil:
	case r.Issue != nil:
		id := r.Issue.ID
		return rowDetails{board.IssueKey(id), fetchedOf(m.issues, id), issueFresh, func() tea.Cmd { return m.fetchIssue(id) }}
	case r.Ticket != nil:
		id := r.Ticket.ID
		return rowDetails{board.TicketKey(id), fetchedOf(m.tickets, id), ticketFresh, func() tea.Cmd { return m.fetchTicket(id) }}
	case r.Head != nil && r.Head.Team:
	case r.Head != nil:
		return rowDetails{r.Key, fetchedOf(m.projects, r.Key), ticketFresh, func() tea.Cmd { return m.fetchProject(r.Key) }}
	default:
		if key := detailKey(r); key != "" {
			return rowDetails{key, fetchedOf(m.details, key), detailsFresh, func() tea.Cmd { return m.fetchPR(r) }}
		}
	}
	return rowDetails{}
}
