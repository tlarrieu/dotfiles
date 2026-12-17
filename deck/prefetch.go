package main

import (
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// The detail pane's data fetched before it's shown, behind the list: each
// pull request's (its Checks and Discussion tabs), each ticket's (its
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

// The pull requests I'm asked to review, their merge refs fetched before r
// opens them (see github_prefetch_pr, lib/github.sh): neovim's :Review then
// opens at once, when the ref is at the head GitHub has (else fetches it
// again, see config/nvim/lua/review/). One fetch at a time, each pull
// request's every prefetchFresh at most (failed too: no merge ref, its
// conflicts unsolved, say), none while neovim reviews (its own fetch, on the
// same refs). So they don't pile up on the disk, those no longer in the
// queue are deleted (see pruneRefs), git's gc left to drop their objects

// reviewQueue: the pull requests I'm asked to review, their keys
// (<owner/repo>#<number>, see github_prune_pr_refs)
func (m *model) reviewQueue() []*board.Row {
	var rows []*board.Row
	for _, r := range m.rows {
		if r.Group == board.Review && prRow(r) {
			rows = append(rows, r)
		}
	}
	return rows
}

func refsKey(r *board.Row) string { return r.Repo + "#" + itoa(r.Number) }

// refsFetchedMsg: a merge ref's prefetch over, the next one may start
type refsFetchedMsg struct{}

// prefetchRefs: the next merge ref fetched (each second, see clockMsg)
func (m *model) prefetchRefs() tea.Cmd {
	if !m.prefetch || m.refsBusy || m.reviewing {
		return nil
	}
	for _, r := range m.reviewQueue() {
		key := refsKey(r)
		if at, ok := m.refsAt[key]; ok && m.now.Sub(at) < prefetchFresh {
			continue
		}
		if m.refsAt == nil {
			m.refsAt = map[string]time.Time{}
		}
		m.refsAt[key], m.refsBusy = m.now, true
		dir := r.Dir
		if dir != "" && !dirExists(dir) {
			dir = ""
		}
		sh, repo, number := m.sh, r.Repo, itoa(r.Number)
		return func() tea.Msg {
			_, _ = sh("github_prefetch_pr", dir, repo, number) // (failed: tried again later, r fetching it meanwhile)
			return refsFetchedMsg{}
		}
	}
	return nil
}

// pruneRefs: the merge refs of the pull requests no longer in the queue
// deleted, in every clone, once it changed (as GitHub told: not when it
// couldn't be reached, the queue as last known)
func (m *model) pruneRefs() tea.Cmd {
	if !m.prefetch || m.status.Stale != "" || m.status.Failed != "" || m.status.Unwatched != "" {
		return nil
	}
	var keys []string
	queued := map[string]bool{}
	for _, r := range m.reviewQueue() {
		keys = append(keys, refsKey(r))
		queued[refsKey(r)] = true
	}
	slices.Sort(keys)
	joined := strings.Join(keys, " ")
	if m.refsPruned != nil && *m.refsPruned == joined {
		return nil
	}
	m.refsPruned = &joined
	for key := range m.refsAt { // (back in the queue: fetched again)
		if !queued[key] {
			delete(m.refsAt, key)
		}
	}
	sh := m.sh
	return func() tea.Msg {
		_, _ = sh("github_prune_pr_refs", keys...)
		return nil
	}
}
