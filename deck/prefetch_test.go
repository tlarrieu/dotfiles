package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"deck/board"
)

// The review queue's merge refs: fetched one at a time, each once per
// prefetchFresh, none while neovim reviews; pruned to the queue once it
// changes, not while GitHub can't be reached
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
	fetched := func() []string {
		var calls []string
		for _, c := range s.called {
			if strings.HasPrefix(c, "github_prefetch_pr ") {
				calls = append(calls, c)
			}
		}
		return calls
	}

	m.reviewing = true
	if m.prefetchRefs() != nil {
		t.Fatal("prefetched while neovim reviews")
	}
	m.reviewing = false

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
	if got := fetched(); len(got) != len(queue) || !strings.HasSuffix(got[0], " "+queue[0].Repo+" "+itoa(queue[0].Number)) {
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

	pruned := func() []string {
		var calls []string
		for _, c := range s.called {
			if strings.HasPrefix(c, "github_prune_pr_refs") {
				calls = append(calls, c)
			}
		}
		return calls
	}
	drain(m, m.pruneRefs())
	var keys []string
	for _, r := range queue {
		keys = append(keys, refsKey(r))
	}
	slices.Sort(keys)
	if got := pruned(); len(got) != 1 || got[0] != "github_prune_pr_refs "+strings.Join(keys, " ") {
		t.Fatalf("pruned %q, want the queue %q", got, keys)
	}
	if m.pruneRefs() != nil {
		t.Fatal("pruned again, the queue unchanged")
	}

	// One leaves the queue (reviewed): pruned, its fetch forgotten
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
	if got := pruned(); len(got) != 2 || strings.Contains(got[1], refsKey(gone)) {
		t.Fatalf("pruned %q", got)
	}
	if _, ok := m.refsAt[refsKey(gone)]; ok {
		t.Fatal("its fetch remembered, gone from the queue")
	}
}
