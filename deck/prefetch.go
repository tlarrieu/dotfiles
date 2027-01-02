package main

import (
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/files"
)

// Fetched behind the list, before the pane shows them: the view's rows
// first, a few at a time.

const prefetchAtOnce = 3

const prefetchFresh = 10 * time.Minute

// prefetchDetails: the next fetches, while fewer than prefetchAtOnce are
// under way.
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

// prefetchRow: never for a Sentry issue (its event is fetched as shown).
// Failed ones wait errRetry.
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
	case r.Head != nil:
		if r.Head.Team {
			return nil
		}
		key = r.Key
		if d := m.projects[key]; d != nil {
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
	if f != nil && (f.static || !f.old && (f.err != "" && m.now.Sub(f.tried) < errRetry || f.err == "" && m.now.Sub(f.at) < prefetchFresh)) {
		return nil
	}
	m.prefetching[key] = true
	if r.Ticket != nil {
		return m.fetchTicketNow(r.Ticket.ID)
	}
	if r.Head != nil {
		return m.fetchProjectNow(r.Key)
	}
	return m.fetchPR(r)
}

func (m *model) prefetched(key string) { delete(m.prefetching, key) }

// One fetch at a time; each pull request's at most every prefetchFresh,
// failed ones too. Those no longer in the queue are deleted, so refs don't
// pile up on disk; git's gc drops their objects.

// reviewQueue: the pull requests I'm asked to review, not those under a
// ticket.
func (m *model) reviewQueue() []*board.Row {
	var rows []*board.Row
	for _, r := range m.rows {
		if r.Group == board.Review && prRow(r) && !r.Child {
			rows = append(rows, r)
		}
	}
	return rows
}

func prName(r *board.Row) string { return r.Repo + "#" + itoa(r.Number) }

type refsFetchedMsg struct{}

func (m *model) prefetchRefs() tea.Cmd {
	if !m.prefetch || m.refsBusy {
		return nil
	}
	for _, r := range m.reviewQueue() {
		key := prName(r)
		if at, ok := m.refsAt[key]; ok && m.now.Sub(at) < prefetchFresh {
			continue
		}
		if m.refsAt == nil {
			m.refsAt = map[string]time.Time{}
		}
		m.refsAt[key], m.refsBusy = m.now, true
		dir := r.Dir
		if dir != "" && !files.DirExists(dir) {
			dir = ""
		}
		sh, repo, number := m.sh, r.Repo, itoa(r.Number)
		return func() tea.Msg {
			_, _ = sh("github_prefetch_pr", dir, repo, number) // failed: tried later; t fetches it meanwhile.
			return refsFetchedMsg{}
		}
	}
	return nil
}

// pruneRefs: not when GitHub can't be reached: the queue as last known.
func (m *model) pruneRefs() tea.Cmd {
	if !m.prefetch || m.status.Stale != "" || m.status.Failed != "" || m.status.Unwatched != "" {
		return nil
	}
	var keys []string
	for _, r := range m.reviewQueue() {
		keys = append(keys, prName(r))
	}
	slices.Sort(keys)
	joined := strings.Join(keys, " ")
	if m.refsPruned != nil && *m.refsPruned == joined {
		return nil
	}
	m.refsPruned = &joined
	for key := range m.refsAt {
		if !slices.Contains(keys, key) {
			delete(m.refsAt, key)
		}
	}
	sh := m.sh
	return func() tea.Msg {
		_, _ = sh("github_prune_pr_refs", keys...)
		return nil
	}
}
