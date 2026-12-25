package main

import (
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"deck/board"
	"deck/transcript"
)

// The outside world, stubbed: scripts run, shell functions called (each
// answering from replies: output, or an error when it starts with "!"),
// trackers rerun
type stubs struct {
	ran, called, reran, focused, copied []string
	told, failed                        []string // the notifications (see told)
	diffs                               []string // the diffs fetched (github_pr_diff: as a row's shown, whatever its tab), apart from called
	noise                               []string // the repositories' noise asked for (github_noise, see noise.go), apart from called
	viewed                              []string // pull requests' files viewed, asked for, marked (github_viewed, github_mark_viewed: see viewed.go), apart from called
	replies                             map[string]string
	shown                               map[string]bool // pages a browser window shows
	exited                              chan error      // the scripts' end, as act tells it: closed
}

// lastOf: the last call to fn (its arguments too; "": none), whatever
// came after it (the details shown, fetched)
func (s *stubs) lastOf(fn string) string {
	for _, c := range slices.Backward(s.called) {
		if strings.HasPrefix(c, fn+" ") {
			return c
		}
	}
	return ""
}

func (s *stubs) last(list []string) string {
	if len(list) == 0 {
		return ""
	}
	return list[len(list)-1]
}

func demoModel(t *testing.T) (*model, *stubs) {
	t.Helper()
	m := newDemo("")
	s := &stubs{replies: map[string]string{}, shown: map[string]bool{}, exited: make(chan error)}
	close(s.exited)
	m.focus = func(url string) bool {
		s.focused = append(s.focused, url)
		return s.shown[url]
	}
	m.notify = func(failed bool, text string) {
		if failed {
			s.failed = append(s.failed, text)
		} else {
			s.told = append(s.told, text)
		}
	}
	m.clip = func(text string) error {
		s.copied = append(s.copied, text)
		return nil
	}
	m.act = func(env []string, name string, args ...string) (<-chan error, error) {
		s.ran = append(s.ran, strings.TrimSpace(strings.Join(env, " ")+" "+name+" "+strings.Join(args, " ")))
		return s.exited, nil
	}
	m.sh = func(fn string, args ...string) (string, error) {
		switch fn {
		case "github_pr_diff":
			s.diffs = append(s.diffs, fn+" "+strings.Join(args, " "))
		case "github_pr_head_oid": // (with each diff: see rowDiff.head)
		case "github_viewed", "github_mark_viewed":
			s.viewed = append(s.viewed, fn+" "+strings.Join(args, " "))
			if _, ok := s.replies[fn]; !ok && fn == "github_viewed" {
				return `{"id": "PR_1", "files": {}}`, nil
			}
		case "github_noise":
			s.noise = append(s.noise, fn+" "+strings.Join(args, " "))
			if _, ok := s.replies[fn]; !ok {
				return "[]", nil
			}
		default:
			s.called = append(s.called, fn+" "+strings.Join(args, " "))
		}
		out := s.replies[fn]
		if strings.HasPrefix(out, "!") {
			return strings.TrimPrefix(out, "!"), errors.New(strings.TrimPrefix(out, "!"))
		}
		return out, nil
	}
	m.refresh = func(trackers ...string) tea.Cmd {
		s.reran = append(s.reran, strings.Join(trackers, " "))
		return func() tea.Msg { return refreshedMsg{} }
	}
	m.login = func() error { return errors.New("no browser in tests") }
	m.Update(tea.WindowSizeMsg{Width: 170, Height: 36})
	return m, s
}

// drain runs cmd and what follows from it, as Bubble Tea would, skipping
// the animations (and what takes longer than a moment: the cursor's blink)
// showTab: the pane open on tab, what it shows fetched (as a key's, see
// Update)
func showTab(m *model, tab int) {
	m.setTab(tab)
	drain(m, tea.Batch(m.pollTranscript(), m.fetchDetails()))
}

func drain(m *model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-ch:
	case <-time.After(100 * time.Millisecond):
		return
	}
	switch msg := msg.(type) {
	case nil, spinner.TickMsg:
	case tea.BatchMsg:
		for _, c := range msg {
			drain(m, c)
		}
	default:
		if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice && v.Type().Elem() == reflect.TypeOf(tea.Cmd(nil)) { // (tea.Sequence's)
			for i := range v.Len() {
				drain(m, v.Index(i).Interface().(tea.Cmd))
			}
			return
		}
		_, next := m.Update(msg)
		drain(m, next)
	}
}

// picked: the label of the picker's item under the cursor ("": none)
func picked(m *model) string {
	if p := m.picker; p != nil {
		if shown := p.shown(); p.sel < len(shown) {
			return p.items[shown[p.sel]].label
		}
	}
	return ""
}

// pickable: the labels of the picker's items
func pickable(m *model) []string {
	var out []string
	if m.picker != nil {
		for _, it := range m.picker.items {
			out = append(out, it.label)
		}
	}
	return out
}

func press(m *model, keys ...string) {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "alt+enter": // (a line break in a prompt)
			msg = tea.KeyMsg{Type: tea.KeyEnter, Alt: true}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "backspace":
			msg = tea.KeyMsg{Type: tea.KeyBackspace}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "pgdown":
			msg = tea.KeyMsg{Type: tea.KeyPgDown}
		case "pgup":
			msg = tea.KeyMsg{Type: tea.KeyPgUp}
		case "home":
			msg = tea.KeyMsg{Type: tea.KeyHome}
		case "end":
			msg = tea.KeyMsg{Type: tea.KeyEnd}
		case "left":
			msg = tea.KeyMsg{Type: tea.KeyLeft}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "ctrl+n":
			msg = tea.KeyMsg{Type: tea.KeyCtrlN}
		case "ctrl+p":
			msg = tea.KeyMsg{Type: tea.KeyCtrlP}
		case "ctrl+tab": // (as kitty sends it in deck: alt+tab)
			msg = tea.KeyMsg{Type: tea.KeyTab, Alt: true}
		case "ctrl+shift+tab":
			msg = tea.KeyMsg{Type: tea.KeyShiftTab, Alt: true}
		case "ctrl+f":
			msg = tea.KeyMsg{Type: tea.KeyCtrlF}
		case "ctrl+k":
			msg = tea.KeyMsg{Type: tea.KeyCtrlK}
		case "ctrl+s":
			msg = tea.KeyMsg{Type: tea.KeyCtrlS}
		case "ctrl+t":
			msg = tea.KeyMsg{Type: tea.KeyCtrlT}
		case "ctrl+c":
			msg = tea.KeyMsg{Type: tea.KeyCtrlC}
		case "ctrl+z":
			msg = tea.KeyMsg{Type: tea.KeyCtrlZ}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		_, cmd := m.Update(msg)
		drain(m, cmd)
	}
}

func typed(m *model, text string) {
	for _, r := range text {
		press(m, string(r))
	}
}

// pick selects the row with this label
func pick(t *testing.T, m *model, label string) {
	t.Helper()
	for i, r := range m.visible {
		if r.Label() == label {
			m.cursor = i
			return
		}
	}
	t.Fatalf("no row %s", label)
}

// pickKey selects the row with this key, returning where it is
func pickKey(t *testing.T, m *model, key string) int {
	t.Helper()
	for i, r := range m.visible {
		if r.Key == key {
			m.cursor = i
			return i
		}
	}
	t.Fatalf("no row %s", key)
	return 0
}

func TestFlow(t *testing.T) {
	m, s := demoModel(t)

	pickKey(t, m, "pr:acme/api#4127")
	// #4127, details: its Checks, one failing (landed on its agent's)
	showTab(m, tabMain)
	if !strings.Contains(m.View(), "spec/models/invoice_spec.rb:88") {
		t.Fatal("checks not shown")
	}
	press(m, "ctrl+f")
	typed(m, "review")
	press(m, "enter")
	if got := len(m.visible); got != 3 {
		t.Fatalf("filter 'review' kept %d rows", got)
	}
	press(m, "esc", "esc")
	staged := 0 // (the projects' view's rows apart)
	for _, r := range m.rows {
		if r.Group != board.Projects {
			staged++
		}
	}
	if len(m.visible) != staged {
		t.Fatal("filter not cleared")
	}

	pickKey(t, m, "agent:1")
	press(m, "j", "t") // local work: not checked out on this machine
	press(m, "j", "f") // #4127: fix
	want := []string{"agent-pr --send fix acme/api 4127"}
	if strings.Join(s.ran, "|") != strings.Join(want, "|") {
		t.Fatalf("ran %q, want %q", s.ran, want)
	}

	for _, size := range [][2]int{{80, 20}, {119, 30}, {200, 50}, {30, 5}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		_ = m.View()
		press(m, "tab") // (full)
		_ = m.View()
		press(m, "tab")
	}
}

// A reload keeps the cursor on its row, and flags the rows that changed
func TestReload(t *testing.T) {
	m, _ := demoModel(t)
	key := "local:1"
	pickKey(t, m, key)
	rows, _ := demoRows(time.Now())
	var kept []*board.Row
	var ci, same *board.Row
	for _, r := range rows {
		switch r.Key {
		case "agent:1": // a row above it goes
			continue
		case "pr:acme/api#4133": // its CI passes
			r.CI, ci = "SUCCESS", r
		case "pr:acme/web#981":
			same = r
		}
		kept = append(kept, r)
	}
	m.Update(boardMsg{rows: kept})
	if m.selected().Key != key {
		t.Fatalf("cursor moved to %s", m.selected().Key)
	}
	if !m.now.Before(m.flash[ci.Key]) || m.now.Before(m.flash[same.Key]) {
		t.Fatal("changed row not flagged")
	}
}

// pressMerge: s on the row, then its picker's merge step picked (to join
// the queue, to leave it, its page's merge box); no picker: nothing more
func pressMerge(m *model) { pressStatus(m, "queue", "dequeue", "page") }

// pressStatus: s on the row, then the first of its picker's items valued
// one of values picked (enter); no picker, no such item: nothing more
func pressStatus(m *model, values ...string) {
	press(m, "s")
	if m.picker == nil {
		return
	}
	for i, it := range m.picker.items {
		if slices.Contains(values, it.value) {
			m.picker.sel = i
			press(m, "enter")
			return
		}
	}
}

func TestMergeQueue(t *testing.T) {
	m, s := demoModel(t)
	s.replies["queue_concerns"] = "Its CI fails\n1 review thread unresolved"
	s.replies["toggle_queue"] = "In the merge queue, position 3 (queued)"
	pick(t, m, "#4127")

	pressMerge(m)
	if m.confirm == nil || !strings.Contains(m.View(), "Its CI fails") {
		t.Fatal("concerns not asked about")
	}
	if want := "queue_concerns FAILURE APPROVED CHECKS_FAILING 1 2 acme/api 4127 yes"; s.called[0] != want {
		t.Fatalf("called %q, want %q", s.called[0], want)
	}
	press(m, "enter") // answers nothing
	if m.confirm == nil {
		t.Fatal("Enter answered")
	}
	press(m, "n")
	if m.confirm != nil || strings.Contains(strings.Join(s.called, "|"), "toggle_queue") {
		t.Fatal("n queued it")
	}

	pressMerge(m)
	press(m, "y")
	if s.last(s.called) != "toggle_queue acme/api 4127 out" || s.last(s.reran) != "merge-queue --pr acme/api#4127" {
		t.Fatalf("not queued: %q, reran %q", s.called, s.reran)
	}
	if !strings.Contains(s.last(s.told), "Merge when ready: acme/api#4127. In the merge queue, position 3") || strings.Contains(m.View(), "Merge when ready:") {
		t.Fatal("result not told")
	}

	// Leaving it: no question
	pick(t, m, "#4102")
	pressMerge(m)
	if m.confirm != nil || s.last(s.called) != "toggle_queue acme/api 4102 in" {
		t.Fatalf("dequeue: %q", s.last(s.called))
	}

	// Not ready: its page, at the merge box
	pick(t, m, "#4133")
	pressMerge(m)
	if s.last(s.ran) != "browser-kiosk https://github.com/acme/api/pull/4133#issue-comment-box" {
		t.Fatalf("ran %q", s.last(s.ran))
	}
	// A window on it already: that one, as o does
	s.shown["https://github.com/acme/api/pull/4133"] = true
	ran := len(s.ran)
	pressMerge(m)
	if len(s.ran) != ran || s.last(s.focused) != "https://github.com/acme/api/pull/4133" {
		t.Fatalf("ran %q, focused %q", s.ran[ran:], s.focused)
	}
	delete(s.shown, "https://github.com/acme/api/pull/4133")

	// Its checks failing: not queued blind, said, in red
	s.replies["queue_concerns"] = "!timed out"
	pick(t, m, "#4127")
	n := len(s.called)
	pressMerge(m)
	if len(s.failed) == 0 || !strings.Contains(s.last(s.failed), "timed out") || m.confirm != nil || strings.Contains(strings.Join(s.called[n:], "|"), "toggle_queue") {
		t.Fatalf("its checks failing: queued, or not told: %q %q", s.last(s.failed), s.called[n:])
	}

	// GitHub refuses: said, in red
	s.replies["queue_concerns"] = ""
	s.replies["toggle_queue"] = "!not mergeable"
	pick(t, m, "#4127")
	pressMerge(m)
	if len(s.failed) == 0 || !strings.Contains(s.last(s.failed), "not mergeable") || len(m.syncing) != 0 {
		t.Fatalf("failure not told, or its row still marked: %q %v", s.last(s.failed), m.syncing)
	}
}

// Queued (or dequeued): only it refreshed, at once even while a refresh is
// under way, the loading bar over its CI and review until it is, no
// refresh told
func TestMergeQueueSyncsItsRow(t *testing.T) {
	m, s := demoModel(t)
	s.replies["queue_concerns"] = ""
	done := make(chan struct{})
	m.refresh = func(trackers ...string) tea.Cmd {
		s.reran = append(s.reran, strings.Join(trackers, " "))
		return func() tea.Msg { <-done; return refreshedMsg{} }
	}
	pick(t, m, "#4102")
	r := m.selected()
	line := func() string { return rowShown(m, r.Key) } // its row, as shown
	idle := line()
	pressMerge(m)
	if s.last(s.reran) != "merge-queue --pr acme/api#4102" || m.syncing[r.Key] != 1 {
		t.Fatalf("reran %q, syncing %v", s.reran, m.syncing)
	}
	if row := line(); row == idle || !strings.Contains(row, m.spin.View()) {
		t.Fatalf("no loading bar on its row: %q", row)
	}
	frame := strings.Split(ansi.Strip(m.View()), "\n")
	if status := frame[len(frame)-1]; m.refreshing || strings.Contains(status, gTickEmpty) || strings.Contains(status, gTick) ||
		strings.Contains(status, "merge queue…") {
		t.Fatal("told in the status line")
	}
	pressMerge(m) // under way: not again
	if n := strings.Count(strings.Join(s.called, "|"), "toggle_queue"); n != 1 || !strings.Contains(m.note, "still under way") {
		t.Fatalf("toggled %d times, note %q", n, m.note)
	}
	m.Update(syncedMsg{key: r.Key})
	if len(m.syncing) != 0 || line() != idle {
		t.Fatal("still marked once refreshed")
	}

	// During a refresh: at once, not after it
	press(m, "r")
	pressMerge(m)
	if s.last(s.reran) != "merge-queue --pr acme/api#4102" || m.syncing[r.Key] != 1 {
		t.Fatalf("reran %q, syncing %v", s.reran, m.syncing)
	}
	close(done)
	m.Update(refreshedMsg{}) // the refresh's end: not its
	if m.syncing[r.Key] == 0 {
		t.Fatal("unmarked before its refresh ended")
	}
	m.Update(syncedMsg{key: r.Key})
	if len(m.syncing) != 0 {
		t.Fatal("still marked once refreshed")
	}
}

// A ticket saved: done once saved (its row unmarked, its edit on it), the
// trackers catching up unseen; saved twice before either is listed: both
// edits on its row, until the last of their reruns ends
func TestTicketEditsHeldUntilListed(t *testing.T) {
	m, _ := demoModel(t)
	r := m.rows[0]
	m.hold(r.Key) // as workOn does
	m.hold(r.Key)
	m.Update(doneMsg{rerun: []string{"linear-issues"}, key: r.Key, edit: func(r *board.Row) { r.Title = "one" }})
	m.Update(doneMsg{rerun: []string{"linear-issues"}, key: r.Key, edit: func(r *board.Row) { r.Author = "two" }})
	if len(m.syncing) != 0 || m.editing[r.Key] != 2 || m.refreshing {
		t.Fatalf("syncing %v, editing %v, refreshing %v", m.syncing, m.editing, m.refreshing)
	}
	m.Update(syncedMsg{key: r.Key, edit: true})
	fresh := *r
	fresh.Title, fresh.Author = "listed", ""
	m.setRows([]*board.Row{&fresh}, m.status, false)
	if fresh.Title != "one" || fresh.Author != "two" {
		t.Fatalf("edits lost before the last rerun ended: %q %q", fresh.Title, fresh.Author)
	}
	m.Update(syncedMsg{key: r.Key, edit: true})
	again := fresh
	again.Title, again.Author = "listed", ""
	m.setRows([]*board.Row{&again}, m.status, false)
	if again.Title != "listed" || len(m.editing) != 0 {
		t.Fatalf("edit kept once listed: %q, editing %v", again.Title, m.editing)
	}
}

func TestPromptNewAgent(t *testing.T) {
	m, s := demoModel(t)
	s.replies["pr_spawning_now"] = "!no"
	s.replies["harness_do"] = "approve\tApprove a pull request\nopen\tMark a draft ready"
	pick(t, m, "#4133")

	press(m, "i")
	if m.ask == nil || len(m.ask.skills) != 2 || !strings.Contains(m.View(), "agent on acme/api#4133") {
		t.Fatal("no prompt, or no skills")
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, gAgents+"  a prompt, or /skill") || strings.Contains(v, "❯ a prompt") {
		t.Errorf("not the agents' glyph before the prompt:\n%s", v)
	}
	if ansi.Strip(m.ask.lead) != "agent on " || m.ask.heading != "acme/api#4133" { // (its lead dimmed, what it's for bold)
		t.Errorf("heading: %q %q", m.ask.lead, m.ask.heading)
	}
	typed(m, "/ap")
	press(m, "enter") // (picked and sent)
	if want := "agent-pr --prompt /approve fix acme/api 4133"; s.last(s.ran) != want {
		t.Fatalf("ran %q, want %q", s.last(s.ran), want)
	}

	// Local work, not checked out here: in its repository
	s.replies["git"] = "/c/web/.git"
	pick(t, m, "web")
	press(m, "i")
	typed(m, "tidy up")
	press(m, "enter")
	if want := "AGENT_DIR=/c/web agent-spawn tidy up"; s.last(s.ran) != want {
		t.Fatalf("ran %q, want %q", s.last(s.ran), want)
	}
}

// Esc backs out of things, never out of the app
func TestEscStays(t *testing.T) {
	m, _ := demoModel(t)
	for i := 0; i < 3; i++ {
		if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc}); cmd != nil {
			if _, quit := cmd().(tea.QuitMsg); quit {
				t.Fatal("esc quit")
			}
		}
	}
}

// j walks the rows in the order they show, section by section (each's
// kinds in their order, see listRank)
func TestWalkInShownOrder(t *testing.T) {
	m, _ := demoModel(t)
	var ranks [][2]int
	for i := range m.visible {
		m.cursor = i
		ranks = append(ranks, listRank(m.selected()))
	}
	for i := 1; i < len(ranks); i++ {
		if a, b := ranks[i-1], ranks[i]; b[0] < a[0] || b[0] == a[0] && b[1] < a[1] {
			t.Fatalf("sections out of order: %v", ranks)
		}
	}
}

// Every line of a frame fits the window, however narrow
func TestFrameFits(t *testing.T) {
	m, _ := demoModel(t)
	for _, width := range []int{30, 60, 90, 170} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 20})
		for i, line := range strings.Split(m.View(), "\n") {
			if w(line) > width {
				t.Fatalf("width %d: line %d is %d wide", width, i, w(line))
			}
		}
	}
}

// The Agent tab of an agent just started, its transcript not written yet:
// nothing said yet (not an error), checked as often; shown once written. One
// read, gone since: an error
func TestAgentTabTranscriptNotYetWritten(t *testing.T) {
	m, _ := demoModel(t)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	m.logs = map[string]*agentLog{}
	m.where = func(string) (string, string) { return path, "claude" }
	m.Update(tea.WindowSizeMsg{Width: 170, Height: 20})
	pick(t, m, "api")
	press(m, "tab")
	if v := m.View(); strings.Contains(v, "no such file") || !strings.Contains(v, "Nothing said yet") {
		t.Fatalf("not yet written, told as:\n%s", v)
	}
	_, cmd := m.Update(pollMsg{})
	if cmd == nil {
		t.Fatal("no check due")
	} else if msg := cmd().(transcriptMsg); msg.size != -1 || msg.err != "" {
		t.Fatalf("still missing, not as unchanged: %+v", msg)
	} else if next := m.gotTranscript(msg); next == nil {
		t.Fatal("no next check")
	}

	if err := os.WriteFile(path, []byte(`{"type":"assistant","message":{"content":[{"type":"text","text":"hello there"}]}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, cmd = m.Update(pollMsg{})
	m.Update(cmd())
	if !strings.Contains(m.View(), "hello there") {
		t.Fatal("written since, not shown")
	}

	os.Remove(path)
	_, cmd = m.Update(pollMsg{})
	m.Update(cmd())
	if !strings.Contains(m.View(), "no such file") {
		t.Fatal("read, then gone: not told")
	}
}

// The Agent tab: the transcript of the agent on the row, at its end, read
// again as it grows
func TestAgentTab(t *testing.T) {
	m, _ := demoModel(t)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	say := func(text string) {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		fmt.Fprintf(f, `{"type":"assistant","message":{"content":[{"type":"text","text":%q}]}}`+"\n", text)
	}
	for i := 0; i < 40; i++ {
		say(fmt.Sprintf("line %d", i))
	}
	m.logs = map[string]*agentLog{}
	m.where = func(string) (string, string) { return path, "claude" }
	m.Update(tea.WindowSizeMsg{Width: 170, Height: 20})
	pick(t, m, "api")
	press(m, "tab") // the Agent tab, read at once
	if v := m.View(); !strings.Contains(v, "line 39") || strings.Contains(v, "line 0 ") {
		t.Fatal("not at its end")
	}
	// The next check, due: the file unchanged, not read again
	_, cmd := m.Update(pollMsg{})
	if cmd == nil {
		t.Fatal("no check due")
	} else if msg := cmd().(transcriptMsg); msg.size != -1 {
		t.Fatal("unchanged, read again")
	} else {
		m.Update(msg)
	}

	time.Sleep(10 * time.Millisecond)
	say("the newest")
	_, cmd = m.Update(pollMsg{})
	if msg, ok := cmd().(transcriptMsg); !ok || !msg.appended || len(msg.entries) != 1 {
		t.Fatalf("not what was appended alone: %+v", msg)
	} else {
		m.Update(msg)
	}
	if !strings.Contains(m.View(), "the newest") || len(m.logs[m.selected().Session].entries) != 41 {
		t.Fatal("growth not shown, or the entries before it lost")
	}
	m.selected().Agent = "attention"

	for i := 0; i < 50; i++ {
		press(m, "pgup")
	}
	if v := m.View(); !strings.Contains(v, "line 0") || strings.Contains(v, "the newest") {
		t.Fatalf("pgup: not back to its start, scroll %d:\n%s", m.scroll, v)
	}

	// A pull request I review without one: no Agent tab, its Overview tab
	// first; back on the row with one, its Agent tab again
	pick(t, m, "#4120")
	_, cmd = m.Update(pollMsg{})
	drain(m, cmd)
	if v := m.View(); m.shownTab() != tabMain || strings.Contains(v, "line 39") || strings.Contains(v, " Agent ") {
		t.Fatalf("an Agent tab on a row without an agent:\n%s", v)
	}
	press(m, "ctrl+shift+tab") // no Agent tab: the last, Code
	if m.shownTab() != tabDiff {
		t.Fatalf("ctrl+shift+tab: tab %d, want Code", m.shownTab())
	}
	pick(t, m, "api")
	if m.shownTab() != tabAgent || !strings.Contains(m.View(), "line 39") {
		t.Fatal("Agent tab not back on a row with an agent")
	}
	// No pull request, no agent: no tab at all (no Checks, no Discussion)
	pick(t, m, "web")
	m.selected().Session = ""
	if v := ansi.Strip(m.View()); !strings.Contains(v, "No pull request") || strings.Contains(v, "Checks") ||
		strings.Contains(v, "Discussion") {
		t.Fatalf("a pull request's tabs on a row without one:\n%s", v)
	}
	press(m, "ctrl+tab") // (none to step to)
	if m.shownTab() != -1 {
		t.Errorf("ctrl+tab: tab %d, want none", m.shownTab())
	}
}

// g? shows the keys, in place of the list; ?, esc go back; q quits
func TestHelp(t *testing.T) {
	m, s := demoModel(t)
	press(m, "g", "?")
	if cmd := m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")}); cmd == nil {
		t.Error("q on the help page: not quitting")
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("q on the help page: not quitting")
	}
	press(m, "esc")
	for _, back := range []string{"?", "esc"} {
		press(m, "g", "?")
		if !m.help || !strings.Contains(m.View(), "Actions") {
			t.Fatal("no help page")
		}
		press(m, "f") // keys do nothing there
		press(m, back)
		if m.help {
			t.Fatalf("%s: still on the help page", back)
		}
	}
	if len(s.ran) > 0 {
		t.Fatalf("ran %q from the help page", s.ran)
	}
	for _, width := range []int{30, 80, 170} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
		press(m, "g", "?")
		for i, line := range strings.Split(m.View(), "\n") {
			if w(line) > width {
				t.Fatalf("width %d: help line %d is %d wide", width, i, w(line))
			}
		}
		press(m, "g", "?")
	}
}

// x closes the row's agent, once confirmed
func TestStopAgent(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "#4127") // its agent at work
	press(m, "x")
	if m.confirm == nil || !strings.Contains(m.View(), "It's at work") {
		t.Fatal("not asked")
	}
	press(m, "enter", "esc") // Enter answers nothing, esc cancels
	if m.confirm != nil || len(s.called) > 0 {
		t.Fatalf("closed it unasked: %q", s.called)
	}
	press(m, "x", "y")
	if s.last(s.called) != "agent_stop 2" || m.note != "" || len(s.told) > 0 { // (its row tells)
		t.Fatalf("called %q, told %q %q", s.called, m.note, s.told)
	}

	s.replies["agent_stop"] = "!gone"
	press(m, "x", "y")
	if len(s.failed) == 0 {
		t.Fatal("a gone agent not told")
	}

	pick(t, m, "web") // no agent
	press(m, "x")
	if m.confirm != nil || m.note != "No agent there" {
		t.Fatal("asked to close no agent")
	}
}

// ctrl+tab, ctrl+shift+tab step the details' tabs (hidden, a narrow
// window's list alone: nothing, the row kept; h, l: nothing either);
// ctrl+n, ctrl+p: the next row, the previous one, full screen too;
// pgdn/pgup scroll them half their height
func TestCtrlNavigation(t *testing.T) {
	m, _ := demoModel(t)
	ctrl := func(k tea.KeyType) { _, cmd := m.Update(tea.KeyMsg{Type: k}); drain(m, cmd) }
	m.Update(tea.WindowSizeMsg{Width: splitMin - 1, Height: 30})
	tab := m.shownTab()
	press(m, "ctrl+tab", "ctrl+tab")
	if m.cursor != 0 || m.full() || m.shownTab() != tab {
		t.Fatalf("ctrl+tab, hidden: cursor %d, full %v, tab %d", m.cursor, m.full(), m.shownTab())
	}
	m.width = 0
	pickKey(t, m, "pr:acme/api#4127")
	// (its details beside the list)
	tab = m.shownTab()
	press(m, "h", "l", "left", "right")
	if m.shownTab() != tab {
		t.Fatalf("h, l: tab %d, was %d", m.shownTab(), tab)
	}
	press(m, "ctrl+tab")
	if m.shownTab() == tab {
		t.Fatal("ctrl+tab: the same tab")
	}
	press(m, "ctrl+shift+tab")
	if m.shownTab() != tab {
		t.Fatalf("ctrl+shift+tab: tab %d, want %d", m.shownTab(), tab)
	}
	row := m.cursor
	ctrl(tea.KeyCtrlN)
	ctrl(tea.KeyCtrlN)
	ctrl(tea.KeyCtrlP)
	if m.cursor != row+1 || m.scroll != 0 {
		t.Fatalf("ctrl+n, ctrl+p: row %d (was %d), scrolled %d", m.cursor, row, m.scroll)
	}
	m.cursor = row
	press(m, "tab")
	ctrl(tea.KeyCtrlN)
	ctrl(tea.KeyCtrlN)
	ctrl(tea.KeyCtrlP)
	if m.cursor != row+1 || !m.full() {
		t.Fatalf("full screen, ctrl+n, ctrl+p: row %d (was %d), full %v", m.cursor, row, m.full())
	}
	press(m, "tab")
	press(m, "tab")
	at := pickKey(t, m, "pr:acme/api#4127") // an agent on it, its Agent tab first
	press(m, "tab")
	showTab(m, tabMain) // Checks: from the top
	half := m.listHeight() / 2
	press(m, "pgdown", "pgdown", "pgup")
	if m.scroll != half || m.cursor != at {
		t.Fatalf("pgdown, pgdown, pgup: scroll %d (want %d), cursor %d", m.scroll, half, m.cursor)
	}
	showTab(m, tabAgent) // Agent: from its end
	press(m, "pgup")
	if m.scroll != half {
		t.Fatalf("agent tab scroll %d", m.scroll)
	}
}

// S: a new agent in the current project, whatever the row
func TestPromptProject(t *testing.T) {
	m, s := demoModel(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	press(m, "I")
	if m.ask != nil || !m.noteFailed {
		t.Fatal("prompted with no current project")
	}
	project := filepath.Join(home, "dev", "api")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(home, ".project"), []byte("~/dev/api\n"), 0o644)
	pick(t, m, "#4120") // someone else's: no matter
	press(m, "I")
	if m.ask == nil || !strings.Contains(m.View(), "agent in api") {
		t.Fatal("no prompt")
	}
	if want := "harness_do claude skills " + project; s.last(s.called) != want {
		t.Fatalf("skills from %q, want %q", s.last(s.called), want)
	}
	typed(m, "tidy the specs")
	press(m, "enter")
	if s.last(s.ran) != "agent-spawn tidy the specs" {
		t.Fatalf("ran %q", s.ran)
	}
}

// ctrl+v pastes the clipboard in the prompt (its read comes back as a
// message of the input's own, handed back to it). The clipboard: a fake
// xclip (and xsel, wl-paste), first in PATH, the real one left alone
func TestPasteClipboard(t *testing.T) {
	bin := t.TempDir()
	for _, tool := range []string{"xclip", "xsel", "wl-paste"} {
		script := "#!/bin/sh\nprintf 'from the clipboard'\n"
		if err := os.WriteFile(filepath.Join(bin, tool), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	m, s := demoModel(t)
	s.replies["pr_spawning_now"] = "!no"
	pick(t, m, "#4133")
	press(m, "i")
	typed(m, "see ")
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlV})
	drain(m, cmd)
	if got := m.ask.input.Value(); got != "see from the clipboard" {
		t.Fatalf("prompt %q", got)
	}
}

// The prompt: a line, growing with line breaks pasted, or typed with
// shift+enter (alt+enter, as kitty sends it in deck); Enter sends it all
func TestMultilinePrompt(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "api") // the agent's row: its prompt goes to agent_prompt
	press(m, "i")
	if m.ask.input.Height() != 1 {
		t.Fatalf("height %d, want 1", m.ask.input.Height())
	}
	// Typed, then a line break: the line typed stays in sight
	typed(m, "typed")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	if v := m.View(); !strings.Contains(v, gAgents+"  typed") {
		t.Fatalf("the first line scrolled out:\n%s", v)
	}
	m.ask.input.SetValue("")
	m.ask.fit()
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("first\nsecond"), Paste: true})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	typed(m, "third")
	if got := m.ask.input.Value(); got != "first\nsecond\nthird" {
		t.Fatalf("prompt %q", got)
	}
	if m.ask.input.Height() != 3 {
		t.Fatalf("height %d, want 3", m.ask.input.Height())
	}
	// Every line in sight, the first too (a line break typed at one line
	// tall once scrolled it out)
	if v := m.View(); !strings.Contains(v, "first") || !strings.Contains(v, "third") {
		t.Fatalf("a line out of sight:\n%s", v)
	}
	if len(m.ask.shown()) != 0 {
		t.Fatal("skills listed for a prompt")
	}
	press(m, "enter")
	if s.last(s.called) != "agent_prompt 1 first\nsecond\nthird" {
		t.Fatalf("sent %q", s.last(s.called))
	}
}

// f (or s) on a row with no agent: an egg in its place, until one's up on
// it, spawnShown at most
func TestSpawnPlaceholder(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "#4133")
	r := m.selected()
	if r.Session != "" || strings.Contains(rowShown(m, r.Key), gAgentSpawning) {
		t.Fatal("not the row expected")
	}
	press(m, "f")
	if !strings.Contains(rowShown(m, r.Key), gAgentSpawning) {
		t.Fatal("no egg")
	}
	// Up: its face instead
	rows, _ := demoRows(time.Now())
	for _, row := range rows {
		if row.Key == r.Key {
			row.Agent, row.Session = "running", "9"
		}
	}
	m.Update(boardMsg{rows: rows})
	if strings.Contains(rowShown(m, r.Key), gAgentSpawning) {
		t.Fatal("egg kept with its agent up")
	}
	// Never up: gone in time
	rows, _ = demoRows(time.Now())
	m.Update(boardMsg{rows: rows})
	pick(t, m, "#4133")
	press(m, "f")
	m.now = m.now.Add(spawnShown + time.Second)
	if strings.Contains(rowShown(m, r.Key), gAgentSpawning) {
		t.Fatal("egg kept past spawnShown")
	}
}

// f on a row: its Agent tab at once, switched to, its agent starting
// told (on its card, see TestSpawnPrompt); up, its transcript there, the
// tab kept; moved away and back, on it still
func TestSpawnAgentTab(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "#4133")
	r := m.selected()
	if m.agentTabShown(r) {
		t.Fatal("an Agent tab before")
	}
	press(m, "f")
	if m.shownTab() != tabAgent || !strings.Contains(ansi.Strip(m.View()), starting) {
		t.Fatalf("not on its Agent tab, starting: tab %d\n%s", m.shownTab(), ansi.Strip(m.View()))
	}
	press(m, "j", "k")
	if m.selected().Key != r.Key || m.shownTab() != tabAgent {
		t.Errorf("back on it: tab %d", m.shownTab())
	}
	rows, _ := demoRows(time.Now())
	for _, row := range rows {
		if row.Key == r.Key {
			row.Agent, row.Session = "running", "9"
		}
	}
	m.Update(boardMsg{rows: rows})
	if m.shownTab() != tabAgent || strings.Contains(ansi.Strip(m.View()), starting) {
		t.Errorf("up: tab %d\n%s", m.shownTab(), ansi.Strip(m.View()))
	}
}

// Its agent starting: its first prompt, as a turn to come: mine (s:
// --prompt), else agent-pr's, its mark's (none yet: what it's for); on
// its card, its agent starting told on it, as Thinking
func TestSpawnPrompt(t *testing.T) {
	m, _ := demoModel(t)
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	glowFrom, glowTo = "#000000", "#6496c8"
	t.Cleanup(func() { glowFrom, glowTo = "", "" })
	pick(t, m, "#4133")
	r := m.selected()
	press(m, "f")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "╰─ "+starting+" ─") || !strings.Contains(v, "Its prompt to fix it on its way") ||
		!m.glowing() || m.agentBusy() {
		t.Fatalf("a prompt not known yet, glowing:\n%s", v)
	}
	dir := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "agents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mark := filepath.Join(dir, ".spawning."+strings.Replace(r.Repo, "/", ":", 1)+"#"+itoa(r.Number))
	if err := os.WriteFile(mark, []byte("Fix the failing checks\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "╰─ "+starting+" ─") || !strings.Contains(v, gPrompt+" Fix the failing checks") ||
		strings.Contains(v, "on its way") || !m.glowing() {
		t.Fatalf("agent-pr's prompt not shown, glowing:\n%s", v)
	}
	m.spawnFor(r, "my own task")
	if v := ansi.Strip(m.View()); !strings.Contains(v, gPrompt+" my own task") {
		t.Errorf("mine not shown:\n%s", v)
	}
}

// A row's title in its agent's color, as its face; an idle agent's plain
func TestTitleInAgentColor(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	m, _ := demoModel(t)
	c := m.measure()
	seen := 0
	for _, r := range m.visible {
		if r.Faded || r.Italic || r.Main || r.Child || len(r.Title) < 8 {
			continue
		}
		line, start := m.row(r, c, 160, false), r.Title[:8]
		switch f, ok := agentFaces[r.Agent]; {
		case ok && r.Agent != "idle":
			if want := f.style.Render(start); !strings.Contains(line, strings.TrimSuffix(want, "\x1b[0m")) {
				t.Errorf("%s: title not in its agent's %s color: %q", r.Label(), r.Agent, line)
			}
			seen++
		case !strings.Contains(line, " "+start) && !strings.Contains(line, "\x1b[0m"+start): // after its size, unstyled
			t.Errorf("%s: title styled: %q", r.Label(), line)
		}
	}
	if seen == 0 {
		t.Fatal("no row with an agent in the demo")
	}
}

// Tools run one after another, folded in a line telling them; one alone,
// as is
func TestToolsFolded(t *testing.T) {
	e := func(kind transcript.Kind, name, text string, failed bool) transcript.Entry {
		return transcript.Entry{Kind: kind, Name: name, Text: text, Error: failed}
	}
	lines := renderTranscript([]transcript.Entry{
		e(transcript.Tool, "Bash", "ls", false), e(transcript.Result, "", "a", false),
		e(transcript.Tool, "Read", "a.go", false), e(transcript.Tool, "Bash", "make", false),
		e(transcript.Result, "", "", false), e(transcript.Result, "", "boom", true),
		e(transcript.Tool, "mcp__x__y", "", false),
		e(transcript.Text, "", "done", false),
		e(transcript.Tool, "Grep", "TODO", false), e(transcript.Result, "", "x.go:1", false),
	}, 80)
	got := strings.Join(lines, "\n")
	if want := "● Ran 2 commands, read 1 file, used 1 tool, 1 failed · h to show"; !strings.Contains(got, want) {
		t.Errorf("no %q in:\n%s", want, got)
	}
	if strings.Contains(got, "make") || strings.Contains(got, "boom") {
		t.Errorf("folded tools shown:\n%s", got)
	}
	if !strings.Contains(got, "Grep TODO") || !strings.Contains(got, "x.go:1") {
		t.Errorf("a tool alone folded:\n%s", got)
	}
}

// The last prompt and all it answered since, as is; the rest (what came
// before, the tools on the way), faint without a theme
func TestTranscriptPastFaint(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(was)
	defer func(s, p lipgloss.Style) { soft, past = s, p }(soft, past)
	soft, past = dim, dim // (no theme's: see TestLastCallsSoft, TestPastSaid)
	e := func(kind transcript.Kind, text string) transcript.Entry {
		return transcript.Entry{Kind: kind, Text: text}
	}
	tool := func(kind transcript.Kind, name, text string, _ bool) transcript.Entry {
		return transcript.Entry{Kind: kind, Name: name, Text: text}
	}
	turns := transcriptTurns([]transcript.Entry{
		e(transcript.Prompt, "first"), e(transcript.Text, "an `old` answer"),
		e(transcript.Prompt, "second"), e(transcript.Text, "a `step` on the way"),
		tool(transcript.Tool, "Bash", "ls", false), tool(transcript.Result, "", "a", false),
		tool(transcript.Tool, "Read", "a.go", false), tool(transcript.Result, "", "b", false),
		e(transcript.Text, "and one more"),
		tool(transcript.Tool, "Grep", "TODO", false), tool(transcript.Result, "", "x.go:1", false),
		e(transcript.Text, "the `new` one"),
	}, 40, false)
	if len(turns) != 2 {
		t.Fatalf("%d turns, want 2", len(turns))
	}
	for _, l := range append(turns[0], turns[1]...) {
		if l == cardRule {
			continue
		}
		plain := ansi.Strip(l)
		old := !strings.Contains(plain, "second") && !strings.Contains(plain, "new") &&
			!strings.Contains(plain, "step") && !strings.Contains(plain, "one more")
		if l != "" && strings.HasPrefix(l, "\x1b[2m") != old {
			t.Errorf("%q: faint %v, want %v", plain, !old, old)
		}
		if old && l != "" && strings.Count(l, "\x1b[0m") != 1 {
			t.Errorf("%q: faint not kept after a reset: %q", plain, l)
		}
	}
}

// Earlier turns: their prompts, what was answered, a step back, not faint
// (their tools, what these returned: faint), their dimmed parts dimmed still
func TestPastSaid(t *testing.T) {
	was, wasPast := lipgloss.ColorProfile(), past
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer func() { past = wasPast; lipgloss.SetColorProfile(was) }()
	past = lipgloss.NewStyle().Foreground(lipgloss.Color("#646464"))
	on := "\x1b[38;2;100;100;100m"
	e := func(kind transcript.Kind, name, text string) transcript.Entry {
		return transcript.Entry{Kind: kind, Name: name, Text: text}
	}
	turns := transcriptTurns([]transcript.Entry{
		e(transcript.Prompt, "", "old ask"), e(transcript.Text, "", "old answer"),
		e(transcript.Tool, "Bash", "make"), e(transcript.Result, "", "built"),
		e(transcript.Prompt, "", "new ask"), e(transcript.Text, "", "new answer"),
	}, 60, false)
	for _, l := range append(turns[0], turns[1]...) {
		p := ansi.Strip(l)
		if p == "" || l == cardRule {
			continue
		}
		said, past := strings.Contains(p, "ask") || strings.Contains(p, "answer"), !strings.Contains(p, "new")
		if strings.HasPrefix(l, on) != (said && past) || strings.HasPrefix(l, "\x1b[2m") != !said {
			t.Errorf("%q", l)
		}
	}
	if got := toned("a"+dim.Render("b")+"c", past); got != on+"a\x1b[2mb\x1b[0m"+on+"c\x1b[0m" {
		t.Errorf("%q", got)
	}
}

// The tools the last turn called: between its text and what's faint (what
// they returned, the turns before), folded or not; without a theme, faint
func TestLastCallsSoft(t *testing.T) {
	was, wasSoft := lipgloss.ColorProfile(), soft
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer func() { soft = wasSoft; lipgloss.SetColorProfile(was) }()
	e := func(kind transcript.Kind, name, text string) transcript.Entry {
		return transcript.Entry{Kind: kind, Name: name, Text: text}
	}
	entries := []transcript.Entry{
		e(transcript.Prompt, "", "first"), e(transcript.Tool, "Bash", "old"), e(transcript.Result, "", "past"),
		e(transcript.Prompt, "", "second"), e(transcript.Tool, "Bash", "make"), e(transcript.Result, "", "built"),
		e(transcript.Text, "", "so far"), e(transcript.Tool, "Read", "a.go"), e(transcript.Tool, "Bash", "ls"),
	}
	line := func(open bool, what string) string {
		t.Helper()
		for _, turn := range transcriptTurns(entries, 60, open) {
			for _, l := range turn {
				if strings.Contains(ansi.Strip(l), what) {
					return l
				}
			}
		}
		t.Fatalf("no %q", what)
		return ""
	}
	soft = lipgloss.NewStyle().Foreground(lipgloss.Color("#646464"))
	on := "\x1b[38;2;100;100;100m"
	for _, open := range []bool{false, true} {
		if l := line(open, "make"); !strings.Contains(l, on+" make") || strings.Contains(l, "\x1b[2m") {
			t.Errorf("open %v, a call: %q", open, l)
		}
		for _, what := range []string{"old", "built"} {
			if l := line(open, what); !strings.HasPrefix(l, "\x1b[2m") || strings.Contains(l, on) {
				t.Errorf("open %v, %s not faint: %q", open, what, l)
			}
		}
		if l := line(open, "so far"); strings.Contains(l, on) || strings.Contains(l, "\x1b[2m") {
			t.Errorf("open %v, its text: %q", open, l)
		}
	}
	if l := line(false, "Read 1 file"); !strings.Contains(l, on+"Read 1 file") {
		t.Errorf("folded: %q", l)
	}
	soft = dim
	if l := line(false, "make"); !strings.HasPrefix(l, "\x1b[2m") {
		t.Errorf("no theme: %q", l)
	}
}

// agent-pr ended with no spawn under way (nothing to fix, one on it
// already, a failure): no egg; a spawn under way, the egg kept, as an
// earlier f's end leaves a later one's
func TestSpawnNoneComing(t *testing.T) {
	m, s := demoModel(t)
	s.replies["pr_spawning_now"] = "!" // no mark
	pick(t, m, "#4133")
	press(m, "f")
	if n := len(s.called); n < 2 || s.called[n-2] != "pr_spawning_now acme/api#4133" || s.called[n-1] != "pr_agent acme/api#4133" {
		t.Fatalf("its spawn's mark, its agent not checked: %q", s.called)
	}
	if strings.Contains(rowShown(m, m.selected().Key), gAgentSpawning) {
		t.Fatal("egg kept, none coming")
	}

	// A later spawn's egg: not dropped by an earlier one's end
	s.exited = make(chan error) // agent-pr still running
	press(m, "f")
	stale := spawnEndedMsg{key: m.selected().Key, at: m.now.Add(-time.Minute)}
	m.Update(stale)
	if !strings.Contains(rowShown(m, m.selected().Key), gAgentSpawning) {
		t.Fatal("egg dropped by an earlier spawn's end")
	}
}

// Its agent up as agent-pr ends, its mark gone, its row not read again yet:
// on its way still, its Agent tab held, then that agent's
func TestSpawnTabHeld(t *testing.T) {
	m, s := demoModel(t)
	s.replies["pr_spawning_now"], s.replies["pr_agent"] = "!", "new"
	pick(t, m, "#4133")
	press(m, "tab")
	press(m, "f")
	r := m.selected()
	if m.View(); m.shownTab() != tabAgent || m.eggFor(r) != eggSpawning {
		t.Fatalf("tab %d, egg %d, its row not read yet", m.shownTab(), m.eggFor(r))
	}
	up := *r
	up.Agent, up.Session = "running", "new"
	rows := slices.Clone(m.rows)
	rows[slices.Index(rows, r)] = &up
	m.Update(boardMsg{rows: rows})
	if m.View(); m.selected().Session != "new" || m.shownTab() != tabAgent || m.eggFor(m.selected()) != noEgg {
		t.Errorf("its agent listed: %q, tab %d, egg %d", m.selected().Session, m.shownTab(), m.eggFor(m.selected()))
	}
}

// Its agent up on a checkout of it, read before its worktree was on its
// branch: on its way still, its Agent tab held, till it's on its own row; there
// to stay: its egg gone in a while
func TestSpawnTabHeldBelow(t *testing.T) {
	m, s := demoModel(t)
	s.replies["pr_spawning_now"], s.replies["pr_agent"] = "!", "new"
	pick(t, m, "#4133")
	press(m, "tab")
	press(m, "f")
	r := m.selected()
	child := *r
	child.Key, child.Child, child.Parent, child.Number = r.Key+":/w/api-2:-", true, r, 0
	child.Agent, child.Session = "running", "new"
	at := slices.Index(m.rows, r)
	m.Update(boardMsg{rows: slices.Insert(slices.Clone(m.rows), at+1, &child)})
	if m.View(); m.selected().Key != r.Key || m.shownTab() != tabAgent || m.eggFor(m.selected()) != eggSpawning {
		t.Fatalf("on a checkout: %s, tab %d, egg %d", m.selected().Key, m.shownTab(), m.eggFor(m.selected()))
	}
	below := m.rows
	up := *r
	up.Agent, up.Session = "running", "new"
	rows := slices.Delete(slices.Clone(m.rows), at+1, at+2)
	rows[at] = &up
	m.Update(boardMsg{rows: rows})
	if m.View(); m.selected().Session != "new" || m.shownTab() != tabAgent || m.eggFor(m.selected()) != noEgg {
		t.Errorf("on its row: %q, tab %d", m.selected().Session, m.shownTab())
	}

	m.Update(boardMsg{rows: below})
	m.spawnFor(m.selected(), "")
	if m.eggFor(m.selected()) != eggSpawning {
		t.Fatal("asked again: no egg")
	}
	m.now = m.now.Add(spawnBelow + time.Second)
	if m.eggFor(m.selected()) != noEgg {
		t.Error("there to stay: its egg kept")
	}
}

// rowShown: the row of key, as shown
func rowShown(m *model, key string) string {
	for _, r := range m.visible {
		if r.Key == key {
			return m.row(r, m.measure(), 160, false)
		}
	}
	return ""
}

// An agent not started, told why (see pr_unspawned): a red egg, the why in
// its Agent tab, until x dismisses it
func TestUnspawnedWhy(t *testing.T) {
	m, s := demoModel(t)
	s.replies["pr_spawning_now"] = "!" // no mark: none coming
	whys := map[string]string{}
	var dismissed []string
	m.readUnspawned = func() map[string]string { return whys }
	m.dismiss = func(pr string) error { dismissed = append(dismissed, pr); delete(whys, pr); return nil }
	pick(t, m, "#4133")
	key := m.selected().Key
	whys["acme/api#4133"] = "Nothing to fix: no conflict" // agent-pr's, as it ends
	press(m, "f")
	if m.eggFor(m.selected()) != eggFailed || !strings.Contains(rowShown(m, key), gAgentSpawning) {
		t.Fatal("no red egg")
	}
	lipgloss.SetColorProfile(termenv.ANSI)
	if line := rowShown(m, key); !strings.Contains(line, strings.TrimSuffix(red.Render(m.selected().Title[:8]), "\x1b[0m")) {
		t.Errorf("title not red, as its egg: %q", line)
	}
	lipgloss.SetColorProfile(termenv.Ascii)
	press(m, "tab")
	showTab(m, tabAgent) // (landed on before it failed: kept, see shownTab)
	if v := m.View(); !strings.Contains(v, "No agent started") || !strings.Contains(v, "Nothing to fix: no conflict") {
		t.Fatalf("why not told:\n%s", v)
	}
	press(m, "x")
	if len(dismissed) != 1 || dismissed[0] != "acme/api#4133" || m.confirm != nil {
		t.Fatalf("x: dismissed %q, confirm %v", dismissed, m.confirm)
	}
	if strings.Contains(rowShown(m, key), gAgentSpawning) || strings.Contains(m.View(), "Nothing to fix") {
		t.Fatal("why kept, dismissed")
	}
	press(m, "x")
	if len(dismissed) != 1 {
		t.Fatal("dismissed twice")
	}

	// An agent on it after all: its face, not the why
	whys["acme/api#4133"] = "Not started: could not fetch"
	m.unspawned = whys
	m.selected().Agent, m.selected().Session = "running", "9"
	if m.eggFor(m.selected()) != noEgg {
		t.Fatal("why told over its agent")
	}
}

// f on a pull request's other checkout: an agent on that pull request,
// there
func TestFixChild(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "api-4")
	r := m.selected()
	r.Task, r.At, r.Agent, r.Session = "fix", "/c/api-4", "", ""
	press(m, "f")
	if got := s.last(s.ran); got != "agent-pr --send --in /c/api-4 fix acme/api 4127" {
		t.Fatalf("ran %q", got)
	}
}

// A long prompt, a word longer than the room left on its line (a path):
// the input as tall as it wraps it, word by word, its end in sight
func TestLongPromptWraps(t *testing.T) {
	m, _ := demoModel(t)
	m.width, m.height = 110, 40
	pick(t, m, "api")
	press(m, "i")
	text := "help me build a tool (similar to /home/tlarrieu/dev/acme-books/app/tasks/maintenance/duplicate_and_send_to_regulator.rb) to test EDI-REQUEST end to end"
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "end to end") {
		t.Fatalf("its end out of sight (height %d):\n%s", m.ask.input.Height(), v)
	}
}

// wrappedRows: as many rows as the textarea wraps a line over, whatever
// the line (the textarea tells its cursor's line's)
func TestWrappedRowsAsTextarea(t *testing.T) {
	words := []string{"a", "to", "test", "EDI-REQUEST", "/home/tlarrieu/dev/acme-books/app/tasks/maintenance/duplicate.rb", "é", "日本", " ", "  "}
	rng := rand.New(rand.NewSource(1))
	for i := range 2000 {
		var b strings.Builder
		for range rng.Intn(30) {
			b.WriteString(words[rng.Intn(len(words))])
			if rng.Intn(3) > 0 {
				b.WriteString(" ")
			}
		}
		width := 5 + rng.Intn(60)
		in := textarea.New()
		in.ShowLineNumbers, in.Prompt, in.CharLimit = false, "", 0
		in.SetWidth(width)
		in.SetValue(b.String())
		in.CursorEnd()
		if got, want := wrappedRows(b.String(), in.Width()), in.LineInfo().Height; got != want {
			t.Fatalf("#%d %q at %d: %d rows, the textarea %d", i, b.String(), in.Width(), got, want)
		}
	}
}

// Linked rows, as a tree draws them: a tee for each in its unit but the
// last, a corner for that one
func TestLinkTree(t *testing.T) {
	m, _ := demoModel(t)
	m.width, m.height = 130, 60
	m.now = m.now.Truncate(2 * time.Second) // an even second: #4127's cross, not its blink (see ciFace)
	frame := ansi.Strip(m.View())
	for _, want := range []string{gLinkTee + "       api-4 — detached HEAD", "Invoice totals off by a cent (INV-12)",
		gLinkLast + " "} {
		if !strings.Contains(frame, want) {
			t.Errorf("no %q in:\n%s", want, frame)
		}
	}
	if strings.Contains(frame, gLinkTee+" "+gTicketReview) {
		t.Errorf("INV-12, the last under #4127, on a tee:\n%s", frame)
	}
}

// A pull request failing, its checks still running: its cross blinking
// with the running face, a second each; all done, the cross alone
func TestFailingBlinks(t *testing.T) {
	m, _ := demoModel(t)
	find := func(key string) *board.Row {
		for _, r := range m.rows {
			if r.Key == key {
				return r
			}
		}
		t.Fatalf("no %s", key)
		return nil
	}
	running, done := find("pr:acme/api#4127"), find("pr:acme/web#975")
	if !running.CIRunning || done.CIRunning || running.CI != "FAILURE" || done.CI != "FAILURE" {
		t.Fatal("the demo: #4127 failing and running, #975 failing and done")
	}
	c := m.measure()
	even, odd := time.Unix(1_000_000, 0), time.Unix(1_000_001, 0)
	for _, tc := range []struct {
		r    *board.Row
		at   time.Time
		want string
	}{{running, even, gFailure}, {running, odd, gPending}, {done, even, gFailure}, {done, odd, gFailure}} {
		m.now = tc.at
		if line := m.row(tc.r, c, 160, false); !strings.HasPrefix(strings.TrimLeft(ansi.Strip(line)[len(gCursorOff)+1:], " "), tc.want) {
			t.Errorf("%s at %d: %q, want %s first", tc.r.Label(), tc.at.Unix(), ansi.Strip(line), tc.want)
		}
	}
}

// p: my Linear projects and my teams' boards, each a section (one with
// nothing open too), their open tickets only (no branch, no agent), a
// sub-issue under its parent, each its labels' glyphs (those set, their
// names not) and assignee; mine left out (but over what's up for grabs
// under it), others' folded, as closed ones; again: the stages'
func TestProjectsView(t *testing.T) {
	m, _ := demoModel(t)
	m.width, m.height = splitMin-1, 60 // (the list alone)
	press(m, "b")
	frame := ansi.Strip(m.View())
	einv, credit, team := strings.Index(frame, gProject+" E-invoicing"), strings.Index(frame, gProject+" Credit notes"),
		strings.Index(frame, gTeam+" Invoicing")
	if einv < 0 || credit < einv || team < credit || !strings.Contains(frame[credit:team], "Nothing open") {
		t.Errorf("not my spaces, in order:\n%s", frame)
	}
	for _, r := range m.visible {
		if r.Group != board.Projects {
			t.Errorf("not a space's ticket: %s", r.Key)
		}
	}
	// What's up for grabs: mine only over a sub-issue no one has (INV-28,
	// over INV-29), others' folded (as closed ones), shown with za
	for _, want := range []string{gLinkLast + " ", "Validate Factur-X", gAssignee + " me", "2 done · 1 taken · za: show", "1 taken · za: show"} {
		if !strings.Contains(frame, want) {
			t.Errorf("no %q in:\n%s", want, frame)
		}
	}
	for _, r := range m.visible {
		if takenTicket(r) || ticketOf(r, "me") && !(r.Ticket.ID == "INV-28" && strings.Contains(frame, "INV-29")) {
			t.Errorf("not up for grabs, listed: %s", r.Key)
		}
	}
	press(m, "z", "a")
	if frame := ansi.Strip(m.View()); !strings.Contains(frame, demoLabels.Glyphs["Bug"]+" "+gAssignee+" Bob") || !strings.Contains(frame, gAssignee+" Alice") {
		t.Errorf("za: others' not shown:\n%s", frame)
	}
	press(m, "z", "a")
	if strings.Contains(frame, "Feature") || strings.Contains(frame, gLabel) {
		t.Errorf("labels named in the rows:\n%s", frame)
	}
	if strings.Contains(frame, "dark-mode-toggle") || strings.Contains(frame, "Round invoice totals") {
		t.Errorf("branches, pull requests in the projects' view:\n%s", frame)
	}
	press(m, "b")
	if m.mode != stagesMode || !strings.Contains(ansi.Strip(m.View()), "Inbox") || m.selected().Group == board.Projects {
		t.Errorf("p again: not the stages'")
	}
	press(m, " ", "b")
	if m.mode != projectsMode {
		t.Errorf("p from the agents': not the projects'")
	}
}

// ga: whom a ticket's assigned to, picked among its team's members: me
// first (the cursor there; mine: on No one), No one, the others by name,
// its assignee marked (picked: nothing saved); on its row at once (until
// listed), the trackers asked again
func TestAssignTicket(t *testing.T) {
	m, s := demoModel(t)
	s.replies["linear_members"] = "u2\tBob Durand\t-\nu1\tTom Me\tyes\nu3\tAlice Martin\t-\n"
	press(m, "b", "z", "a")       // (Alice's: folded, as closed ones, see list)
	pickKey(t, m, "space:INV-33") // Alice's
	press(m, "a")
	if m.picker == nil || s.lastOf("linear_members") != "linear_members Invoicing" {
		t.Fatalf("no picker: %q %q", m.note, s.called)
	}
	frame := ansi.Strip(m.View())
	order := []string{gAssignee + " Tom Me", gUnassigned + " No one", gAssignee + " Alice Martin  assigned", gAssignee + " Bob Durand"}
	if got := picked(m); got != "Tom Me" {
		t.Errorf("the cursor on %q", got)
	}
	at := 0
	for _, want := range order {
		k := strings.Index(frame[at:], want)
		if k < 0 {
			t.Fatalf("no %q after the previous in order:\n%s", want, frame)
		}
		at += k
	}
	press(m, "enter")
	if s.lastOf("linear_save") != `linear_save INV-33 {"assignee":"me"}` || s.last(s.reran) != "linear-projects --ticket INV-33 linear-issues" {
		t.Fatalf("not assigned: %q %q", s.called, s.reran)
	}
	if r := m.selected(); r.Ticket.Assignee != "me" || r.Faded {
		t.Errorf("not mine on its row: %+v", r.Ticket)
	}
	// Reloaded from the cache not refreshed yet: still mine; the cursor on
	// No one (its members not read again)
	m.setRows(m.rows, m.status, false)
	n := len(s.called)
	press(m, "a")
	if len(s.called) != n || picked(m) != "No one" {
		t.Fatalf("mine: not on No one, or read again: %q\n%s", s.called, ansi.Strip(m.View()))
	}
	press(m, "enter")
	if s.lastOf("linear_save") != `linear_save INV-33 {"assignee":null}` || m.selected().Ticket.Assignee != "" || !m.selected().Italic {
		t.Errorf("not unassigned: %q %+v", s.called, m.selected().Ticket)
	}
	// Someone else: by their id, faded
	press(m, "a", "down", "down", "down", "enter")
	if r := m.selected(); s.lastOf("linear_save") != `linear_save INV-33 {"assignee":"u2"}` || r.Ticket.Assignee != "Bob Durand" || !r.Faded || r.Italic {
		t.Errorf("not Bob's: %q %+v", s.called, r.Ticket)
	}
	// Its assignee picked again: nothing saved
	n = len(s.called)
	press(m, "a", "down", "down", "down", "enter")
	if len(s.called) != n || m.picker != nil {
		t.Errorf("saved as it was: %q", s.called)
	}
	// In the stages' view too: a ticket of mine to no one, under its work
	// still
	press(m, "b")
	pickKey(t, m, "linear:INV-12")
	parent := m.selected().Parent
	press(m, "a", "enter")
	if s.last(s.called) != `linear_save INV-12 {"assignee":null}` {
		t.Fatalf("a in the stages' view: %q", s.called)
	}
	if r := m.selected(); r.Key != "linear:INV-12" || r.Parent != parent || !r.Italic {
		t.Errorf("not on its row, where it was: %+v", r)
	}
}

// ga on a pull request: its organization's teams and people, my teams and
// teammates listed, the others found typing (space typed too), me never;
// those asked checked; those checked asked (tab), those unchecked no more.
// Under a header each, teams, people, bots; a team's slug that is its name
// again not shown, found typing. None kept yet: on mine alone at once, all
// of them read behind
func TestRequestReviews(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_people"] = "team\tinvoicing\tInvoicing\tmine\nteam\tplatform\tPlatform\t-\nteam\tbilling-back-end-only\tBilling - Back-End only\tmine\n" +
		"user\tme1\tMe Myself\tme\t-\nuser\tbob\tBob\tteammate\t-\nuser\trobo\trobo\tteammate\tbot\nuser\tzoe\tZoé Far\t-\t-\nuser\tyann\tyann\t-\t-\n"
	s.replies["github_review_requests"] = "user:bob\nuser:out\n" // (out: of the organization no more)
	pickKey(t, m, "pr:acme/api#4127")
	press(m, "a")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	if got := strings.Join(s.called[len(s.called)-3:], "|"); got != "github_review_requests acme/api 4127|github_people acme mine|github_people acme" {
		t.Errorf("called %q", got)
	}
	frame := ansi.Strip(m.viewPicker(m.width))
	var shown []string
	for _, l := range strings.Split(frame, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			shown = append(shown, l)
		}
	}
	want := []string{gTelescope, "reviewers on acme/api#4127", // (8 of them: no count, all fitting at once; its title under it)
		"Teams", gHexagon + " Invoicing", gHexagon + " Billing - Back-End only",
		"People", gHexagonChecked + " Bob", gHexagonChecked + " out", "Bots", gHexagon + " robo",
		"type to find 3 others"}
	if strings.Join(shown, "\n") != strings.Join(want, "\n") {
		t.Errorf("not as listed:\n%s", frame)
	}
	// Bob off (checked first in his group: under the teams); a team and a
	// person found typing on
	press(m, "down", "down", "tab")
	for _, k := range "plat" {
		press(m, string(k))
	}
	press(m, "tab")
	for range "plat" {
		press(m, "backspace")
	}
	for _, k := range "billing-back" { // (by its slug, not shown)
		press(m, string(k))
	}
	if frame := ansi.Strip(m.View()); !strings.Contains(frame, gHexagon+" Billing - Back-End only") {
		t.Fatalf("a team not found by its slug:\n%s", frame)
	}
	for range "billing-back" {
		press(m, "backspace")
	}
	for _, k := range "zoe" { // (by login)
		press(m, string(k))
	}
	if frame := ansi.Strip(m.View()); !strings.Contains(frame, gHexagon+" Zoé Far  zoe") {
		t.Fatalf("not found typing:\n%s", frame)
	}
	for _, k := range " far" { // a space: typed, nothing checked
		press(m, string(k))
	}
	if frame := ansi.Strip(m.View()); !strings.Contains(frame, gHexagon+" Zoé Far") || !strings.Contains(frame, "zoe far") {
		t.Fatalf("space not typed:\n%s", frame)
	}
	press(m, "tab", "enter")
	if got := s.last(s.called); got != "github_request_reviews acme/api 4127 team:platform,user:zoe user:bob" {
		t.Fatalf("not requested: %q", s.called)
	}
	if !strings.Contains(s.last(s.told), "#4127: review requested from") {
		t.Errorf("note %q", s.last(s.told))
	}
	// Nothing changed: nothing saved (its people not read again)
	n := len(s.called)
	press(m, "a", "enter")
	if s.last(s.called) != "github_review_requests acme/api 4127" || len(s.called) != n+1 {
		t.Errorf("saved with nothing changed, or read again: %q", s.called[n:])
	}
}

// gl: its team's labels to pick from, its own checked; those checked added,
// those unchecked removed
func TestLabelTicket(t *testing.T) {
	m, s := demoModel(t)
	s.replies["linear_labels"] = "Backend\nBug\nFeature\nFrontend\n"
	press(m, "b", "z", "a") // (Alice's: folded, as closed ones, see list)
	pickKey(t, m, "space:INV-33")
	press(m, "l")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	if s.lastOf("linear_labels") != "linear_labels Invoicing" {
		t.Errorf("not its team's labels: %q", s.called)
	}
	frame := ansi.Strip(m.View())
	if !strings.Contains(frame, gHexagonChecked+" Backend") || !strings.Contains(frame, gHexagonChecked+" Feature") {
		t.Errorf("its labels not checked:\n%s", frame)
	}
	// Those no ticket of its team's has: found typing only
	if strings.Contains(frame, "Bug") || !strings.Contains(frame, "type to find 2 others") {
		t.Errorf("unused labels listed:\n%s", frame)
	}
	// Feature off (checked first: it's second), Frontend on (filtered to)
	press(m, "down", "tab")
	for _, k := range "front" {
		press(m, string(k))
	}
	if frame := ansi.Strip(m.View()); !strings.Contains(frame, gHexagon+" Frontend") {
		t.Errorf("not found typing:\n%s", frame)
	}
	press(m, "tab", "enter")
	if s.lastOf("linear_save") != `linear_save INV-33 {"addLabels":["Frontend"],"removeLabels":["Feature"]}` {
		t.Fatalf("labels not saved: %q", s.called)
	}
	if got := strings.Join(m.selected().Ticket.Labels, ","); got != "Backend,Frontend" {
		t.Errorf("on its row: %q", got)
	}
	// Nothing changed: enter does nothing, not offered (its labels not read
	// again); a label checked then unchecked, the same
	n := len(s.called)
	press(m, "l", "enter")
	if len(s.called) != n || m.picker == nil {
		t.Errorf("enter with nothing changed: saved, read again %q, or closed", s.called)
	}
	typed(m, "backend") // (the one shown: unchecked, it'd move from under the cursor)
	press(m, "tab", "tab", "enter")
	if len(s.called) != n || m.picker == nil {
		t.Errorf("enter, toggled back: saved %q, or closed", s.called)
	}
}

// A team's labels, kept on disk: the picker at once, a run later; older
// than listsFresh, read again behind it, kept anew
func TestLabelsKept(t *testing.T) {
	dir := t.TempDir()
	m, s := demoModel(t)
	m.listsDir = dir
	s.replies["linear_labels"] = "Backend\nFeature\n"
	press(m, "b", "z", "a") // (Alice's: folded, as closed ones, see list)
	pickKey(t, m, "space:INV-33")
	press(m, "l", "esc")
	if data, _ := os.ReadFile(filepath.Join(dir, "labels", "Invoicing")); string(data) != "Backend\nFeature\n" {
		t.Fatalf("not kept: %q", data)
	}
	m, s = demoModel(t)
	m.listsDir = dir
	press(m, "b", "z", "a") // (Alice's: folded, as closed ones, see list)
	pickKey(t, m, "space:INV-33")
	press(m, "l")
	if m.picker == nil || s.lastOf("linear_labels") != "" {
		t.Fatalf("not from the disk: %q %v", s.called, m.picker)
	}
	press(m, "esc")
	old := time.Now().Add(-2 * listsFresh)
	_ = os.Chtimes(filepath.Join(dir, "labels", "Invoicing"), old, old)
	m, s = demoModel(t)
	m.listsDir = dir
	s.replies["linear_labels"] = "Backend\nBug\nFeature\n"
	press(m, "b", "z", "a") // (Alice's: folded, as closed ones, see list)
	pickKey(t, m, "space:INV-33")
	press(m, "l")
	if m.picker == nil || len(m.syncing) != 0 {
		t.Fatalf("no picker at once, the labels kept old: %q", m.note)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "labels", "Invoicing")); s.lastOf("linear_labels") != "linear_labels Invoicing" ||
		string(data) != "Backend\nBug\nFeature\n" {
		t.Errorf("not read again, kept: %q %q", s.called, data)
	}
}

// gm: another project of mine to pick, or none (its team's board); the row
// moves there at once
func TestMoveTicket(t *testing.T) {
	m, s := demoModel(t)
	press(m, "b", "z", "a") // (Alice's: folded, as closed ones, see list)
	pickKey(t, m, "space:INV-33")
	press(m, "P")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	frame := ansi.Strip(m.View())
	if !strings.Contains(frame, "Credit notes") || !strings.Contains(frame, "No project") || slices.Contains(pickable(m), "E-invoicing") {
		t.Errorf("not the other projects:\n%s", frame)
	}
	press(m, "enter")
	if s.lastOf("linear_save") != `linear_save INV-33 {"project":"p2"}` {
		t.Fatalf("not moved: %q", s.called)
	}
	if r := m.selected(); r.Key != "space:INV-33" || r.Space != "project:p2" {
		t.Errorf("not in Credit notes: %+v", r)
	}
	press(m, "P", "down", "enter")
	if s.lastOf("linear_save") != `linear_save INV-33 {"project":null}` || m.selected().Space != "team:t1" {
		t.Errorf("not on its team's board: %q %q", s.called, m.selected().Space)
	}
	// In the stages' view: its project named in the title, not to pick
	press(m, "b")
	pickKey(t, m, "linear:INV-12")
	press(m, "P")
	if m.picker == nil {
		t.Fatalf("no picker in the stages' view: %q", m.note)
	}
	frame = ansi.Strip(m.View())
	if !strings.Contains(frame, "project for INV-12 · from E-invoicing") || slices.Contains(pickable(m), "E-invoicing") {
		t.Errorf("its own project to pick:\n%s", frame)
	}
}

// gs: its status, picked among its team's in Linear's order, each with
// its face, the cursor on its own (picked: nothing saved); saved, on its
// row at once, the trackers asked again
func TestTicketStatus(t *testing.T) {
	m, s := demoModel(t)
	s.replies["linear_states"] = "s1\tBacklog\tbacklog\ns2\tTodo\tunstarted\ns3\tIn Progress\tstarted\n" +
		"s4\tOn Hold\tstarted\ns5\tIn Review\tstarted\ns6\tDone\tcompleted\ns7\tCanceled\tcanceled\n"
	press(m, "b", "z", "a")       // (Alice's: folded, as closed ones, see list)
	pickKey(t, m, "space:INV-33") // Todo
	press(m, "s")
	if m.picker == nil || s.lastOf("linear_states") != "linear_states Invoicing" {
		t.Fatalf("no picker: %q %q", m.note, s.called)
	}
	frame := ansi.Strip(m.View())
	for _, want := range []string{gTicketBacklog + " Backlog", gTicketTodo + " Todo  now",
		gTicketHold + " On Hold", gTicketReview + " In Review", gTicketDone + " Done"} {
		if !strings.Contains(frame, want) {
			t.Errorf("no %q in:\n%s", want, frame)
		}
	}
	press(m, "enter") // its own: nothing saved
	if m.picker != nil || strings.HasPrefix(s.last(s.called), "linear_save") {
		t.Fatalf("its own status saved: %q", s.called)
	}
	press(m, "s", "down", "down", "enter") // On Hold
	if s.lastOf("linear_save") != `linear_save INV-33 {"state":"s4"}` {
		t.Fatalf("not saved: %q", s.called)
	}
	if r := m.selected(); r.Ticket.State != "On Hold" || r.Ticket.Type != "started" || r.CI != "TICKET_HOLD" {
		t.Errorf("on its row: %+v %q", r.Ticket, r.CI)
	}
	if !strings.Contains(strings.Join(s.reran, " "), "linear-projects --ticket INV-33") {
		t.Errorf("trackers not asked again: %q", s.reran)
	}
}

// gp: its priority, picked in Linear's order (none first), each with its
// face, the cursor on its own; saved, on its row at once
func TestTicketPriority(t *testing.T) {
	m, s := demoModel(t)
	press(m, "b", "z", "a")       // (Alice's: folded, as closed ones, see list)
	pickKey(t, m, "space:INV-33") // High
	press(m, "p")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	frame := ansi.Strip(m.View())
	order := []string{"No priority", "Urgent", gHigh + " High  now", "Medium", "Low"}
	if got := picked(m); got != "High" {
		t.Errorf("the cursor on %q", got)
	}
	at := 0
	for _, want := range order {
		i := strings.Index(frame[at:], want)
		if i < 0 {
			t.Fatalf("no %q after %d in:\n%s", want, at, frame)
		}
		at += i + len(want)
	}
	press(m, "up", "enter") // Urgent
	if s.lastOf("linear_save") != `linear_save INV-33 {"priority":1}` {
		t.Fatalf("not saved: %q", s.called)
	}
	if r := m.selected(); r.Ticket.Priority != 1 || r.Review != "URGENT" {
		t.Errorf("on its row: %+v %q", r.Ticket, r.Review)
	}
}

// g waits for its second key: gg the first row; another, nothing (not
// what it'd do alone)
func TestGChords(t *testing.T) {
	m, _ := demoModel(t)
	press(m, "G", "g")
	if m.cursor == 0 {
		t.Fatal("g alone moved")
	}
	press(m, "g")
	if m.cursor != 0 || m.chord != "" {
		t.Errorf("gg: on %d", m.cursor)
	}
	press(m, "G", "p")
	if m.mode != stagesMode || m.chord != "" {
		t.Errorf("gp ran p")
	}
}

// The projects' view entered: nothing asked (linear-projects is polled
// behind), no refresh told
func TestProjectsNotRefreshed(t *testing.T) {
	m, s := demoModel(t)
	press(m, "b")
	if m.mode != projectsMode || len(s.reran) != 0 || m.refreshing {
		t.Fatalf("mode %v, reran %q, refreshing %v", m.mode, s.reran, m.refreshing)
	}
}

// At start: each team's lists (labels, members) read behind, unless kept
// and holding; on r, all of them
func TestWarmLists(t *testing.T) {
	dir := t.TempDir()
	m, s := demoModel(t)
	m.listsDir = dir
	s.replies["linear_labels"] = "Backend\nFeature\n"
	s.replies["linear_members"] = "u1\tTom Me\tyes\n"
	drain(m, m.Init())
	labels, _ := os.ReadFile(filepath.Join(dir, "labels", "Invoicing"))
	members, _ := os.ReadFile(filepath.Join(dir, "members", "Invoicing"))
	if called := strings.Join(s.called, ","); !strings.Contains(called, "linear_labels Invoicing") ||
		!strings.Contains(called, "linear_members Invoicing") || string(labels) != "Backend\nFeature\n" || string(members) != "u1\tTom Me\tyes\n" {
		t.Fatalf("not read at start: %q %q %q", s.called, labels, members)
	}
	m, s = demoModel(t)
	m.listsDir = dir
	drain(m, m.Init())
	if len(s.called) != 0 {
		t.Errorf("read again, kept: %q", s.called)
	}
	// r: read again all the same, kept or not (a team's members changed)
	s.replies["linear_members"] = "u1\tTom Me\tyes\nu2\tBob\t-\n"
	drain(m, m.refreshAll())
	members, _ = os.ReadFile(filepath.Join(dir, "members", "Invoicing"))
	if !strings.Contains(strings.Join(s.called, ","), "linear_members Invoicing") || !strings.Contains(string(members), "Bob") {
		t.Errorf("r: not read again: %q %q", s.called, members)
	}
}

// The details always beside the list (a narrow window: the list alone);
// full screen by tab alone (l, right, enter, a tab's number: not), left by
// tab again (esc: not, its filter cleared)
func TestOnlyTabShowsDetails(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	pickKey(t, m, "pr:acme/api#4127")
	if l, d := m.panes(); l == 0 || d == 0 {
		t.Fatalf("not side by side: %d, %d", l, d)
	}
	for _, k := range []string{"l", "right", "enter", "1", "2", "3", "4"} {
		press(m, k)
		if m.full() {
			t.Fatalf("%s: full screen", k)
		}
	}
	press(m, "tab")
	if l, d := m.panes(); !m.full() || l != 0 || d != 160 {
		t.Fatalf("tab: full %v, panes %d, %d", m.full(), l, d)
	}
	press(m, "esc")
	if !m.full() {
		t.Fatal("esc: full screen left")
	}
	press(m, "tab")
	if m.full() {
		t.Fatal("tab again: still full")
	}
	m.Update(tea.WindowSizeMsg{Width: splitMin - 1, Height: 30})
	if l, d := m.panes(); l != splitMin-1 || d != 0 || m.detailShown() {
		t.Errorf("narrow: panes %d, %d", l, d)
	}
	press(m, "tab")
	if l, d := m.panes(); l != 0 || d != splitMin-1 {
		t.Errorf("narrow, tab: panes %d, %d", l, d)
	}
}

// A ticket worked on in one view: marked, and its edit shown, on its row
// in the other view too; busy from both
func TestTicketSyncedInBothViews(t *testing.T) {
	m, _ := demoModel(t)
	var rows []*board.Row
	for _, r := range m.rows {
		if r.Ticket != nil && r.Ticket.ID == "INV-31" {
			rows = append(rows, r)
		}
	}
	if len(rows) != 2 {
		t.Fatalf("INV-31 on %d rows", len(rows))
	}
	m.workOn(rows[1], func() tea.Msg { return nil })
	if !m.busyOn(rows[0]) {
		t.Fatal("not busy from its other row")
	}
	m.Update(doneMsg{key: syncKey(rows[1]), rerun: []string{"linear-issues"},
		edit: func(r *board.Row) { r.Ticket.Labels = []string{"Saved"} }})
	for _, r := range rows {
		if len(r.Ticket.Labels) != 1 || r.Ticket.Labels[0] != "Saved" {
			t.Errorf("%s: %v", r.Key, r.Ticket.Labels)
		}
	}
	fresh := *rows[0]
	fresh.Ticket = &board.Ticket{ID: "INV-31"}
	m.setRows([]*board.Row{&fresh}, m.status, false)
	if len(fresh.Ticket.Labels) != 1 {
		t.Errorf("reloaded, not listed yet: %v", fresh.Ticket.Labels)
	}
}

// A row refreshed alone, its tracker failing: said, its row released; its
// details fetched again
func TestRowRefreshFailure(t *testing.T) {
	m, s := demoModel(t)
	s.replies["queue_concerns"] = ""
	m.refresh = func(trackers ...string) tea.Cmd {
		s.reran = append(s.reran, strings.Join(trackers, " "))
		return func() tea.Msg { return refreshedMsg{failed: []string{"merge-queue"}} }
	}
	m.Update(tea.WindowSizeMsg{Width: splitMin - 1, Height: 30}) // (the list alone: its details not fetched again at once)
	pick(t, m, "#4102")
	r := m.selected()
	d := m.details[detailKey(r)]
	d.static, d.at = false, time.Now()
	pressMerge(m)
	if len(s.failed) == 0 || !strings.Contains(s.last(s.failed), "not refreshed (merge-queue failed)") || len(m.syncing) != 0 {
		t.Fatalf("note %q, syncing %v", s.last(s.failed), m.syncing)
	}
	if time.Since(d.at) < time.Hour {
		t.Error("its details not gone stale")
	}
}

// An agent closed: on its row alone, nothing in the status line, other rows
// free meanwhile
func TestStopOnItsRow(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "agent:1")
	r := m.selected()
	m.sh = func(fn string, args ...string) (string, error) {
		s.called = append(s.called, fn+" "+strings.Join(args, " "))
		select {} // under way, all along
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if m.syncing[syncKey(r)] != 1 || strings.Contains(ansi.Strip(m.View()), "Closing") {
		t.Fatalf("syncing %v\n%s", m.syncing, ansi.Strip(m.View()))
	}
	pickKey(t, m, "pr:acme/api#4127")
	press(m, "o")
	if s.last(s.focused) == "" && len(s.ran) == 0 {
		t.Error("another row blocked")
	}
}

// A ticket's labels, assignee, since when: not in the stages' view (the
// Ticket tab tells; its assignee me)
func TestTicketLabelsInStages(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	for _, l := range strings.Split(ansi.Strip(m.View()), "\n") {
		if strings.Contains(l, "(INV-31)") || strings.Contains(l, m.selected().Title[:12]) {
			if strings.Contains(l, gLabel) || strings.Contains(l, gAssignee) || strings.HasSuffix(strings.TrimSpace(l), "25m") {
				t.Fatalf("labels, me or since when told: %q", l)
			}
			return
		}
	}
	t.Fatal("its row not shown")
}

// The settings edited: every tracker rerun, as r does, once at a time
// (edited again meanwhile: once more, after)
func TestSettingsRefresh(t *testing.T) {
	m, s := demoModel(t)
	_, cmd := m.Update(settingsMsg{})
	if !m.refreshing {
		t.Fatal("not refreshing")
	}
	// Edited again meanwhile: not twice at once, but once more after (the
	// trackers under way may have read them before)
	m.Update(settingsMsg{})
	if len(s.reran) != 1 {
		t.Fatalf("refreshed twice at once: %q", s.reran)
	}
	drain(m, cmd)
	if len(s.reran) != 2 || !strings.Contains(s.reran[1], "linear-issues") || m.refreshing {
		t.Fatalf("reran %q, refreshing %v", s.reran, m.refreshing)
	}
}

// p keeps the row in focus where there's one standing for it: a ticket's
// own row in the other view; from a pull request (a checkout of it too), the
// ticket under it, else one Linear attaches to it; none, the cursor as it
// was
func TestSwitchKeepsRow(t *testing.T) {
	m, _ := demoModel(t)
	pr := &board.Row{Key: "pr:o/api#1", Group: board.Iterate, Repo: "o/api", Number: 1, Title: "PR 1"}
	checkout := &board.Row{Key: "place:9", Group: board.Iterate, Child: true, Parent: pr, Title: "its checkout"}
	under := &board.Row{Key: "linear:X-1", Group: board.Iterate, Child: true, Parent: pr, Ticket: &board.Ticket{ID: "X-1"}}
	merged := &board.Row{Key: "pr:o/api#2", Group: board.Shipping, Repo: "o/api", Number: 2, Title: "PR 2"}
	alone := &board.Row{Key: "linear:X-2", Group: board.Plan, Ticket: &board.Ticket{ID: "X-2", PRs: map[string]string{"o/api#2": "MERGED"}}}
	other := &board.Row{Key: "pr:o/api#3", Group: board.Review, Repo: "o/api", Number: 3, Title: "PR 3"}
	space := func(id string) *board.Row {
		return &board.Row{Key: "space:" + id, Group: board.Projects, Ticket: &board.Ticket{ID: id}, Space: "project:p1"}
	}
	m.setRows([]*board.Row{alone, pr, checkout, under, merged, other, space("X-0"), space("X-1"), space("X-2")}, m.status, false)
	for _, c := range []struct{ from, there, back string }{
		{"linear:X-1", "space:X-1", "linear:X-1"},
		{"pr:o/api#1", "space:X-1", "linear:X-1"},
		{"place:9", "space:X-1", "linear:X-1"},
		{"pr:o/api#2", "space:X-2", "linear:X-2"},
	} {
		if m.mode == projectsMode {
			press(m, "b")
		}
		pickKey(t, m, c.from)
		press(m, "b")
		if got := m.selected().Key; got != c.there {
			t.Errorf("b from %s: on %s, want %s", c.from, got, c.there)
		}
		press(m, "b")
		if got := m.selected().Key; got != c.back {
			t.Errorf("b back from %s: on %s, want %s", c.there, got, c.back)
		}
	}
	pickKey(t, m, "pr:o/api#3") // no ticket: the cursor as it was
	at := m.cursor
	press(m, "b")
	if m.mode != projectsMode || m.cursor != min(at, len(m.visible)-1) {
		t.Errorf("no ticket: cursor %d, was %d", m.cursor, at)
	}
}

// zz: the cursor's line in the middle of the list, as far as its ends allow
// (a header a line or two down: snapped up to it, see viewList's snap);
// z then another key: nothing
func TestCenterRow(t *testing.T) {
	m, _ := demoModel(t)
	m.width, m.height = 120, 12
	m.View()
	press(m, "G")
	m.View()
	bottom := m.offset
	press(m, "g", "g") // (from the top: the row kept in sight at the bottom, zz scrolling down to it)
	m.View()
	mid := len(m.visible) / 2
	m.move(mid)
	m.View()
	before := m.offset
	press(m, "z", "z")
	m.View()
	want := max(min(m.rowLines[mid]-m.listHeight()/2, bottom), 0)
	top := strings.Split(ansi.Strip(m.viewList(120)), "\n")[0]
	snapped := m.offset > want && m.offset <= want+2 && slices.ContainsFunc(m.sections(), func(s section) bool { return strings.Contains(top, s.name) })
	if m.offset != want && !snapped {
		t.Errorf("zz: offset %d, want %d (row on line %d)", m.offset, want, m.rowLines[mid])
	}
	if m.offset == before {
		t.Errorf("zz: not scrolled (offset %d)", m.offset)
	}
	press(m, "G", "z", "z")
	m.View()
	if m.offset != bottom {
		t.Errorf("zz at the bottom: offset %d, want %d", m.offset, bottom)
	}
	press(m, "z", "G")
	if m.chord != "" || m.cursor != len(m.visible)-1 {
		t.Errorf("z then G: chord %q, cursor %d", m.chord, m.cursor)
	}
}

// yy copies the row's page (o's), told; y then another key: nothing
func TestYank(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "API-3D9")
	press(m, "y", "y")
	if s.last(s.copied) != "https://acme.sentry.io/issues/102/" || !strings.Contains(m.note, "Yanked https://acme.sentry.io/issues/102/") {
		t.Errorf("yy: copied %q, said %q", s.copied, m.note)
	}
	press(m, "y", "j")
	if len(s.copied) != 1 || m.chord != "" || len(s.focused) > 0 {
		t.Errorf("y j: copied %q, chord %q, focused %q", s.copied, m.chord, s.focused)
	}
}

// A section's count leaves out its closed tickets (shown faded)
func TestCountOpenTickets(t *testing.T) {
	m, _ := demoModel(t)
	press(m, "b")
	for _, line := range strings.Split(ansi.Strip(m.View()), "\n") {
		if strings.Contains(line, "E-invoicing") {
			if !strings.Contains(line, countGlyph(2)) { // INV-28 (over INV-29), INV-35: not INV-26, INV-27, nor INV-33 (Alice's: folded)
				t.Errorf("E-invoicing counted: %q", line)
			}
			return
		}
	}
	t.Fatal("no E-invoicing section")
}

// The cursor's row on a background throughout, set again after each
// styled part
func TestShade(t *testing.T) {
	r := lipgloss.NewRenderer(io.Discard)
	r.SetColorProfile(termenv.TrueColor)
	bg := r.NewStyle().Background(lipgloss.Color("#d3d3ce"))
	got := shade("a\x1b[0mb", 4, bg)
	if set := "\x1b[48;2;211;211;206m"; got != set+"a\x1b[0m"+set+"b  \x1b[0m" {
		t.Errorf("shade: %q", got)
	}
	if got := shade("ab", 4, lipgloss.NewStyle()); got != "ab" {
		t.Errorf("shade, no background: %q", got)
	}
}

// A card: its lines in a rounded border, width wide
func TestCardBox(t *testing.T) {
	got := cardBox([]string{"ab", "c"}, 8)
	want := []string{"╭──────╮", "│ ab   │", "│ c    │", "╰──────╯"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("box %q, want %q", got, want)
	}
}

// ga on a Sentry issue: the organization's users and teams, me first, No
// one, the users by name, then the teams; picked: assigned in Sentry (a
// team by its id), on its row at once, sentry-issues rerun
func TestAssignIssue(t *testing.T) {
	m, s := demoModel(t)
	s.replies["sentry_assignees"] = "user:9\tTom Me\tyes\nuser:2\tBob Durand\t-\nuser:3\tAlice Martin\t-\nteam:7\t#payments\t-\n"
	pick(t, m, "API-2Z1") // #payments'
	press(m, "a")
	if m.picker == nil || s.last(s.called) != "sentry_assignees "+sentryList {
		t.Fatalf("no picker: %q %q", m.note, s.called)
	}
	frame := ansi.Strip(m.View())
	at := 0
	if got := picked(m); got != "Tom Me" {
		t.Errorf("the cursor on %q", got)
	}
	for _, want := range []string{gAssignee + " Tom Me", gUnassigned + " No one", "Alice Martin", "Bob Durand",
		gReviewTeam + " #payments  assigned"} {
		k := strings.Index(frame[at:], want)
		if k < 0 {
			t.Fatalf("no %q after the previous in order:\n%s", want, frame)
		}
		at += k
	}
	press(m, "enter")
	if s.last(s.called) != `sentry_update 103 {"assignedTo":"user:9"}` || s.last(s.reran) != "sentry-issues" || m.selected().Issue.Assignee != "me" {
		t.Fatalf("not mine: %q %q %+v", s.called, s.reran, m.selected().Issue)
	}
	// Mine: the cursor on No one; picked, no one's
	press(m, "a", "enter")
	if s.last(s.called) != `sentry_update 103 {"assignedTo":""}` || m.selected().Issue.Assignee != "" {
		t.Fatalf("not no one's: %q %+v", s.called, m.selected().Issue)
	}
	// A team: by its id, its slug on the row (the Issue tab: its glyph)
	press(m, "a", "p", "a", "y", "enter")
	if s.last(s.called) != `sentry_update 103 {"assignedTo":"team:7"}` || m.selected().Issue.Assignee != "#payments" {
		t.Errorf("not the team's: %q %+v", s.called, m.selected().Issue)
	}
}

// gs on a Sentry issue: resolved (in the next release too), archived (until
// it escalates, it happens n times more, for good), as Sentry takes them; its row faded, sentry-issues
// rerun (the view lists unresolved ones alone)
func TestIssueStatus(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "API-2Z1")
	press(m, "s")
	frame := ansi.Strip(m.View())
	at := 0
	if got := picked(m); got != "Resolve" {
		t.Errorf("the cursor on %q", got)
	}
	for _, want := range []string{gTicketDone + " Resolve", "Resolve in the next release", "Archive until it escalates",
		"Archive until it happens 10 more times", "Archive until it happens 1000 more times", "Archive forever"} {
		k := strings.Index(frame[at:], want)
		if k < 0 {
			t.Fatalf("no %q after the previous in order:\n%s", want, frame)
		}
		at += k
	}
	press(m, "down", "down", "enter")
	r := m.selected()
	if s.last(s.called) != `sentry_update 103 {"status":"ignored","substatus":"archived_until_escalating"}` ||
		s.last(s.reran) != "sentry-issues" || !r.Faded {
		t.Errorf("not archived: %q %q faded %v", s.called, s.reran, r.Faded)
	}
	// Until it happens 100 times more
	press(m, "s", "down", "down", "down", "down", "enter")
	if want := `sentry_update 103 {"status":"ignored","statusDetails":{"ignoreCount":100},"substatus":"archived_until_condition_met"}`; s.last(s.called) != want {
		t.Errorf("not until 100 more: %q", s.called)
	}
}

// A list read behind once at a time (some take 20 seconds: ga meanwhile
// waits on that read, starting none of its own), again once it's in
func TestReadBehindOnce(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_people"] = "team\tinvoicing\tInvoicing\tmine\n"
	first := m.readBehind(reviewersList, "acme")
	if first == nil || m.readBehind(reviewersList, "acme") != nil {
		t.Fatal("read twice at once")
	}
	m.Update(first())
	if lines, fresh := m.cachedList(reviewersList, "acme"); !fresh || len(lines) != 1 {
		t.Errorf("not kept: %q", lines)
	}
	if m.readBehind(reviewersList, "acme") == nil {
		t.Error("not read again once in")
	}
}

// e on a pull request: its open comments and threads acknowledged (or, none
// open, those acknowledged open again: github_acknowledge tells), its
// tracker asked again; on someone else's, review-queue
func TestAcknowledge(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "#4127")
	s.replies["github_acknowledge"] = "acknowledged 2"
	press(m, "e")
	if s.last(s.called) != "github_acknowledge acme/api 4127" || s.last(s.reran) != "merge-queue --pr acme/api#4127" ||
		!strings.Contains(s.last(s.told), "2 comments acknowledged") {
		t.Fatalf("called %q, reran %q, said %q", s.called, s.reran, s.last(s.told))
	}
	s.replies["github_acknowledge"] = "acknowledged 1 1"
	press(m, "e")
	if !strings.Contains(s.last(s.told), "1 comment, 1 thread acknowledged") {
		t.Errorf("a comment and a thread: said %q", s.last(s.told))
	}
	s.replies["github_acknowledge"] = "acknowledged 0 2"
	press(m, "e")
	if !strings.Contains(s.last(s.told), ": 2 threads acknowledged") {
		t.Errorf("threads alone: said %q", s.last(s.told))
	}
	s.replies["github_acknowledge"] = "unacknowledged 1"
	pick(t, m, "#4120") // someone else's
	press(m, "e")
	if s.last(s.reran) != "review-queue" || !strings.Contains(s.last(s.told), "1 acknowledgement undone") {
		t.Fatalf("reran %q, said %q", s.reran, s.last(s.told))
	}
	n := len(s.reran)
	s.replies["github_acknowledge"] = ""
	press(m, "e")
	if len(s.reran) != n || !strings.Contains(m.note, "nothing to acknowledge") {
		t.Errorf("nothing to acknowledge: reran %q, said %q", s.reran[n:], m.note)
	}
}

// e on a ticket done but talked about since: its latest comment
// acknowledged, linear-issues rerun, the row closed again at once; on any
// other ticket: nothing to acknowledge, nothing called
func TestAcknowledgeTalk(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "INV-31")
	n := len(s.called)
	press(m, "e")
	if len(s.called) != n || !strings.Contains(m.note, "INV-31: nothing to acknowledge") {
		t.Fatalf("nothing to acknowledge: called %q, said %q", s.called[n:], m.note)
	}
	r := m.selected()
	r.Ticket.Type, r.Ticket.Talk = "completed", "c9"
	press(m, "e")
	if s.last(s.called) != "linear_acknowledge INV-31 c9" || s.last(s.reran) != "linear-issues" ||
		!strings.Contains(s.last(s.told), "INV-31: acknowledged") {
		t.Fatalf("called %q, reran %q, said %q", s.called, s.reran, s.last(s.told))
	}
	for _, r := range m.rows {
		if r.Key == "linear:INV-31" && (r.Ticket.Talk != "" || !closedTicket(r)) {
			t.Errorf("not closed again: %+v", r.Ticket)
		}
	}
}

// The comments acknowledged of pull requests no longer listed: forgotten
// as the board reloads; not while GitHub's unreachable
func TestPruneAcked(t *testing.T) {
	m, _ := demoModel(t)
	m.ackedFile = filepath.Join(t.TempDir(), "acknowledged")
	kept := "acme/api#4127\tIC_1\nacme/api#4120\tIC_2\n"
	if err := os.WriteFile(m.ackedFile, []byte(kept+"acme/api#9999\tIC_3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.status.Stale = "timed out · retrying"
	_, cmd := m.Update(boardMsg{rows: m.rows, status: m.status})
	drain(m, cmd)
	if data, _ := os.ReadFile(m.ackedFile); !strings.Contains(string(data), "#9999") {
		t.Fatalf("pruned, GitHub unreachable: %q", data)
	}
	_, cmd = m.Update(boardMsg{rows: m.rows, status: board.Status{}})
	drain(m, cmd) // (behind the loop)
	if data, _ := os.ReadFile(m.ackedFile); string(data) != kept {
		t.Errorf("not pruned: %q", data)
	}
}

// A result answered late (a list read, a prompt's plan, reviewers): not
// replacing a dialog opened meanwhile, told ready instead
func TestLateDialog(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "#4127")
	pressStatus(m, "close") // a confirmation open
	c := m.confirm
	if c == nil {
		t.Fatal("no confirmation")
	}
	opened := false
	open := func(*board.Row, []string) { opened = true }
	for _, msg := range []tea.Msg{
		listMsg{row: m.selected(), kind: "labels", team: "Invoicing", lines: []string{"bug"}, open: open},
		reviewersMsg{row: m.selected(), org: "acme", lines: []string{"user\tbob\tBob"}},
		promptPlan{row: m.selected(), dir: t.TempDir()},
	} {
		m.Update(msg)
		if m.confirm != c || m.picker != nil || m.ask != nil || opened {
			t.Fatalf("%T: replaced the dialog open", msg)
		}
		if !strings.Contains(m.note, "ready") {
			t.Errorf("%T: not told: %q", msg, m.note)
		}
	}
}

// A section's name too long for the list: cut, its header on its line
// (wrapped, it pushed the view past the terminal's height)
func TestLongSectionName(t *testing.T) {
	m, _ := demoModel(t)
	press(m, "b")
	for i := range m.status.Spaces {
		m.status.Spaces[i].Name = strings.Repeat("A very long project name ", 6)
	}
	m.width, m.height = 90, 30
	lines := strings.Split(m.View(), "\n")
	if len(lines) != m.height {
		t.Errorf("%d lines, the terminal %d high", len(lines), m.height)
	}
	for _, l := range lines {
		if w(l) > m.width {
			t.Errorf("line %d wide: %q", w(l), ansi.Strip(l))
		}
	}
}

// A row no longer listed: what was kept of it forgotten (its details, its
// job logs); the others kept
func TestForget(t *testing.T) {
	m, _ := demoModel(t)
	m.details["pr:acme/api#4127"].Checks = append(m.details["pr:acme/api#4127"].Checks, check{URL: "https://kept/job/1"})
	m.details["pr:gone/repo#1"] = &detail{Checks: []check{{URL: "https://gone/job/2"}}}
	m.jobLogs = map[string][]logLine{"https://kept/job/1": {}, "https://gone/job/2": {}}
	m.flash = map[string]time.Time{"old": m.now.Add(-time.Second)}
	m.setRows(m.rows, m.status, true)
	if m.details["pr:gone/repo#1"] != nil || m.jobLogs["https://gone/job/2"] != nil || len(m.flash) != 0 {
		t.Errorf("not forgotten: %v %v %v", m.details["pr:gone/repo#1"], m.jobLogs, m.flash)
	}
	if m.details["pr:acme/api#4127"] == nil || m.jobLogs["https://kept/job/1"] == nil || m.tickets["INV-31"] == nil {
		t.Error("a listed row's forgotten")
	}
}

// s on a pull request of mine: its lifecycle's picker, the current state
// marked now, the cursor on the next sensible step; draft / ready at once (no question), its
// row refreshed alone; what can't be done now dimmed, why said when picked,
// the picker kept; closing asked first, then Reopen offered; the current
// one picked: nothing. Someone else's, a merged one: no picker, why said
func TestPRStatus(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "#4127")
	items := func() (out []string) {
		for _, it := range m.picker.items {
			l := it.label
			if it.note != "" {
				l += " (" + it.note + ")"
			}
			out = append(out, l)
		}
		return out
	}
	press(m, "s")
	if m.picker == nil {
		t.Fatal("no picker")
	}
	if got, want := strings.Join(items(), "|"), "Draft|Ready for review (now)|Merge when ready|Close"; got != want {
		t.Fatalf("items %q, want %q", got, want)
	}
	if m.picker.items[m.picker.sel].label != "Merge when ready" { // (the next sensible step)
		t.Errorf("cursor on %q", m.picker.items[m.picker.sel].label)
	}
	m.picker.sel = 1
	n := len(s.called)
	press(m, "enter") // (now: as it is)
	if m.picker != nil || len(s.called) != n {
		t.Fatalf("now picked: %q", s.called[n:])
	}
	pressStatus(m, "draft")
	if m.confirm != nil || s.last(s.called) != "github_ready acme/api 4127 undo" || s.last(s.reran) != "merge-queue --pr acme/api#4127" {
		t.Fatalf("confirm %v, called %q, reran %q", m.confirm, s.called, s.reran)
	}
	m.Update(syncedMsg{key: "pr:acme/api#4127"})

	// A draft: the merge step dimmed, why said, the picker kept
	r := m.selected()
	r.Draft = true
	press(m, "s")
	if got, want := strings.Join(items(), "|"), "Draft (now)|Ready for review|Merge when ready (a draft: ready for review first)|Close"; got != want {
		t.Fatalf("draft: items %q, want %q", got, want)
	}
	if m.picker.items[m.picker.sel].label != "Ready for review" {
		t.Errorf("draft: cursor on %q", m.picker.items[m.picker.sel].label)
	}
	m.picker.sel = 2
	n = len(s.called)
	press(m, "enter")
	if m.picker == nil || len(s.called) != n || !strings.Contains(m.note, "ready for review first") {
		t.Fatalf("off picked: picker %v, called %q, note %q", m.picker != nil, s.called[n:], m.note)
	}
	press(m, "esc")
	pressStatus(m, "ready")
	if s.last(s.called) != "github_ready acme/api 4127" {
		t.Fatalf("called %q", s.last(s.called))
	}
	m.Update(syncedMsg{key: "pr:acme/api#4127"})
	r.Draft = false

	// Closing: asked first, then closed, Reopen offered
	pressStatus(m, "close")
	if m.confirm == nil || !strings.Contains(ansi.Strip(m.View()), "Close it") {
		t.Fatal("not asked to close it")
	}
	press(m, "y")
	if s.last(s.called) != "github_close acme/api 4127" {
		t.Fatalf("called %q", s.last(s.called))
	}
	m.Update(syncedMsg{key: "pr:acme/api#4127"})
	press(m, "s")
	if got, want := strings.Join(items(), "|"), "Closed (now)|Reopen"; got != want || m.picker.items[m.picker.sel].label != "Reopen" {
		t.Fatalf("closed: items %q, want %q (cursor %d)", got, want, m.picker.sel)
	}
	press(m, "esc")
	pressStatus(m, "reopen")
	if m.confirm != nil || s.last(s.called) != "github_close acme/api 4127 reopen" {
		t.Fatalf("reopen: confirm %v, called %q", m.confirm, s.last(s.called))
	}

	// Queued: draft and ready dimmed, leaving it offered, the cursor on it
	pick(t, m, "#4102")
	press(m, "s")
	want := "Draft (in the merge queue: leave it first)|Ready for review (in the merge queue: leave it first)|Leave the merge queue|Close"
	if got := strings.Join(items(), "|"); got != want || m.picker.items[m.picker.sel].label != "Leave the merge queue" {
		t.Fatalf("queued: items %q, want %q (cursor %d)", got, want, m.picker.sel)
	}
	press(m, "esc")

	n = len(s.called)
	for _, label := range []string{"#4120", "#970", "#4090"} { // someone else's, merged ones
		pick(t, m, label)
		press(m, "s")
		if m.picker != nil || m.confirm != nil || len(s.called) != n || !strings.Contains(m.note, "someone else's") && !strings.Contains(m.note, "merged") {
			t.Errorf("%s: picker or asked, called %q, note %q", label, s.called[n:], m.note)
		}
	}
}

// The merge queue's dialog: the comments not hidden (see comment_excerpts),
// each in a card as the Discussion tab draws them, whole (but long ones),
// with no line counting them
func TestConfirmComments(t *testing.T) {
	m, s := demoModel(t)
	s.replies["queue_concerns"] = "Its CI fails\n" +
		`{"author":"vincsb","bot":false,"state":"APPROVED","body":"Looks good, thanks for the upgrade and handling both components on frontend side","at":"2026-12-09T08:26:39Z"}`
	pick(t, m, "#4127")
	pressMerge(m)
	if m.confirm == nil || len(m.confirm.said) != 1 {
		t.Fatalf("not asked, or no comment: %+v", m.confirm)
	}
	v := ansi.Strip(m.viewConfirm(100))
	for _, want := range []string{"Its CI fails", "╭", "vincsb approved", "handling both components", "╰", "Add to the merge queue anyway?"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q in:\n%s", want, v)
		}
	}
	if strings.Contains(v, `"author"`) || strings.Contains(v, "not hidden") {
		t.Errorf("its JSON, or how many, shown:\n%s", v)
	}
}

// Þ, ẞ: the next section's first row, its own section's top, else the
// previous section's; at the list's ends: where it is
func TestNextSection(t *testing.T) {
	m, _ := demoModel(t)
	sec := func(i int) string { return m.sectionKey(m.visible[i]) }
	var tops []int
	for i := range m.visible {
		if i == 0 || sec(i) != sec(i-1) {
			tops = append(tops, i)
		}
	}
	if len(tops) < 3 || tops[1]-tops[0] < 2 {
		t.Fatalf("the demo's sections: %v", tops)
	}
	press(m, "Þ")
	if m.cursor != tops[1] {
		t.Fatalf("Þ: cursor %d, want %d", m.cursor, tops[1])
	}
	press(m, "Þ")
	if m.cursor != tops[2] {
		t.Fatalf("Þ again: cursor %d, want %d", m.cursor, tops[2])
	}
	m.move(tops[2] + 1)
	if sec(m.cursor) == sec(tops[2]) {
		press(m, "ẞ")
		if m.cursor != tops[2] {
			t.Errorf("ẞ inside a section: cursor %d, want its top %d", m.cursor, tops[2])
		}
	}
	m.move(tops[2])
	press(m, "ẞ")
	if m.cursor != tops[1] {
		t.Errorf("ẞ at a section's top: cursor %d, want %d", m.cursor, tops[1])
	}
	press(m, "ẞ", "ẞ")
	if m.cursor != 0 {
		t.Errorf("ẞ at the top: cursor %d", m.cursor)
	}
	m.move(len(m.visible) - 1)
	press(m, "Þ")
	if m.cursor != len(m.visible)-1 {
		t.Errorf("Þ in the last section: cursor %d", m.cursor)
	}
}

// $, u: the projects' view, the focus view (from either), the same again:
// the stages'; space: nothing (the agents' view, gone)
func TestViewKeys(t *testing.T) {
	m, _ := demoModel(t)
	for _, c := range []struct {
		key  string
		want mode
	}{{"u", nextMode}, {"u", stagesMode}, {"b", projectsMode}, {"u", nextMode}, {"b", projectsMode}, {"b", stagesMode}, {" ", stagesMode}} {
		press(m, c.key)
		if m.mode != c.want {
			t.Errorf("%s: mode %v, want %v", c.key, m.mode, c.want)
		}
	}
}

// à quits, as in my vim
func TestQuitKeys(t *testing.T) {
	m, _ := demoModel(t)
	cmd := m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("à")})
	if cmd == nil {
		t.Fatal("à: not quitting")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("à: not quitting")
	}
}

// tab: the details across the window, the list hidden; tab again: back
// beside it (esc: not, enter: nothing, another view: back beside it). Full,
// j, k, gg, G, ctrl+d/u move in the details, þ ß Þ ẞ nothing. Too narrow
// for a split: the list alone, tab the details alone
func TestTabFull(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	state := func() string {
		listW, detailW := m.panes()
		switch {
		case detailW == 0:
			return "list"
		case listW == 0:
			return "full"
		}
		return "split"
	}
	for i, c := range []struct{ key, want string }{
		{"enter", "split"}, {"esc", "split"}, {"tab", "full"}, {"esc", "full"}, {"enter", "full"}, {"tab", "split"},
		{"tab", "full"}, {"u", "split"}, {"tab", "full"}, {"b", "split"}, // another view: beside the list
	} {
		press(m, c.key)
		if got := state(); got != c.want {
			t.Fatalf("%d, %s: %s, want %s", i, c.key, got, c.want)
		}
	}
	// Full, the moves in the details (as in a vim buffer), the row kept;
	// the jumps from row to row: nothing
	press(m, "b")
	pickKey(t, m, "linear:INV-31") // (a long description)
	m.setTab(tabMain)              // (its Ticket tab: from its top, see fromEnd)
	press(m, "tab")
	at := m.cursor
	press(m, "j", "j")
	if m.scroll != 2 || m.cursor != at || state() != "full" {
		t.Fatalf("j, j, full: scroll %d, cursor %d (was %d), %s", m.scroll, m.cursor, at, state())
	}
	press(m, "k")
	if m.scroll != 1 {
		t.Errorf("k: scroll %d", m.scroll)
	}
	press(m, "g", "g")
	if m.scroll != 0 || m.cursor != at {
		t.Errorf("gg: scroll %d, cursor %d", m.scroll, m.cursor)
	}
	press(m, "ctrl+d")
	if m.scroll != m.listHeight()/2 {
		t.Errorf("ctrl+d: scroll %d, want %d", m.scroll, m.listHeight()/2)
	}
	press(m, "ctrl+u", "þ", "ß", "Þ", "ẞ")
	if m.scroll != 0 || m.cursor != at || state() != "full" {
		t.Errorf("ctrl+u, then the jumps: scroll %d, cursor %d (was %d), %s", m.scroll, m.cursor, at, state())
	}
	press(m, "tab", "j") // the list again: its rows
	if m.cursor != at+1 {
		t.Errorf("j, split: cursor %d, was %d", m.cursor, at)
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	for i, c := range []struct{ key, want string }{{"enter", "list"}, {"tab", "full"}, {"esc", "full"}, {"tab", "list"}} {
		press(m, c.key)
		if got := state(); got != c.want {
			t.Errorf("narrow, %d, %s: %s, want %s", i, c.key, got, c.want)
		}
	}
}

// þ, ß: from row to row needing me or with an idle agent, around; the
// others passed; none: said so
func TestNextWaiting(t *testing.T) {
	m, _ := demoModel(t)
	var want []string
	idle := 0
	for i, r := range m.visible {
		if r.NeedsMe || r.Agent == "idle" {
			want = append(want, r.Key)
		}
		if r.Agent == "idle" && !r.NeedsMe {
			idle++
		}
		if i == len(m.visible)-1 {
			m.move(i)
		}
	}
	if idle == 0 || len(want) == len(m.visible) {
		t.Fatalf("%d idle, %d of %d rows", idle, len(want), len(m.visible))
	}
	var got []string
	for range want {
		press(m, "þ")
		got = append(got, m.selected().Key)
	}
	if !slices.Equal(got, want) {
		t.Errorf("þ: %q, want %q", got, want)
	}
	press(m, "þ", "ß")
	if key := m.selected().Key; key != want[len(want)-1] {
		t.Errorf("around and back: on %s", key)
	}
	for _, r := range m.visible {
		r.NeedsMe, r.Agent = false, "running"
	}
	at := m.cursor
	if press(m, "þ"); m.cursor != at || !strings.Contains(m.note, "Nothing needs you here") {
		t.Errorf("none: on %d (was %d), told %q", m.cursor, at, m.note)
	}
}

// An agent (linear.agents, see linear_members): after No one, its own
// glyph, so noted; picked, the ticket delegated to it, whose it is kept
func TestDelegateTicket(t *testing.T) {
	m, s := demoModel(t)
	s.replies["linear_members"] = "u2\tBob Durand\t-\nu1\tTom Me\tyes\nu9\tJeanClaude\tagent\n"
	press(m, "b", "z", "a")       // (Alice's: folded, as closed ones, see list)
	pickKey(t, m, "space:INV-33") // Alice's
	press(m, "a")
	frame := ansi.Strip(m.View())
	at := 0
	for _, want := range []string{"No one", gAppUser + " JeanClaude  agent", gAssignee + " Bob Durand"} {
		k := strings.Index(frame[at:], want)
		if k < 0 {
			t.Fatalf("no %q after the previous in order:\n%s", want, frame)
		}
		at += k
	}
	press(m, "down", "down", "enter")
	if s.lastOf("linear_save") != `linear_save INV-33 {"delegate":"u9"}` {
		t.Fatalf("not delegated: %q", s.called)
	}
	r := m.selected()
	if r.Ticket.Assignee != "Alice Martin" || r.Ticket.Delegate != "JeanClaude" {
		t.Fatalf("not delegated on its row, or its assignee changed: %+v", r.Ticket)
	}
	// Shown: its glyph on its row, its name with it in the Ticket tab
	if row := ansi.Strip(m.row(r, m.measure(), 160, false)); !strings.Contains(row, gAppUser) {
		t.Errorf("no delegate on its row: %q", row)
	}
	press(m, "tab")
	if v := ansi.Strip(m.View()); !strings.Contains(v, gAppUser+" JeanClaude") {
		t.Errorf("no delegate in the Ticket tab:\n%s", v)
	}
	// Its session, as deck's own agents': running for so long, done so
	// long ago
	r.Ticket.Session, r.Ticket.SessionAt = "running", m.now.Add(-4*time.Minute)
	m.gen++ // (its tab drawn again, as a reload would)
	if v := ansi.Strip(m.View()); !strings.Contains(v, gAppUser+" JeanClaude running 4m") {
		t.Errorf("not running:\n%s", v)
	}
	r.Ticket.Session, r.Ticket.SessionAt = "done", m.now.Add(-2*time.Hour)
	m.gen++ // (its tab drawn again, as a reload would)
	if v := ansi.Strip(m.View()); !strings.Contains(v, gAppUser+" JeanClaude done 2h ago") {
		t.Errorf("not done:\n%s", v)
	}
	if sessionStyle("running").Render("x") != agentFaces["running"].style.Render("x") {
		t.Error("running: not in a running agent's color")
	}
}

// A card each turn: its prompt strong after gPrompt, a rule under it, then
// what came of it, no blank line at their ends nor under the rule; what
// came before a prompt, a card of its own; a prompt not answered yet,
// alone
func TestTranscriptCards(t *testing.T) {
	e := func(kind transcript.Kind, text string) transcript.Entry {
		return transcript.Entry{Kind: kind, Text: text}
	}
	got := ansi.Strip(strings.Join(renderTranscript([]transcript.Entry{
		e(transcript.Text, "resumed"),
		e(transcript.Prompt, "first"), e(transcript.Text, "an answer"),
		{Kind: transcript.Tool, Name: "Grep", Text: "TODO"}, {Kind: transcript.Result, Text: "x.go:1"},
		e(transcript.Prompt, "second"),
	}, 30), "\n"))
	want := strings.Join([]string{
		"╭────────────────────────────╮",
		"│ ● resumed                  │",
		"╰────────────────────────────╯",
		"╭────────────────────────────╮",
		"│ " + gPrompt + " first                    │",
		"├────────────────────────────┤",
		"│ ● an answer                │",
		"│                            │",
		"│ ● Grep TODO                │",
		"│   ⎿ x.go:1                 │",
		"╰────────────────────────────╯",
		"╭────────────────────────────╮",
		"│ " + gPrompt + " second                   │",
		"╰────────────────────────────╯",
	}, "\n")
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// p on a pull request of mine: its agent to push, resolve what it
// addressed (none on it: one on its way, as f's); on a checkout of it:
// there; on someone else's, or nothing to commit nor push: nothing run
func TestPushFor(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	m.selected().Changed, m.selected().Unpushed = 0, false
	n := len(s.ran)
	press(m, "p")
	if len(s.ran) != n || !strings.Contains(m.note, "nothing to push") {
		t.Fatalf("clean: ran %q, told %q", s.ran[n:], m.note)
	}
	m.selected().Changed = 2
	s.exited = make(chan error) // agent-pr still running
	for _, session := range []string{"3", ""} {
		m.selected().Session = session
		if session == "" {
			m.selected().Agent = ""
		}
		press(m, "p")
		if got := s.last(s.ran); got != "agent-pr push acme/api 4127" {
			t.Fatalf("session %q: ran %q", session, got)
		}
		if _, on := m.spawns["pr:acme/api#4127"]; on != (session == "") {
			t.Errorf("session %q: spawning %v", session, on)
		}
	}
	pick(t, m, "api-4")
	r := m.selected()
	r.Task, r.At, r.Unpushed = "fix", "/c/api-4", true
	press(m, "p")
	if got := s.last(s.ran); got != "agent-pr --in /c/api-4 push acme/api 4127" {
		t.Fatalf("a checkout: ran %q", got)
	}
	r.Task = "review"
	n = len(s.ran)
	press(m, "p")
	if len(s.ran) != n {
		t.Errorf("someone else's: ran %q", s.last(s.ran))
	}
}

// renderTranscript: a card each turn (see turnsIn), one under
// another, as the Discussion tab's threads
func renderTranscript(entries []transcript.Entry, width int) []string {
	cards, _, last := renderTurns(entries, width, turnsView{})
	return append(cards, last...)
}

// An action over (its trackers rerun, see doneMsg): the row's details
// fetched again at once, not once the trackers are over
func TestDoneFetchesAtOnce(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	r := m.selected()
	m.details[detailKey(r)].static = false
	m.refresh = func(...string) tea.Cmd { return func() tea.Msg { select {} } } // (never over)
	n := len(s.called)
	_, cmd := m.Update(doneMsg{key: syncKey(r), rerun: []string{"merge-queue --pr acme/api#4127"}})
	drain(m, cmd)
	if !strings.Contains(strings.Join(s.called[n:], "|"), "github_pr_details acme/api 4127") {
		t.Errorf("details not fetched while the trackers run: %q", s.called[n:])
	}
}

// i on an agent's row, the cursor moved off it before its prompt's place
// is known: the prompt in a dialog, as a new agent's (its glyph, its
// heading), sent to that agent
func TestPromptMovedOff(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "api")
	r := m.selected()
	pick(t, m, "web")
	m.Update(promptPlan{row: r, session: r.Session, dir: t.TempDir()})
	if m.ask == nil || ansi.Strip(m.ask.lead) != "agent on " || m.ask.live == nil {
		t.Fatalf("no prompt for its agent: %+v", m.ask)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, gAgents+"  a prompt, or /skill") || strings.Contains(v, "❯") {
		t.Errorf("not the agents' glyph before it:\n%s", v)
	}
}

// transcriptTurns: turnsIn, its tools unfolded or not
func transcriptTurns(entries []transcript.Entry, width int, open bool) [][]string {
	return turnsIn(entries, width, turnsView{open: open})
}
