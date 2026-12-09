package main

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// The detail pane's data fetched before it's shown, behind the list: each
// pull request's (its Checks, Discussion and Files tabs), each ticket's (its
// Ticket tab); the view's rows first, then the others', a few at a time.
// Shown, they're fetched again as they always were (see detailsFresh,
// ticketFresh), what was prefetched shown meanwhile

// prefetchAtOnce: how many fetches prefetchDetails has under way at most
const prefetchAtOnce = 3

// prefetchFresh: how old prefetched details get before fetched again
const prefetchFresh = 10 * time.Minute

// prefetchDetails: the next fetches, while fewer than prefetchAtOnce are
// under way (each second, see clockMsg)
func (m *model) prefetchDetails() tea.Cmd {
	if !m.prefetch || len(m.prefetching) >= prefetchAtOnce {
		return nil
	}
	if m.prefetching == nil {
		m.prefetching = map[string]bool{}
	}
	var cmds []tea.Cmd
	seen := map[string]bool{}
	for _, rows := range [][]*board.Row{m.visible, m.rows} {
		for _, r := range rows {
			if len(m.prefetching) >= prefetchAtOnce {
				return tea.Batch(cmds...)
			}
			if cmd := m.prefetchRow(r, seen); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
	}
	return tea.Batch(cmds...)
}

// prefetchRow: r's details fetched, when missing or older than
// prefetchFresh (failed: errRetry ago), not being fetched; a Sentry issue's
// never (its event: fetched as shown)
func (m *model) prefetchRow(r *board.Row, seen map[string]bool) tea.Cmd {
	var key string
	var f *fetched
	switch {
	case r.Issue != nil:
		return nil
	case r.Ticket != nil:
		key = board.TicketKey(r.Ticket.ID)
		if d := m.tickets[r.Ticket.ID]; d != nil {
			f = &d.fetched
		}
	default:
		if key = detailKey(r); key == "" {
			return nil
		}
		if d := m.details[key]; d != nil {
			f = &d.fetched
		}
	}
	if seen[key] || m.fetching[key] {
		return nil
	}
	seen[key] = true
	if f != nil && (f.static || f.err != "" && m.now.Sub(f.at) < errRetry || f.err == "" && m.now.Sub(f.at) < prefetchFresh) {
		return nil
	}
	m.prefetching[key] = true
	if r.Ticket != nil {
		return m.fetchTicketNow(r.Ticket.ID)
	}
	return m.fetchPR(r)
}

// prefetched: key's fetch over, one more prefetchDetails may start
func (m *model) prefetched(key string) { delete(m.prefetching, key) }
