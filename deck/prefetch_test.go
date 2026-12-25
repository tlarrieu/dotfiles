package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"deck/board"
)

// One at a time; pruned once the queue changes, but not while GitHub can't
// be reached
func TestPrefetchRefs(t *testing.T) {
	m, s := demoModel(t)
	if m.prefetchRefs() != nil || m.pruneRefs() != nil {
		t.Fatal("prefetched in tests")
	}
	m.prefetch = true
	queue := m.reviewQueue()
	if len(queue) < 2 {
		t.Fatalf("the demo's review queue: %d", len(queue))
	}

	cmd := m.prefetchRefs()
	if cmd == nil || m.prefetchRefs() != nil {
		t.Fatal("not one fetch at a time")
	}
	drain(m, cmd)
	if m.refsBusy {
		t.Fatal("still busy once fetched")
	}
	for range queue[1:] {
		drain(m, m.prefetchRefs())
	}
	if got := s.calls("github_prefetch_pr "); len(got) != len(queue) || !strings.HasSuffix(got[0], " "+queue[0].Repo+" "+itoa(queue[0].Number)) {
		t.Fatalf("fetched %q", got)
	}
	if m.prefetchRefs() != nil {
		t.Fatal("fetched again before prefetchFresh")
	}
	m.now = m.now.Add(prefetchFresh + time.Second)
	if m.prefetchRefs() == nil {
		t.Fatal("not fetched again once stale")
	}
	m.refsBusy = false

	drain(m, m.pruneRefs())
	var keys []string
	for _, r := range queue {
		keys = append(keys, prName(r))
	}
	slices.Sort(keys)
	if got := s.calls("github_prune_pr_refs"); len(got) != 1 || got[0] != "github_prune_pr_refs "+strings.Join(keys, " ") {
		t.Fatalf("pruned %q, want the queue %q", got, keys)
	}
	if m.pruneRefs() != nil {
		t.Fatal("pruned again, the queue unchanged")
	}

	gone := queue[0]
	var rows []*board.Row
	for _, r := range m.rows {
		if r != gone {
			rows = append(rows, r)
		}
	}
	m.status.Stale = "timed out · retrying"
	m.rows = rows
	if m.pruneRefs() != nil {
		t.Fatal("pruned while GitHub can't be reached")
	}
	m.status.Stale = ""
	drain(m, m.pruneRefs())
	if got := s.calls("github_prune_pr_refs"); len(got) != 2 || strings.Contains(got[1], prName(gone)) {
		t.Fatalf("pruned %q", got)
	}
	if _, ok := m.refsAt[prName(gone)]; ok {
		t.Fatal("its fetch remembered, gone from the queue")
	}
}

func (s *stubs) calls(prefix string) []string {
	var out []string
	for _, c := range s.called {
		if strings.HasPrefix(c, prefix) {
			out = append(out, c)
		}
	}
	return out
}
