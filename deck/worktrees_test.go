package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	lifecycle "deck/agents"
)

// ç: the worktrees' view over deck (the list beside it, under it), its
// slots by repository, each its state, its branch or commit, its size once
// measured; j k from row to row; an agent's slot neither recreated nor
// removed, a free one removed once asked; esc closing it
func TestPoolView(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	if press(m, "ç"); m.pool == nil {
		t.Fatal("not opened")
	}
	wt := func(n string) string { return "/home/ada/dev/api-agents/api-" + n }
	m.Update(poolMsg{
		{repo: "acme/api", root: "/home/ada/dev/api", SlotView: lifecycle.SlotView{N: 1, Worktree: wt("1"), State: "busy", Branch: "tl/inv-12"}},
		{repo: "acme/api", root: "/home/ada/dev/api", SlotView: lifecycle.SlotView{N: 2, Worktree: wt("2"), State: "idle", Commit: "c36432f"}},
		{repo: "acme/api", root: "/home/ada/dev/api", SlotView: lifecycle.SlotView{N: 3, Worktree: wt("3"), State: "missing"}},
	})
	m.Update(poolSizeMsg{wt("2"), 1_600_000_000})
	v := ansi.Strip(m.View())
	for _, want := range []string{"Agent worktrees", "acme/api", " 1  busy", "tl/inv-12", " 2  idle", "1.5G", "c36432f", " 3  missing", "Inbox"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q:\n%s", want, v)
		}
	}
	press(m, "x")
	if m.confirm != nil || !strings.Contains(m.note, "an agent's") {
		t.Errorf("a busy slot: asked to remove it (%q)", m.note)
	}
	press(m, "j", "x")
	if m.confirm == nil || !strings.Contains(m.confirm.title, "slot 2") {
		t.Fatalf("an idle slot: not asked (%q)", m.note)
	}
	press(m, "n")
	press(m, "j", "x")
	if m.confirm != nil {
		t.Error("a missing slot: asked to remove it")
	}
	press(m, "esc")
	if m.pool != nil {
		t.Error("esc: not closed")
	}
}

// An action carrying on, the view closed: told in the bar while it runs,
// waited for again once reopened, its end told closed too
func TestPoolActionClosed(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	press(m, "ç")
	m.Update(poolMsg{{repo: "acme/api", root: "/home/ada/dev/api", SlotView: lifecycle.SlotView{N: 2, Worktree: "/home/ada/dev/api-agents/api-2", State: "idle"}}})
	m.poolDoing = "Recreating api's slot 2" // (as r does, its work behind)
	press(m, "esc")
	m.note = ""
	if v := ansi.Strip(m.View()); m.pool != nil || !strings.Contains(v, "Recreating api's slot 2…") {
		t.Fatalf("closed: its action not told:\n%s", v)
	}
	press(m, "ç", "r")
	if m.confirm != nil || !strings.Contains(m.note, "wait for it") {
		t.Errorf("reopened: another one started (%q)", m.note)
	}
	press(m, "esc")
	m.Update(poolDoneMsg{note: "Recreated api's slot 2"})
	if m.poolDoing != "" || s.last(s.told) != "Recreated api's slot 2" {
		t.Errorf("over, closed: doing %q, told %q", m.poolDoing, s.last(s.told))
	}
}
