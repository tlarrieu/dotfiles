package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/pullrequest"
	"deck/theme"
	"deck/transcript"
	"deck/ui"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestFlow(t *testing.T) {
	m, s := demoModel(t)

	pickKey(t, m, "pr:acme/api#4127")
	// #4127: its Checks, one failing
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
	staged := 0
	for _, r := range m.rows {
		if r.Group != board.Projects {
			staged++
		}
	}
	if len(m.visible) != staged {
		t.Fatal("filter not cleared")
	}

	pickKey(t, m, "agent:1")
	press(m, "j", "t")           // local work: not checked out on this machine
	press(m, "j", "j", "j", "f") // past an issue on the Bench, its ticket
	want := []string{"agent-pr --send fix acme/api 4127"}
	if strings.Join(s.ran, "|") != strings.Join(want, "|") {
		t.Fatalf("ran %q, want %q", s.ran, want)
	}

	for _, size := range [][2]int{{80, 20}, {119, 30}, {200, 50}, {30, 5}} {
		resize(m, size[0], size[1])
		_ = m.View()
		press(m, "tab")
		_ = m.View()
		press(m, "tab")
	}
}

// pressMerge: s, then the merge step picked
func pressMerge(m *model) { pressStatus(m, "queue", "dequeue", "page") }

// pressStatus: s, then the first picker item valued one of values picked
func pressStatus(m *model, values ...string) {
	press(m, "s")
	if m.picker == nil {
		return
	}
	for i, it := range m.picker.Items {
		if slices.Contains(values, it.Value) {
			m.picker.Sel = i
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
	press(m, "enter")
	if m.confirm == nil {
		t.Fatal("Enter answered")
	}
	press(m, "n")
	if m.confirm != nil || s.times("toggle_queue") > 0 {
		t.Fatal("n queued it")
	}

	was := *m.selected()
	pressMerge(m)
	press(m, "y")
	*rowOf(t, m, was.Key) = was // listed again, not in it
	if s.last(s.called) != "toggle_queue acme/api 4127 out" || s.last(s.reran) != "merge-queue --pr acme/api#4127" {
		t.Fatalf("not queued: %q, reran %q", s.called, s.reran)
	}
	if !strings.Contains(s.last(s.told), "Merge when ready: acme/api#4127. In the merge queue, position 3") || strings.Contains(m.View(), "Merge when ready:") {
		t.Fatal("result not told")
	}

	pick(t, m, "#4102")
	pressMerge(m)
	if m.confirm != nil || s.last(s.called) != "toggle_queue acme/api 4102 in" {
		t.Fatalf("dequeue: %q", s.last(s.called))
	}

	pick(t, m, "#4133")
	pressMerge(m)
	if s.last(s.ran) != "browser-kiosk https://github.com/acme/api/pull/4133#issue-comment-box" {
		t.Fatalf("ran %q", s.last(s.ran))
	}
	s.shown["https://github.com/acme/api/pull/4133"] = true
	ran := len(s.ran)
	pressMerge(m)
	if len(s.ran) != ran || s.last(s.focused) != "https://github.com/acme/api/pull/4133" {
		t.Fatalf("ran %q, focused %q", s.ran[ran:], s.focused)
	}
	delete(s.shown, "https://github.com/acme/api/pull/4133")

	s.replies["queue_concerns"] = "!timed out"
	pick(t, m, "#4127")
	n := len(s.called)
	pressMerge(m)
	if len(s.failed) == 0 || !strings.Contains(s.last(s.failed), "timed out") || m.confirm != nil || strings.Contains(strings.Join(s.called[n:], "|"), "toggle_queue") {
		t.Fatalf("its checks failing: queued, or not told: %q %q", s.last(s.failed), s.called[n:])
	}

	s.replies["queue_concerns"] = ""
	s.replies["toggle_queue"] = "!not mergeable"
	pick(t, m, "#4127")
	pressMerge(m)
	if len(s.failed) == 0 || !strings.Contains(s.last(s.failed), "not mergeable") || len(m.syncing) != 0 {
		t.Fatalf("failure not told, or its row still marked: %q %v", s.last(s.failed), m.syncing)
	}
}

// Queued or dequeued: only its row refreshes, at once even while a refresh
// is under way; its CI and review show loading until it does.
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
	line := func() string { return rowShown(m, r.Key) }
	idle := line()
	pressMerge(m)
	if s.last(s.reran) != "merge-queue --pr acme/api#4102" || m.syncing[r.Key] != 1 {
		t.Fatalf("reran %q, syncing %v", s.reran, m.syncing)
	}
	if row := line(); row == idle || !strings.Contains(row, ansi.Strip(m.spin.View())) {
		t.Fatalf("not loading on its row: %q", row)
	}
	frame := strings.Split(screen(m), "\n")
	if status := frame[len(frame)-1]; m.refreshing || !strings.Contains(status, glyphs.Updated) ||
		strings.Contains(status, "merge queue…") {
		t.Fatal("told in the status line")
	}
	pressMerge(m)
	if n := s.times("toggle_queue"); n != 1 || !strings.Contains(m.note, "still under way") {
		t.Fatalf("toggled %d times, note %q", n, m.note)
	}
	if r.Stage != board.StOpen || r.Merge.Queue != "out" || sectionOf(r) != board.Iterate {
		t.Fatalf("not out of it at once: %+v", r)
	}
	m.Update(syncedMsg{key: r.Key, held: true})
	if len(m.syncing)+len(m.edits)+len(m.editing) != 0 {
		t.Fatal("still marked once refreshed")
	}
	queuedNow(r) // its tracker: in it still
	m.relist()
	pick(t, m, "#4102")

	// During a refresh: at once, not after it
	press(m, "r")
	pressMerge(m)
	if s.last(s.reran) != "merge-queue --pr acme/api#4102" || m.syncing[r.Key] != 1 {
		t.Fatalf("reran %q, syncing %v", s.reran, m.syncing)
	}
	close(done)
	m.Update(refreshedMsg{})
	if m.syncing[r.Key] == 0 {
		t.Fatal("unmarked before its refresh ended")
	}
	m.Update(syncedMsg{key: r.Key})
	if len(m.syncing) != 0 {
		t.Fatal("still marked once refreshed")
	}
}

// A saved ticket is done at once, its row unmarked; saved twice before
// either is listed, both edits show until the last rerun ends.
func TestTicketEditsHeldUntilListed(t *testing.T) {
	m, _ := demoModel(t)
	r := m.rows[0]
	m.hold(r.Key)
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
	if v := screen(m); !strings.Contains(v, gAgentSpawning+"  a prompt, or /skill") || strings.Contains(v, "❯ a prompt") {
		t.Errorf("not the egg before the prompt:\n%s", v)
	}
	if ansi.Strip(m.ask.lead) != "agent on " || m.ask.heading != "acme/api#4133" {
		t.Errorf("heading: %q %q", m.ask.lead, m.ask.heading)
	}
	typed(m, "/ap")
	press(m, "enter")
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

func TestFrameFits(t *testing.T) {
	m, _ := demoModel(t)
	for _, width := range []int{30, 60, 90, 170} {
		resize(m, width, 20)
		fitsWidth(t, strings.Split(m.View(), "\n"), width)
	}
}

// Not written yet: no error, read again each check; once read and then gone:
// an error.
func TestAgentTabTranscriptNotYetWritten(t *testing.T) {
	m, _ := demoModel(t)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	readsLog(m, path)
	resize(m, 170, 20)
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

	putFile(t, path, `{"type":"assistant","message":{"content":[{"type":"text","text":"hello there"}]}}`+"\n")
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

// Its transcript shown at its end, read again as it grows.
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
	readsLog(m, path)
	resize(m, 170, 20)
	pick(t, m, "api")
	press(m, "tab")
	if v := m.View(); !strings.Contains(v, "line 39") || strings.Contains(v, "line 0 ") {
		t.Fatal("not at its end")
	}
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

	pick(t, m, "#4120")
	_, cmd = m.Update(pollMsg{})
	drain(m, cmd)
	if v := m.View(); m.shownTab() != tabMain || strings.Contains(v, "line 39") || strings.Contains(v, " Agent ") {
		t.Fatalf("an Agent tab on a row without an agent:\n%s", v)
	}
	press(m, "ctrl+shift+tab")
	if m.shownTab() != tabDiff {
		t.Fatalf("ctrl+shift+tab: tab %d, want Code", m.shownTab())
	}
	pick(t, m, "api")
	if m.shownTab() != tabAgent || !strings.Contains(m.View(), "line 39") {
		t.Fatal("Agent tab not back on a row with an agent")
	}
	pick(t, m, "web")
	m.selected().Session = ""
	if v := screen(m); !strings.Contains(v, "No pull request") || strings.Contains(v, "Checks") ||
		strings.Contains(v, "Activity") {
		t.Fatalf("a pull request's tabs on a row without one:\n%s", v)
	}
	press(m, "ctrl+tab")
	if m.shownTab() != -1 {
		t.Errorf("ctrl+tab: tab %d, want none", m.shownTab())
	}
}

// x closes the row's agent, once confirmed
func TestStopAgent(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "#4127")
	press(m, "x")
	if m.confirm == nil || !strings.Contains(m.View(), "It's at work") {
		t.Fatal("not asked")
	}
	press(m, "enter", "esc")
	if m.confirm != nil || len(s.called) > 0 {
		t.Fatalf("closed it unasked: %q", s.called)
	}
	press(m, "x", "y")
	if s.last(s.called) != "agent_stop 2" || m.note != "" || len(s.told) > 0 {
		t.Fatalf("called %q, told %q %q", s.called, m.note, s.told)
	}

	s.replies["agent_stop"] = "!gone"
	press(m, "x", "y")
	if len(s.failed) == 0 {
		t.Fatal("a gone agent not told")
	}

	pick(t, m, "web")
	press(m, "x")
	if m.confirm != nil || m.note != "No agent there" {
		t.Fatal("asked to close no agent")
	}
}

// I: a new agent in the current project, whatever the row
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
	pick(t, m, "#4120")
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

// The clipboard is a fake xclip (xsel, wl-paste too), first in PATH, so the
// real one is left alone.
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
	if got := m.ask.Input.Value(); got != "see from the clipboard" {
		t.Fatalf("prompt %q", got)
	}
}

// shift+enter (alt+enter, as kitty sends it in deck) types a line break;
// Enter sends all.
func TestMultilinePrompt(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "api")
	press(m, "i")
	if m.ask.Input.Height() != 1 {
		t.Fatalf("height %d, want 1", m.ask.Input.Height())
	}
	typed(m, "typed")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	if v := m.View(); !strings.Contains(v, gAgents+"  typed") {
		t.Fatalf("the first line scrolled out:\n%s", v)
	}
	m.ask.Input.SetValue("")
	m.ask.Fit()
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("first\nsecond"), Paste: true})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	typed(m, "third")
	if got := m.ask.Input.Value(); got != "first\nsecond\nthird" {
		t.Fatalf("prompt %q", got)
	}
	if m.ask.Input.Height() != 3 {
		t.Fatalf("height %d, want 3", m.ask.Input.Height())
	}
	// The first line too: once, a line break at one line tall scrolled it
	// out.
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

// f (or s) on a row with no agent: an egg in it, until one's up, spawnShown
// at most.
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
	rows, _ = demoRows(time.Now())
	m.Update(boardMsg{rows: rows})
	pick(t, m, "#4133")
	press(m, "f")
	m.now = m.now.Add(spawnShown + time.Second)
	if strings.Contains(rowShown(m, r.Key), gAgentSpawning) {
		t.Fatal("egg kept past spawnShown")
	}
}

// f on a row: its Agent tab at once, switched to; the tab stays once moved
// away and back.
func TestSpawnAgentTab(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "#4133")
	r := m.selected()
	if m.agentTabShown(r) {
		t.Fatal("an Agent tab before")
	}
	press(m, "f")
	if m.shownTab() != tabAgent || !shown(m, starting) {
		t.Fatalf("not on its Agent tab, starting: tab %d\n%s", m.shownTab(), screen(m))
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
	if m.shownTab() != tabAgent || shown(m, starting) {
		t.Errorf("up: tab %d\n%s", m.shownTab(), screen(m))
	}
}

// Its first prompt, as a turn to come: mine (s: --prompt), else agent-pr's;
// shown as Thinking on its card.
func TestSpawnPrompt(t *testing.T) {
	m, _ := demoModel(t)
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	theme.GlowFrom, theme.GlowTo = "#000000", "#6496c8"
	t.Cleanup(func() { theme.GlowFrom, theme.GlowTo = "", "" })
	pick(t, m, "#4133")
	r := m.selected()
	press(m, "f")
	if v := screen(m); !strings.Contains(v, "╰─ "+starting+" ─") || !strings.Contains(v, "Its prompt to fix it on its way") ||
		!m.glowing() || m.agentBusy() {
		t.Fatalf("a prompt not known yet, glowing:\n%s", v)
	}
	dir := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "agents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mark := filepath.Join(dir, ".spawning."+strings.Replace(r.Repo, "/", ":", 1)+"#"+itoa(r.Number))
	putFile(t, mark, "Fix the failing checks\n")
	if v := screen(m); !strings.Contains(v, "╰─ "+starting+" ─") || !strings.Contains(v, gPrompt+" Fix the failing checks") ||
		strings.Contains(v, "on its way") || !m.glowing() {
		t.Fatalf("agent-pr's prompt not shown, glowing:\n%s", v)
	}
	m.spawnFor(r, "my own task")
	if v := screen(m); !strings.Contains(v, gPrompt+" my own task") {
		t.Errorf("mine not shown:\n%s", v)
	}
}

// One tool alone is not folded.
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
	got := strings.Join(ui.Uncopied(lines), "\n")
	if want := "\uf5ee Ran 2 commands, read 1 file, used 1 tool, 1 failed · h to show"; !strings.Contains(got, want) {
		t.Errorf("no %q in:\n%s", want, got)
	}
	if strings.Contains(got, "make") || strings.Contains(got, "boom") {
		t.Errorf("folded tools shown:\n%s", got)
	}
	if !strings.Contains(got, "Grep TODO") || !strings.Contains(got, "x.go:1") {
		t.Errorf("a tool alone folded:\n%s", got)
	}
}

// The last prompt and its answer stay as they are; the rest is faint without
// a theme.
func TestTranscriptPastFaint(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	defer func(s, p lipgloss.Style) { theme.Soft, theme.Past = s, p }(theme.Soft, theme.Past)
	theme.Soft, theme.Past = theme.Dim, theme.Dim
	e := func(kind transcript.Kind, text string) transcript.Entry {
		return transcript.Entry{Kind: kind, Text: text}
	}
	turns := transcriptTurns([]transcript.Entry{
		e(transcript.Prompt, "first"), e(transcript.Text, "an `old` answer"),
		e(transcript.Prompt, "second"), e(transcript.Text, "a `step` on the way"),
		entry(transcript.Tool, "Bash", "ls"), entry(transcript.Result, "", "a"),
		entry(transcript.Tool, "Read", "a.go"), entry(transcript.Result, "", "b"),
		e(transcript.Text, "and one more"),
		entry(transcript.Tool, "Grep", "TODO"), entry(transcript.Result, "", "x.go:1"),
		e(transcript.Text, "the `new` one"),
	}, 40, false)
	if len(turns) != 2 {
		t.Fatalf("%d turns, want 2", len(turns))
	}
	for _, l := range append(turns[0], turns[1]...) {
		if l == ui.CardRule {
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

// Earlier turns' prompts and answers are not faint; their tools and what
// they returned are.
func TestPastSaid(t *testing.T) {
	wasPast := theme.Past
	colorsOn(t, termenv.TrueColor)
	defer func() { theme.Past = wasPast }()
	theme.Past = lipgloss.NewStyle().Foreground(lipgloss.Color("#646464"))
	on := "\x1b[38;2;100;100;100m"
	e := entry
	turns := transcriptTurns([]transcript.Entry{
		e(transcript.Prompt, "", "old ask"), e(transcript.Text, "", "old answer"),
		e(transcript.Tool, "Bash", "make"), e(transcript.Result, "", "built"),
		e(transcript.Prompt, "", "new ask"), e(transcript.Text, "", "new answer"),
	}, 60, false)
	for _, l := range append(turns[0], turns[1]...) {
		p := ansi.Strip(l)
		if p == "" || l == ui.CardRule {
			continue
		}
		said, past := strings.Contains(p, "ask") || strings.Contains(p, "answer"), !strings.Contains(p, "new")
		if strings.HasPrefix(l, on) != (said && past) || strings.HasPrefix(l, "\x1b[2m") != !said {
			t.Errorf("%q", l)
		}
	}
	if got := toned("a"+theme.Dim.Render("b")+"c", theme.Past); got != on+"a\x1b[2mb\x1b[0m"+on+"c\x1b[0m" {
		t.Errorf("%q", got)
	}
}

// The last turn's tools sit between its text and what's faint; without a
// theme, faint.
func TestLastCallsSoft(t *testing.T) {
	wasSoft := theme.Soft
	colorsOn(t, termenv.TrueColor)
	defer func() { theme.Soft = wasSoft }()
	e := entry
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
	theme.Soft = lipgloss.NewStyle().Foreground(lipgloss.Color("#646464"))
	on := "\x1b[38;2;100;100;100m"
	for _, open := range []bool{false, true} {
		if l := ui.Uncopied([]string{line(open, "make")})[0]; !strings.Contains(l, on+" make") || strings.Contains(l, "\x1b[2m") {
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
	theme.Soft = theme.Dim
	if l := line(false, "make"); !strings.HasPrefix(l, "\x1b[2m") {
		t.Errorf("no theme: %q", l)
	}
}

// agent-pr ended with no spawn under way (nothing to fix, one already, a
// failure): no egg. A later spawn's egg stays.
func TestSpawnNoneComing(t *testing.T) {
	m, s := demoModel(t)
	s.replies["pr_spawning_now"] = "!"
	pick(t, m, "#4133")
	press(m, "f")
	if n := len(s.called); n < 2 || s.called[n-2] != "pr_spawning_now acme/api#4133" || s.called[n-1] != "pr_agent acme/api#4133" {
		t.Fatalf("its spawn's mark, its agent not checked: %q", s.called)
	}
	if strings.Contains(rowShown(m, m.selected().Key), gAgentSpawning) {
		t.Fatal("egg kept, none coming")
	}

	s.exited = make(chan error) // agent-pr still running
	press(m, "f")
	stale := spawnEndedMsg{key: m.selected().Key, at: m.now.Add(-time.Minute)}
	m.Update(stale)
	if !strings.Contains(rowShown(m, m.selected().Key), gAgentSpawning) {
		t.Fatal("egg dropped by an earlier spawn's end")
	}
}

// Its agent up as agent-pr ends, its row not read again yet: still on its
// way, its Agent tab held.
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

// Its agent up on a checkout, read before the worktree was on its branch:
// the Agent tab held until it's on its own row.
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

// An agent not started shows a red egg; the why is in its Agent tab until x
// dismisses it.
func TestUnspawnedWhy(t *testing.T) {
	m, s := demoModel(t)
	s.replies["pr_spawning_now"] = "!"
	whys := map[string]string{}
	var dismissed []string
	m.readUnspawned = func() map[string]string { return whys }
	m.dismiss = func(pr string) error { dismissed = append(dismissed, pr); delete(whys, pr); return nil }
	pick(t, m, "#4133")
	key := m.selected().Key
	whys["acme/api#4133"] = "Nothing to fix: no conflict"
	press(m, "f")
	if m.eggFor(m.selected()) != eggFailed || !strings.Contains(rowShown(m, key), gAgentSpawning) {
		t.Fatal("no red egg")
	}
	lipgloss.SetColorProfile(termenv.ANSI)
	if line := rowShown(m, key); !strings.Contains(line, strings.TrimSuffix(theme.Red.Render(m.selected().Title[:8]), "\x1b[0m")) {
		t.Errorf("title not red, as its egg: %q", line)
	}
	lipgloss.SetColorProfile(termenv.Ascii)
	press(m, "tab")
	showTab(m, tabAgent) // landed on before it failed, the tab kept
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

	whys["acme/api#4133"] = "Not started: could not fetch"
	m.unspawned = whys
	m.selected().Agent, m.selected().Session = "running", "9"
	if m.eggFor(m.selected()) != noEgg {
		t.Fatal("why told over its agent")
	}
}

// A word longer than the room left (a path) wraps as well, its end in sight.
func TestLongPromptWraps(t *testing.T) {
	m, _ := demoModel(t)
	m.width, m.height = 110, 40
	pick(t, m, "api")
	press(m, "i")
	text := "help me build a tool (similar to /home/tlarrieu/dev/acme-books/app/tasks/maintenance/duplicate_and_send_to_regulator.rb) to test EDI-REQUEST end to end"
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
	if v := screen(m); !strings.Contains(v, "end to end") {
		t.Fatalf("its end out of sight (height %d):\n%s", m.ask.Input.Height(), v)
	}
}

// ga picks the assignee among the team's members: me first, then No one,
// then the others by name. Saved at once on its row; the trackers asked
// again.
func TestAssignTicket(t *testing.T) {
	m, s := demoModel(t)
	s.replies["linear_members"] = "u2\tBob Durand\t-\nu1\tTom Me\tyes\nu3\tAlice Martin\t-\n"
	alicesTicket(t, m)
	press(m, "a")
	if m.picker == nil || s.lastOf("linear_members") != "linear_members Invoicing" {
		t.Fatalf("no picker: %q %q", m.note, s.called)
	}
	frame := screen(m)
	order := []string{glyphs.Assignee + " Tom Me", glyphs.Unassigned + " No one", glyphs.Assignee + " Alice Martin  assigned", glyphs.Assignee + " Bob Durand"}
	if got := picked(m); got != "Tom Me" {
		t.Errorf("the cursor on %q", got)
	}
	inOrder(t, frame, order...)
	press(m, "enter")
	if s.lastOf("linear_save") != `linear_save INV-33 {"assignee":"me"}` || s.last(s.reran) != "linear-projects --ticket INV-33 linear-issues" {
		t.Fatalf("not assigned: %q %q", s.called, s.reran)
	}
	if r := m.selected(); r.Ticket.Assignee != "me" || r.Faded {
		t.Errorf("not mine on its row: %+v", r.Ticket)
	}
	m.setRows(m.rows, m.status, false)
	n := len(s.called)
	press(m, "a")
	if len(s.called) != n || picked(m) != "No one" {
		t.Fatalf("mine: not on No one, or read again: %q\n%s", s.called, screen(m))
	}
	press(m, "enter")
	if s.lastOf("linear_save") != `linear_save INV-33 {"assignee":null}` || m.selected().Ticket.Assignee != "" || !m.selected().Italic {
		t.Errorf("not unassigned: %q %+v", s.called, m.selected().Ticket)
	}
	press(m, "a", "down", "down", "down", "enter")
	if r := m.selected(); s.lastOf("linear_save") != `linear_save INV-33 {"assignee":"u2"}` || r.Ticket.Assignee != "Bob Durand" || !r.Faded || r.Italic {
		t.Errorf("not Bob's: %q %+v", s.called, r.Ticket)
	}
	n = len(s.called)
	press(m, "a", "down", "down", "down", "enter")
	if len(s.called) != n || m.picker != nil {
		t.Errorf("saved as it was: %q", s.called)
	}
	press(m, "g", "b")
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

// ga on a pull request lists the organization's teams and people, mine
// first, the others found by typing, a team by its slug. Only mine show at
// once; the rest are read behind.
func TestRequestReviews(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_people"] = "team\tinvoicing\tInvoicing\tmine\nteam\tplatform\tPlatform\t-\nteam\tbilling-back-end-only\tBilling - Back-End only\tmine\n" +
		"user\tme1\tMe Myself\tme\t-\nuser\tbob\tBob\tteammate\t-\nuser\trobo\trobo\tteammate\tbot\nuser\tzoe\tZoé Far\t-\t-\nuser\tyann\tyann\t-\t-\n"
	s.replies["github_review_requests"] = "user:bob\nuser:out\n" // out: no longer of the organization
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
	want := []string{glyphs.Telescope + "   " + ui.TermsHint, "reviewers on acme/api#4127 · pick several",
		"Teams", glyphs.Hexagon + " Invoicing", glyphs.Hexagon + " Billing - Back-End only",
		"People", glyphs.HexagonChecked + " Bob", glyphs.HexagonChecked + " out", "Bots", glyphs.Hexagon + " robo",
		"type to find 3 others"}
	if strings.Join(shown, "\n") != strings.Join(want, "\n") {
		t.Errorf("not as listed:\n%s", frame)
	}
	press(m, "down", "down", "tab")
	for _, k := range "plat" {
		press(m, string(k))
	}
	press(m, "tab")
	for range "plat" {
		press(m, "backspace")
	}
	for _, k := range "billing-back" {
		press(m, string(k))
	}
	if frame := screen(m); !strings.Contains(frame, glyphs.Hexagon+" Billing - Back-End only") {
		t.Fatalf("a team not found by its slug:\n%s", frame)
	}
	for range "billing-back" {
		press(m, "backspace")
	}
	for _, k := range "zoe" {
		press(m, string(k))
	}
	if frame := screen(m); !strings.Contains(frame, glyphs.Hexagon+" Zoé Far  zoe") {
		t.Fatalf("not found typing:\n%s", frame)
	}
	for _, k := range " far" { // a space: typed, nothing checked
		press(m, string(k))
	}
	if frame := screen(m); !strings.Contains(frame, glyphs.Hexagon+" Zoé Far") || !strings.Contains(frame, "zoe far") {
		t.Fatalf("space not typed:\n%s", frame)
	}
	press(m, "tab", "enter")
	if got := s.last(s.called); got != "github_request_reviews acme/api 4127 team:platform,user:zoe user:bob" {
		t.Fatalf("not requested: %q", s.called)
	}
	if got := s.last(s.told); !strings.HasSuffix(got, "#4127: review requested from Platform, Zoé Far") { // those added alone
		t.Errorf("note %q", got)
	}
	press(m, "a", "down", "down", "tab", "enter")
	if got := s.last(s.told); !strings.HasSuffix(got, "#4127: review no longer requested from Bob") {
		t.Errorf("one removed: note %q", got)
	}
	n := len(s.called)
	press(m, "a", "enter")
	if s.last(s.called) != "github_review_requests acme/api 4127" || len(s.called) != n+1 {
		t.Errorf("saved with nothing changed, or read again: %q", s.called[n:])
	}
}

// gl picks the team's labels, its own checked; those checked are added,
// those unchecked removed.
func TestLabelTicket(t *testing.T) {
	m, s := demoModel(t)
	s.replies["linear_labels"] = "Backend\nBug\nFeature\nFrontend\n"
	alicesTicket(t, m)
	press(m, "l")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	if s.lastOf("linear_labels") != "linear_labels Invoicing" {
		t.Errorf("not its team's labels: %q", s.called)
	}
	frame := screen(m)
	if !strings.Contains(frame, glyphs.HexagonChecked+" Backend") || !strings.Contains(frame, glyphs.HexagonChecked+" Feature") {
		t.Errorf("its labels not checked:\n%s", frame)
	}
	if strings.Contains(frame, "Bug") || !strings.Contains(frame, "type to find 2 others") {
		t.Errorf("unused labels listed:\n%s", frame)
	}
	press(m, "down", "tab")
	for _, k := range "front" {
		press(m, string(k))
	}
	if frame := screen(m); !strings.Contains(frame, glyphs.Hexagon+" Frontend") {
		t.Errorf("not found typing:\n%s", frame)
	}
	press(m, "tab", "enter")
	if s.lastOf("linear_save") != `linear_save INV-33 {"addLabels":["Frontend"],"removeLabels":["Feature"]}` {
		t.Fatalf("labels not saved: %q", s.called)
	}
	if got := strings.Join(m.selected().Ticket.Labels, ","); got != "Backend,Frontend" {
		t.Errorf("on its row: %q", got)
	}
	n := len(s.called)
	press(m, "l", "enter")
	if len(s.called) != n || m.picker == nil {
		t.Errorf("enter with nothing changed: saved, read again %q, or closed", s.called)
	}
	typed(m, "backend") // the one shown, unchecked: it'd move from under the cursor
	press(m, "tab", "tab", "enter")
	if len(s.called) != n || m.picker == nil {
		t.Errorf("enter, toggled back: saved %q, or closed", s.called)
	}
}

// A team's labels kept on disk show at once; older than listsFresh, they're
// read again behind.
func TestLabelsKept(t *testing.T) {
	dir := t.TempDir()
	m, s := demoModel(t)
	m.listsDir = dir
	s.replies["linear_labels"] = "Backend\nFeature\n"
	alicesTicket(t, m)
	press(m, "l", "esc")
	if data, _ := os.ReadFile(filepath.Join(dir, "labels", "Invoicing")); string(data) != "Backend\nFeature\n" {
		t.Fatalf("not kept: %q", data)
	}
	m, s = demoModel(t)
	m.listsDir = dir
	alicesTicket(t, m)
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
	alicesTicket(t, m)
	press(m, "l")
	if m.picker == nil || len(m.syncing) != 0 {
		t.Fatalf("no picker at once, the labels kept old: %q", m.note)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "labels", "Invoicing")); s.lastOf("linear_labels") != "linear_labels Invoicing" ||
		string(data) != "Backend\nBug\nFeature\n" {
		t.Errorf("not read again, kept: %q %q", s.called, data)
	}
}

// gm picks another project of mine, or none; the row moves there at once.
func TestMoveTicket(t *testing.T) {
	m, s := demoModel(t)
	alicesTicket(t, m)
	press(m, "P")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	frame := screen(m)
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
	press(m, "g", "b")
	pickKey(t, m, "linear:INV-12")
	press(m, "P")
	if m.picker == nil {
		t.Fatalf("no picker in the stages' view: %q", m.note)
	}
	frame = screen(m)
	if !strings.Contains(frame, "project for INV-12 · from E-invoicing") || slices.Contains(pickable(m), "E-invoicing") {
		t.Errorf("its own project to pick:\n%s", frame)
	}
}

// gs picks the status among the team's, in Linear's order; saved on its row
// at once.
func TestTicketStatus(t *testing.T) {
	m, s := demoModel(t)
	s.replies["linear_states"] = "s1\tBacklog\tbacklog\ns2\tTodo\tunstarted\ns3\tIn Progress\tstarted\n" +
		"s4\tOn Hold\tstarted\ns5\tIn Review\tstarted\ns6\tDone\tcompleted\ns7\tCanceled\tcanceled\n"
	alicesTicket(t, m)
	press(m, "s")
	if m.picker == nil || s.lastOf("linear_states") != "linear_states Invoicing" {
		t.Fatalf("no picker: %q %q", m.note, s.called)
	}
	frame := screen(m)
	wantIn(t, frame, gTicketBacklog+" Backlog", gTicketTodo+" Todo  now",
		gTicketHold+" On Hold", gTicketReview+" In Review", gTicketDone+" Done")
	press(m, "enter")
	if m.picker != nil || strings.HasPrefix(s.last(s.called), "linear_save") {
		t.Fatalf("its own status saved: %q", s.called)
	}
	press(m, "s", "down", "down", "enter")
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

// gp picks the priority in Linear's order, none first; saved on its row at
// once.
func TestTicketPriority(t *testing.T) {
	m, s := demoModel(t)
	alicesTicket(t, m)
	press(m, "p")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	frame := screen(m)
	order := []string{"No priority", "Urgent", glyphs.High + " High  now", "Medium", "Low"}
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
	press(m, "up", "enter")
	if s.lastOf("linear_save") != `linear_save INV-33 {"priority":1}` {
		t.Fatalf("not saved: %q", s.called)
	}
	if r := m.selected(); r.Ticket.Priority != 1 || r.Review != "URGENT" {
		t.Errorf("on its row: %+v %q", r.Ticket, r.Review)
	}
}

// Entering the projects' view asks nothing; linear-projects is polled
// behind.
func TestProjectsNotRefreshed(t *testing.T) {
	m, s := demoModel(t)
	press(m, "g", "b")
	if m.mode != projectsMode || len(s.reran) != 0 || m.refreshing {
		t.Fatalf("mode %v, reran %q, refreshing %v", m.mode, s.reran, m.refreshing)
	}
}

// At start each team's lists are read behind, unless kept and holding; r
// reads them all again.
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
	// r reads them again even if kept: a team's members change.
	s.replies["linear_members"] = "u1\tTom Me\tyes\nu2\tBob\t-\n"
	drain(m, m.refreshAll())
	members, _ = os.ReadFile(filepath.Join(dir, "members", "Invoicing"))
	if !strings.Contains(strings.Join(s.called, ","), "linear_members Invoicing") || !strings.Contains(string(members), "Bob") {
		t.Errorf("r: not read again: %q %q", s.called, members)
	}
}

// Its mark and edit show in both views, busy from either.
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

// A failing row refresh releases its row; its details are fetched again.
func TestRowRefreshFailure(t *testing.T) {
	m, s := demoModel(t)
	s.replies["queue_concerns"] = ""
	m.refresh = func(trackers ...string) tea.Cmd {
		s.reran = append(s.reran, strings.Join(trackers, " "))
		return func() tea.Msg { return refreshedMsg{failed: []string{"merge-queue"}} }
	}
	resize(m, splitMin-1, 30)
	pick(t, m, "#4102")
	r := m.selected()
	d := m.details[detailKey(r)]
	d.static, d.at = false, time.Now()
	pressMerge(m)
	if len(s.failed) == 0 || !strings.Contains(s.last(s.failed), "not refreshed (merge-queue failed)") || len(m.syncing) != 0 {
		t.Fatalf("note %q, syncing %v", s.last(s.failed), m.syncing)
	}
	if !d.old {
		t.Error("its details not gone stale")
	}
}

// Other rows stay free meanwhile.
func TestStopOnItsRow(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "agent:1")
	r := m.selected()
	m.sh = func(fn string, args ...string) (string, error) {
		s.called = append(s.called, fn+" "+strings.Join(args, " "))
		select {}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if m.syncing[syncKey(r)] != 1 || shown(m, "Closing") {
		t.Fatalf("syncing %v\n%s", m.syncing, screen(m))
	}
	pickKey(t, m, "pr:acme/api#4127")
	press(m, "o")
	if s.last(s.focused) == "" && len(s.ran) == 0 {
		t.Error("another row blocked")
	}
}

// Settings edited: every tracker reruns, once at a time.
func TestSettingsRefresh(t *testing.T) {
	m, s := demoModel(t)
	_, cmd := m.Update(settingsMsg{})
	if !m.refreshing {
		t.Fatal("not refreshing")
	}
	// the trackers under way may have read them before
	m.Update(settingsMsg{})
	if len(s.reran) != 1 {
		t.Fatalf("refreshed twice at once: %q", s.reran)
	}
	drain(m, cmd)
	if len(s.reran) != 2 || !strings.Contains(s.reran[1], "linear-issues") || m.refreshing {
		t.Fatalf("reran %q, refreshing %v", s.reran, m.refreshing)
	}
}

func TestCountOpenTickets(t *testing.T) {
	m, _ := demoModel(t)
	press(m, "g", "b")
	for _, line := range strings.Split(screen(m), "\n") {
		if strings.Contains(line, "E-invoicing") {
			if !strings.Contains(line, glyphs.Count(2)) {
				t.Errorf("E-invoicing counted: %q", line)
			}
			return
		}
	}
	t.Fatal("no E-invoicing section")
}

func TestCardBox(t *testing.T) {
	got := ui.CardBox([]string{"ab", "c"}, 8)
	want := []string{"╭──────╮", "│ ab   │", "│ c    │", "╰──────╯"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("box %q, want %q", got, want)
	}
}

// ga on a Sentry issue lists users, then teams (picked by id). Picked:
// assigned in Sentry, on its row at once, sentry-issues rerun.
func TestAssignIssue(t *testing.T) {
	m, s := demoModel(t)
	s.replies["sentry_assignees"] = "user:9\tTom Me\tyes\nuser:2\tBob Durand\t-\nuser:3\tAlice Martin\t-\nteam:7\t#payments\t-\n"
	pick(t, m, "API-2Z1")
	press(m, "a")
	if m.picker == nil || s.last(s.called) != "sentry_assignees "+sentryList {
		t.Fatalf("no picker: %q %q", m.note, s.called)
	}
	frame := screen(m)
	if got := picked(m); got != "Tom Me" {
		t.Errorf("the cursor on %q", got)
	}
	inOrder(t, frame, glyphs.Assignee+" Tom Me", glyphs.Unassigned+" No one", "Alice Martin", "Bob Durand",
		gReviewTeam+" #payments  assigned")
	press(m, "enter")
	if s.last(s.called) != `sentry_update 103 {"assignedTo":"user:9"}` || s.last(s.reran) != "sentry-issues" || m.selected().Issue.Assignee != "me" {
		t.Fatalf("not mine: %q %q %+v", s.called, s.reran, m.selected().Issue)
	}
	press(m, "a", "enter")
	if s.last(s.called) != `sentry_update 103 {"assignedTo":""}` || m.selected().Issue.Assignee != "" {
		t.Fatalf("not no one's: %q %+v", s.called, m.selected().Issue)
	}
	// A team is assigned by its id; its slug shows on the row.
	press(m, "a", "p", "a", "y", "enter")
	if s.last(s.called) != `sentry_update 103 {"assignedTo":"team:7"}` || m.selected().Issue.Assignee != "#payments" {
		t.Errorf("not the team's: %q %+v", s.called, m.selected().Issue)
	}
}

// gs: resolved, or archived until it happens some more times; sentry-issues
// reruns.
func TestIssueStatus(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "API-2Z1")
	press(m, "s")
	frame := screen(m)
	if got := picked(m); got != "Resolve" {
		t.Errorf("the cursor on %q", got)
	}
	inOrder(t, frame, gTicketDone+" Resolve", "Resolve in the next release", "Archive until it escalates",
		"Archive until it happens 10 more times", "Archive until it happens 1000 more times", "Archive forever")
	press(m, "down", "down", "enter")
	r := m.selected()
	if s.last(s.called) != `sentry_update 103 {"status":"ignored","substatus":"archived_until_escalating"}` ||
		s.last(s.reran) != "sentry-issues" || !r.Faded {
		t.Errorf("not archived: %q %q faded %v", s.called, s.reran, r.Faded)
	}
	press(m, "s", "down", "down", "down", "down", "enter")
	if want := `sentry_update 103 {"status":"ignored","statusDetails":{"ignoreCount":100},"substatus":"archived_until_condition_met"}`; s.last(s.called) != want {
		t.Errorf("not until 100 more: %q", s.called)
	}
}

// A list read behind runs once at a time (some take 20 seconds); ga waits on
// it rather than starting its own.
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

// space acknowledges a pull request's open comments and threads, or reopens
// those acknowledged when none are open.
func TestAcknowledge(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "#4127")
	s.replies["github_acknowledge"] = "acknowledged 2"
	press(m, " ")
	if !strings.HasPrefix(s.last(s.called), "github_acknowledge acme/api 4127 ") || s.last(s.reran) != "merge-queue --pr acme/api#4127" ||
		!strings.Contains(s.last(s.told), "2 comments acknowledged") {
		t.Fatalf("called %q, reran %q, said %q", s.called, s.reran, s.last(s.told))
	}
	s.replies["github_acknowledge"] = "acknowledged 1 1"
	m.selected().Threads = 1 // said since
	press(m, " ")
	if !strings.Contains(s.last(s.told), "1 comment, 1 thread acknowledged") {
		t.Errorf("a comment and a thread: said %q", s.last(s.told))
	}
	s.replies["github_acknowledge"] = "acknowledged 0 2"
	m.selected().Threads = 2
	press(m, " ")
	if !strings.Contains(s.last(s.told), ": 2 threads acknowledged") {
		t.Errorf("threads alone: said %q", s.last(s.told))
	}
	s.replies["github_acknowledge"] = "unacknowledged 1"
	pick(t, m, "#4120")
	press(m, " ")
	if s.last(s.reran) != "review-queue" || !strings.Contains(s.last(s.told), "1 acknowledgement undone") {
		t.Fatalf("reran %q, said %q", s.reran, s.last(s.told))
	}
	n := len(s.reran)
	s.replies["github_acknowledge"] = ""
	press(m, " ")
	if len(s.reran) != n || !strings.Contains(m.note, "nothing to acknowledge") {
		t.Errorf("nothing to acknowledge: reran %q, said %q", s.reran[n:], m.note)
	}
}

// Its row's icons and its news at once, before GitHub's asked: acknowledged,
// open again, and taken back should it fail
func TestAcknowledgeAtOnce(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "#4127")
	r := m.selected()
	d := m.details[detailKey(r)]
	open := d.open(false)
	r.Threads, r.Comments = open[0], open[1]
	news := m.newsOf(r).count()
	if open != [2]int{1, 2} || news != 2 {
		t.Fatalf("open %v, %d news", open, news)
	}
	is := func(when string, want [2]int, told int) {
		t.Helper()
		if got := [2]int{r.Threads, r.Comments}; got != want || m.newsOf(r).count() != told {
			t.Errorf("%s: %v on its row, want %v; %d news, want %d", when, got, want, m.newsOf(r).count(), told)
		}
	}
	s.replies["github_acknowledge"] = "!no network"
	cmd := m.acknowledge(r)
	is("failing, not told yet", [2]int{}, 0)
	drain(m, cmd)
	is("failed", open, news)
	if len(m.edits) != 0 {
		t.Error("failed: held still")
	}

	s.replies["github_acknowledge"] = "acknowledged 2 1"
	cmd = m.acknowledge(r)
	is("acknowledged", [2]int{}, 0)
	drain(m, cmd)
	is("acknowledged, told", [2]int{}, 0)

	s.replies["github_unacknowledge"] = "unacknowledged 3"
	n := s.times("github_acknowledge")
	cmd = m.acknowledge(r)
	is("open again", open, news)
	drain(m, cmd)
	is("open again, told", open, news)
	if s.times("github_acknowledge") != n || !strings.Contains(s.last(s.told), "3 acknowledgements undone") {
		t.Errorf("called %q, told %q", s.called, s.last(s.told))
	}
}

// space on a ticket: its threads waiting on me acknowledged at once, then open
// again; put back should it fail. Done, talked about since: its latest comment.
// Nothing said: nothing called.
func TestAcknowledgeTalk(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "INV-31")
	waits := func() int { return m.newsOf(m.selected()).ticket.threads }
	for _, c := range []struct {
		reply, called string
		left          int
	}{{"!full", "linear_acknowledge INV-31 c2", 1}, {"", "linear_acknowledge INV-31 c2", 0},
		{"!full", "linear_unacknowledge INV-31 c1 c2", 0}, {"", "linear_unacknowledge INV-31 c1 c2", 1}} {
		s.replies["linear_acknowledge"], s.replies["linear_unacknowledge"] = c.reply, c.reply
		was := waits()
		cmd := m.edit(" ", m.selected())
		if waits() == was {
			t.Errorf("%+v: not at once", c)
		}
		if drain(m, cmd); s.times(c.called) == 0 || waits() != c.left {
			t.Errorf("%+v: %d waiting, called %q", c, waits(), s.called)
		}
	}
	m.tickets["INV-31"].Comments = nil
	n := len(s.called)
	press(m, " ")
	if len(s.called) != n || !strings.Contains(m.note, "INV-31: nothing to acknowledge") {
		t.Fatalf("nothing to acknowledge: called %q, said %q", s.called[n:], m.note)
	}
	r := m.selected()
	r.Ticket.Type, r.Ticket.Talk = "completed", "c9"
	press(m, " ")
	if s.last(s.called) != "linear_acknowledge INV-31 c9" || s.last(s.reran) != "linear-issues" ||
		!strings.Contains(s.last(s.told), "INV-31: acknowledged") {
		t.Fatalf("called %q, reran %q, said %q", s.called, s.reran, s.last(s.told))
	}
	for _, r := range m.rows {
		if r.Key == "linear:INV-31" && (r.Ticket.Talk != "" || !closedTicket(r)) {
			t.Errorf("told still, or not closed again: %+v", r.Ticket)
		}
	}
}

// A late result does not replace a dialog opened meanwhile; it's told ready
// instead.
func TestLateDialog(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "#4127")
	pressStatus(m, "close")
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

// Its details and job logs go; the others stay.
func TestForget(t *testing.T) {
	m, _ := demoModel(t)
	m.details["pr:acme/api#4127"].Checks = append(m.details["pr:acme/api#4127"].Checks, pullrequest.Check{URL: "https://kept/job/1"})
	m.details["pr:gone/repo#1"] = &detail{Details: pullrequest.Details{Checks: []pullrequest.Check{{URL: "https://gone/job/2"}}}}
	m.jobLogs = map[string][]pullrequest.LogLine{"https://kept/job/1": {}, "https://gone/job/2": {}}
	m.flash = map[string]time.Time{"old": m.now.Add(-time.Second)}
	m.setRows(m.rows, m.status, true)
	if m.details["pr:gone/repo#1"] != nil || m.jobLogs["https://gone/job/2"] != nil || len(m.flash) != 0 {
		t.Errorf("not forgotten: %v %v %v", m.details["pr:gone/repo#1"], m.jobLogs, m.flash)
	}
	if m.details["pr:acme/api#4127"] == nil || m.jobLogs["https://kept/job/1"] == nil || m.tickets["INV-31"] == nil {
		t.Error("a listed row's forgotten")
	}
}

// s on my pull request opens its lifecycle picker, the cursor on the next
// sensible step; what can't be done now is dimmed, why said when picked.
// Draft and ready apply at once; closing asks first.
func TestPRStatus(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "#4127")
	items := func() (out []string) {
		for _, it := range m.picker.Items {
			l := it.Label
			if it.Note != "" {
				l += " (" + it.Note + ")"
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
	if m.picker.Items[m.picker.Sel].Label != "Merge when ready" {
		t.Errorf("cursor on %q", m.picker.Items[m.picker.Sel].Label)
	}
	m.picker.Sel = 1
	n := len(s.called)
	press(m, "enter")
	if m.picker != nil || len(s.called) != n {
		t.Fatalf("now picked: %q", s.called[n:])
	}
	pressStatus(m, "draft")
	if m.confirm != nil || s.last(s.called) != "github_ready acme/api 4127 undo" || s.last(s.reran) != "merge-queue --pr acme/api#4127" {
		t.Fatalf("confirm %v, called %q, reran %q", m.confirm, s.called, s.reran)
	}
	m.Update(syncedMsg{key: "pr:acme/api#4127"})

	r := m.selected()
	r.Draft = true
	press(m, "s")
	if got, want := strings.Join(items(), "|"), "Draft (now)|Ready for review|Merge when ready (a draft: ready for review first)|Close"; got != want {
		t.Fatalf("draft: items %q, want %q", got, want)
	}
	if m.picker.Items[m.picker.Sel].Label != "Ready for review" {
		t.Errorf("draft: cursor on %q", m.picker.Items[m.picker.Sel].Label)
	}
	m.picker.Sel = 2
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

	pressStatus(m, "close")
	if m.confirm == nil || !shown(m, "Close it") {
		t.Fatal("not asked to close it")
	}
	press(m, "y")
	if s.last(s.called) != "github_close acme/api 4127" {
		t.Fatalf("called %q", s.last(s.called))
	}
	m.Update(syncedMsg{key: "pr:acme/api#4127"})
	press(m, "s")
	if got, want := strings.Join(items(), "|"), "Closed (now)|Reopen"; got != want || m.picker.Items[m.picker.Sel].Label != "Reopen" {
		t.Fatalf("closed: items %q, want %q (cursor %d)", got, want, m.picker.Sel)
	}
	press(m, "esc")
	pressStatus(m, "reopen")
	if m.confirm != nil || s.last(s.called) != "github_close acme/api 4127 reopen" {
		t.Fatalf("reopen: confirm %v, called %q", m.confirm, s.last(s.called))
	}

	pick(t, m, "#4102")
	press(m, "s")
	want := "Draft (in the merge queue: leave it first)|Ready for review (in the merge queue: leave it first)|Leave the merge queue|Close"
	if got := strings.Join(items(), "|"); got != want || m.picker.Items[m.picker.Sel].Label != "Leave the merge queue" {
		t.Fatalf("queued: items %q, want %q (cursor %d)", got, want, m.picker.Sel)
	}
	press(m, "esc")

	n = len(s.called)
	for _, label := range []string{"#4120", "#970", "#4090"} {
		pick(t, m, label)
		press(m, "s")
		if m.picker != nil || m.confirm != nil || len(s.called) != n || !strings.Contains(m.note, "someone else's") && !strings.Contains(m.note, "merged") {
			t.Errorf("%s: picker or asked, called %q, note %q", label, s.called[n:], m.note)
		}
	}
}

// The merge queue's dialog shows the comments not hidden, each as a card, as
// the Activity tab draws them.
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
	wantIn(t, v, "Its CI fails", "╭", "vincsb approved", "handling both components", "╰", "Add to the merge queue anyway?")
	if strings.Contains(v, `"author"`) || strings.Contains(v, "not hidden") {
		t.Errorf("its JSON, or how many, shown:\n%s", v)
	}
}

// An agent (linear.agents) is offered after No one; picked, the ticket is
// delegated to it.
func TestDelegateTicket(t *testing.T) {
	m, s := demoModel(t)
	s.replies["linear_members"] = "u2\tBob Durand\t-\nu1\tTom Me\tyes\nu9\tJeanClaude\tagent\n"
	alicesTicket(t, m)
	press(m, "a")
	frame := screen(m)
	inOrder(t, frame, "No one", gAppUser+" JeanClaude  agent", glyphs.Assignee+" Bob Durand")
	press(m, "down", "down", "enter")
	if s.lastOf("linear_save") != `linear_save INV-33 {"delegate":"u9"}` {
		t.Fatalf("not delegated: %q", s.called)
	}
	r := m.selected()
	if r.Ticket.Assignee != "Alice Martin" || r.Ticket.Delegate != "JeanClaude" {
		t.Fatalf("not delegated on its row, or its assignee changed: %+v", r.Ticket)
	}
	if row := ansi.Strip(m.row(r, m.measure(), 160, false)); strings.Count(row, gAppUser) != 1 || strings.Index(row, gAppUser+" ") > strings.Index(row, r.Title) {
		t.Errorf("no delegate on its row: %q", row)
	}
	press(m, "tab")
	if v := screen(m); !strings.Contains(v, gAppUser+" JeanClaude") {
		t.Errorf("no delegate in the Ticket tab:\n%s", v)
	}
	r.Ticket.Session, r.Ticket.SessionAt = "running", m.now.Add(-4*time.Minute)
	m.gen++
	if v := screen(m); !strings.Contains(v, gAppUser+" JeanClaude running 4m") {
		t.Errorf("not running:\n%s", v)
	}
	r.Ticket.Session, r.Ticket.SessionAt = "done", m.now.Add(-2*time.Hour)
	m.gen++
	if v := screen(m); !strings.Contains(v, gAppUser+" JeanClaude done 2h ago") {
		t.Errorf("not done:\n%s", v)
	}
	if sessionStyle("running").Render("x") != agentFaces["running"].style.Render("x") {
		t.Error("running: not in a running agent's color")
	}
}

// A card each turn: the prompt, a rule under it, then its answer; no blank
// line at their ends. What came before a prompt is a card of its own.
func TestTranscriptCards(t *testing.T) {
	e := func(kind transcript.Kind, text string) transcript.Entry {
		return transcript.Entry{Kind: kind, Text: text}
	}
	got := plainText(renderTranscript([]transcript.Entry{
		e(transcript.Text, "resumed"),
		e(transcript.Prompt, "first"), e(transcript.Text, "an answer"),
		{Kind: transcript.Tool, Name: "Grep", Text: "TODO"}, {Kind: transcript.Result, Text: "x.go:1"},
		e(transcript.Prompt, "second"),
	}, 30))
	want := strings.Join([]string{
		"╭────────────────────────────╮",
		"│ \uf5ee resumed                  │",
		"╰────────────────────────────╯",
		"╭────────────────────────────╮",
		"│ " + gPrompt + " first                    │",
		"├────────────────────────────┤",
		"│ \uf5ee an answer                │",
		"│                            │",
		"│ \uf5f6 Grep TODO                │",
		"│ ╰─ x.go:1                  │",
		"╰────────────────────────────╯",
		"╭────────────────────────────╮",
		"│ " + gPrompt + " second                   │",
		"╰────────────────────────────╯",
	}, "\n")
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// x deletes a backup, once confirmed: told at once, back should it fail
func TestDeleteBackup(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
	pick(t, m, "api-4")
	r := m.selected()
	r.Backup, r.Redone, r.Tip, r.Branch, r.Home, r.Ahead = true, true, "0123456789abcdef", "tl/backup", "/c/api", 1
	r.Session, r.Agent, r.Title = "", "", "tl/backup (leftover backup)"
	if got := m.marks(r, false, plainly, 0); !strings.Contains(got, gLeftover) || strings.Contains(got, glyphs.Unpushed) {
		t.Errorf("marks %q", got)
	}
	press(m, "x")
	if m.confirm == nil || !strings.Contains(m.View(), "were redone") || strings.Contains(m.View(), "Not all") {
		t.Fatalf("not asked:\n%s", m.View())
	}
	press(m, "n")
	if s.lastOf("work_delete_branch") != "" {
		t.Fatal("deleted unasked")
	}
	s.replies["work_delete_branch"] = "!it moved since"
	press(m, "x", "y")
	if r = m.selected(); len(s.failed) == 0 || !r.Redone || r.Tip == "" {
		t.Errorf("failed: told %q, row %+v", s.failed, r)
	}
	r.Redone = false
	press(m, "x")
	if !strings.Contains(m.View(), "Not all") {
		t.Error("not warned")
	}
	delete(s.replies, "work_delete_branch")
	cmd := m.confirm.onYes()
	if r = m.selected(); r.Title != "tl/backup (deleted)" || r.Tip != "" {
		t.Errorf("not at once: %+v", r)
	}
	msgsOf(cmd)
	if got := s.lastOf("work_delete_branch"); got != "work_delete_branch /c/api tl/backup 0123456789abcdef" {
		t.Errorf("ran %q", got)
	}
}

// p on my pull request: its agent pushes and resolves what it addressed; on
// someone else's, or with nothing to commit or push, nothing runs.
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

// When an action is over, the row's details are fetched at once, not after
// the trackers.
func TestDoneFetchesAtOnce(t *testing.T) {
	m, s := demoOn(t, "pr:acme/api#4127", tabActivity)
	r := m.selected()
	m.details[detailKey(r)].static = false
	m.refresh = func(...string) tea.Cmd { return func() tea.Msg { select {} } } // never over
	n := len(s.called)
	_, cmd := m.Update(doneMsg{key: syncKey(r), rerun: []string{"merge-queue --pr acme/api#4127"}})
	drain(m, cmd)
	if !strings.Contains(strings.Join(s.called[n:], "|"), "github_pr_details acme/api 4127") {
		t.Errorf("details not fetched while the trackers run: %q", s.called[n:])
	}
}

// i on an agent's row, the cursor moved off before its place is known: the
// prompt goes to that agent from a dialog.
func TestPromptMovedOff(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "api")
	r := m.selected()
	pick(t, m, "web")
	m.Update(promptPlan{row: r, session: r.Session, dir: t.TempDir()})
	if m.ask == nil || ansi.Strip(m.ask.lead) != "agent on " || m.ask.live == nil {
		t.Fatalf("no prompt for its agent: %+v", m.ask)
	}
	if v := screen(m); !strings.Contains(v, gAgents+"  a prompt, or /skill") || strings.Contains(v, "❯") {
		t.Errorf("not the agents' glyph before it:\n%s", v)
	}
}
