package main

import (
	"deck/agentd/wire"
	"deck/glyphs"
	"deck/source"
	"deck/transcript"
	"deck/turns"
	"deck/ui"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// liveModel: the demo on the agent's row, its Agent tab shown, its agent
// one of the daemon's (its state file says so), watched
func liveModel(t *testing.T) (*model, *stubs, *liveAgent) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	_ = os.MkdirAll(source.AgentsDir(), 0o755)
	_ = os.WriteFile(filepath.Join(source.AgentsDir(), "1"), []byte("running 1 0 - - - p /none 0 - - - claude - yes\n"), 0o644)
	m, s := demoModel(t)
	resize(m, 160, 40)
	pick(t, m, "api")
	showTab(m, tabAgent)
	m.live = &liveAgent{session: "1", events: make(chan wire.Event), quit: func() {}}
	m.logs["1"] = &agentLog{entries: []transcript.Entry{{Kind: transcript.Prompt, Text: "Tell me"}}}
	return m, s, m.live
}

func events(m *model, l *liveAgent, e ...wire.Event) string {
	m.Update(liveMsg{l: l, events: e})
	return screen(m)
}

// What it's writing, as it does; whole, still there until its transcript
// has it: then once, from there
func TestLiveText(t *testing.T) {
	m, _, l := liveModel(t)
	if v := events(m, l, wire.Event{Kind: wire.State, State: "running"}); !strings.Contains(v, glyphs.Prompt+" Tell me") {
		t.Fatalf("nothing said yet:\n%s", v)
	}
	v := events(m, l, wire.Event{Kind: wire.Delta, Text: "The light"}, wire.Event{Kind: wire.Delta, Text: "house \x1b[31mstood"},
		wire.Event{Kind: wire.Delta, Text: "SUBAGENT", Parent: "t1"})
	if !strings.Contains(v, "\uf5ee The lighthouse [31mstood") || strings.Count(v, glyphs.Prompt+" Tell me") != 1 || strings.Contains(v, "SUBAGENT") {
		t.Errorf("writing:\n%s", v)
	}
	v = events(m, l, wire.Event{Kind: wire.Message, Text: "The lighthouse stood."}, wire.Event{Kind: wire.Delta, Text: "Then"})
	if !strings.Contains(v, "\uf5ee The lighthouse stood.") || !strings.Contains(v, "\uf5ee Then") {
		t.Errorf("whole, the next begun:\n%s", v)
	}
	m.Update(transcriptMsg{session: "1", size: 9, end: 9, appended: true, entries: []transcript.Entry{{Kind: transcript.Text, Text: "The lighthouse stood."}}})
	if v = screen(m); strings.Count(v, "The lighthouse stood.") != 1 || !strings.Contains(v, "\uf5ee Then") {
		t.Errorf("read since:\n%s", v)
	}
	// (told after its transcript was read with it: not twice)
	if v = events(m, l, wire.Event{Kind: wire.Message, Text: "The lighthouse stood."}); strings.Count(v, "The lighthouse stood.") != 1 {
		t.Errorf("read before told:\n%s", v)
	}
	// Interrupted, its words lost: gone too
	v = events(m, l, wire.Event{Kind: wire.Delta, Text: "Half a"}, wire.Event{Kind: wire.Over, Interrupted: true}, wire.Event{Kind: wire.State, State: "idle"})
	if strings.Contains(v, "Half a") {
		t.Errorf("interrupted:\n%s", v)
	}
	// Another watched since: not heard
	if v = events(m, &liveAgent{session: "2"}, wire.Event{Kind: wire.Delta, Text: "stray"}); strings.Contains(v, "stray") {
		t.Errorf("another's:\n%s", v)
	}
}

// Its first answer, no transcript yet: in a card
func TestLiveFirst(t *testing.T) {
	m, _, l := liveModel(t)
	m.logs["1"] = &agentLog{waiting: true}
	if v := events(m, l, wire.Event{Kind: wire.Delta, Text: "Hello"}); !strings.Contains(v, "\uf5ee Hello") || strings.Contains(v, "Nothing said yet") {
		t.Errorf("first words:\n%s", v)
	}
}

// Sent whole, through the daemon, its images as files; a shell command:
// the daemon's to run
func TestLivePrompt(t *testing.T) {
	m, s, _ := liveModel(t)
	if err := m.sendPieces("1", []ui.Piece{{Text: "Look at "}, {Text: "/tmp/a.png", Image: true}, {Text: " please"}}, false); err != nil {
		t.Fatal(err)
	}
	if got := s.last(s.called); got != "agent_prompt 1 Look at [Image #1] please /tmp/a.png" {
		t.Errorf("sent %q", got)
	}
	a := &ask{Prompt: ui.Prompt{Images: []string{"/tmp/a.png", "/tmp/b.png", "/tmp/c.png"}}} // the first taken out since: numbered as sent
	if err := m.sendPieces("1", a.Pieces("[Image #2] then [Image #3]."), false); err != nil || s.last(s.called) != "agent_prompt 1 [Image #1] then [Image #2]. /tmp/b.png /tmp/c.png" {
		t.Errorf("sent %q, %v", s.last(s.called), err)
	}
	if err := m.sendPieces("1", []ui.Piece{{Text: "ls"}}, true); err != nil || s.last(s.called) != "agent_shell 1 ls" {
		t.Errorf("a shell command: %v, %q", err, s.last(s.called))
	}
	s.replies["agent_prompt"] = "!no such agent"
	if err := m.sendPieces("1", []ui.Piece{{Text: "x"}}, false); !strings.Contains(err.Error(), "no such agent") {
		t.Errorf("not sent: %v", err)
	}
}

// In a terminal: told nothing (i, notes), said how to
func TestInTerminal(t *testing.T) {
	m, s, _ := liveModel(t)
	_ = os.WriteFile(filepath.Join(source.AgentsDir(), "1"), []byte("running 1 0 - - - p /none 0 - - - claude - -\n"), 0o644)
	press(m, "i")
	if m.ask != nil || !strings.Contains(m.note, "in a terminal (T: take it over)") {
		t.Errorf("i: prompt %v, told %q", m.ask, m.note)
	}
	r := m.selected()
	m.workNotes = map[string][]*workNote{m.notesKey(r): {{id: 1, text: "x"}}}
	m.note = ""
	if m.sendNotes(r); m.ask != nil || !strings.Contains(m.note, "in a terminal") {
		t.Errorf("notes: prompt %v, told %q", m.ask, m.note)
	}
	if got := strings.Join(s.called, "|"); strings.Contains(got, "agent_prompt") {
		t.Errorf("told it: %q", got)
	}
}

// ctrl+c: a box open, that; else its turn
func TestLiveKeys(t *testing.T) {
	m, s, l := liveModel(t)
	press(m, "i")
	press(m, "ctrl+c")
	if m.ask != nil || s.times("agent_interrupt") > 0 {
		t.Fatalf("a box open: %q", s.called)
	}
	press(m, "ctrl+c")
	if s.last(s.called) != "agent_interrupt 1" || len(s.told) > 0 {
		t.Errorf("interrupt: %q %q", s.called, m.note)
	}
	n := len(s.called)
	m.selected().Agent, l.over = "done", true
	press(m, "ctrl+c")
	if len(s.called) != n {
		t.Errorf("idle, interrupted: %q", s.called)
	}
	m.live = nil // one in a terminal: ctrl+c does nothing
	press(m, "ctrl+c")
	if len(s.called) != n {
		t.Errorf("in a terminal: %q", s.called)
	}
}

// Why its turn failed, or was cut short: told, until the next one
func TestLiveFailed(t *testing.T) {
	m, _, l := liveModel(t)
	v := events(m, l, wire.Event{Kind: wire.Over, Failed: true, Text: "Its turn was interrupted by a restart"}, wire.Event{Kind: wire.State, State: "done"})
	if !strings.Contains(v, "interrupted by a restart") {
		t.Errorf("not told:\n%s", v)
	}
	v = events(m, l, wire.Event{Kind: wire.State, State: "running"}, wire.Event{Kind: wire.Prompt, Text: "Go on"})
	if strings.Contains(v, "interrupted by a restart") {
		t.Errorf("still told:\n%s", v)
	}
}

// What it asks: its card, an edit's change in it; answered through the
// daemon, the next one after; not taken: to answer again
func TestLiveAsks(t *testing.T) {
	m, s, l := liveModel(t)
	v := events(m, l, wire.Event{Kind: wire.Asked, Ask: &wire.Ask{ID: "a1", Tool: "Edit", Input: []byte(`{"file_path":"/x.go","old_string":"was\nthis","new_string":"now"}`)}},
		wire.Event{Kind: wire.Asked, Ask: &wire.Ask{ID: "a2", Tool: "Bash", Input: []byte(`{"command":"make"}`),
			Rules: []byte(`[{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"make"}]}]`)}})
	wantIn(t, v, "Wants to use Edit", "/x.go", "- was", "- this", "+ now", "i to answer it ")
	m.Update(transcriptMsg{session: "1", size: -1}) // no request file: not gone for that
	press(m, "i", "1")
	if got := s.last(s.called); got != `agent_answer 1 a1 {"behavior":"allow"}` {
		t.Errorf("answered %q", got)
	}
	v = events(m, l, wire.Event{Kind: wire.Answered, Ask: &wire.Ask{ID: "a1"}})
	if strings.Contains(v, "Wants to use Edit") || !strings.Contains(v, "Wants to use Bash") {
		t.Errorf("the next one:\n%s", v)
	}
	s.replies["agent_answer"] = "!it asks that no more"
	press(m, "i", "2")
	if got := s.last(s.called); !strings.Contains(got, `agent_answer 1 a2 `) || !strings.Contains(got, `"ruleContent":"make"`) || !strings.Contains(s.last(s.failed), "Not answered") {
		t.Errorf("for good: %q %q", got, s.last(s.failed))
	}
	if press(m, "i"); m.answer == nil {
		t.Error("not taken: can't answer again")
	}
	events(m, l, wire.Event{Kind: wire.Answered, Ask: &wire.Ask{ID: "a2"}})
	if m.answer != nil || m.requests["1"] != nil {
		t.Error("taken back: its card kept")
	}
}

// Shown from outside: its row, its Agent tab, whatever the view and the
// filter; not listed yet: once it is; nothing typed lost
func TestShow(t *testing.T) {
	m, _, _ := liveModel(t)
	press(m, "g", "u")
	m.filter.SetValue("nothing like it")
	m.refilter()
	m.Update(showMsg("1"))
	if r := m.selected(); r == nil || r.Session != "1" || m.shownTab() != tabAgent {
		t.Fatalf("on %+v, tab %d", m.selected(), m.shownTab())
	}
	rows := m.rows
	m.rows = nil
	m.Update(showMsg("1"))
	if m.wanted != "1" {
		t.Error("not listed yet: given up")
	}
	m.rows = rows
	press(m, "i")
	typed(m, "half a thought")
	m.showWanted()
	if m.ask == nil || m.ask.Input.Value() != "half a thought" || m.wanted != "" {
		t.Error("typing: lost")
	}
}

// Scrolled up in the Agent tab while its agent writes, what's in sight stays
// put, line for line, as the text grows; at its end the view follows again.
func TestScrollHeldAsItGrows(t *testing.T) {
	m, _, l := liveModel(t)
	m.logs["1"] = &agentLog{size: 1, entries: []transcript.Entry{{Kind: transcript.Prompt, Text: "Tell me"}}}
	for i := range keepEntries - 1 {
		m.logs["1"].entries = append(m.logs["1"].entries, transcript.Entry{Kind: transcript.Text, Text: "line " + itoa(i)})
	}
	m.View()
	seen := func() string { // the window's lines but the edges telling what's hidden
		v := screen(m)
		var out []string
		for _, s := range strings.Split(v, "\n") {
			if i := strings.Index(s, "\uf5ee line "); i >= 0 {
				out = append(out, strings.TrimRight(s[i:], " │"))
			}
		}
		return strings.Join(out, "|")
	}
	read := func(e ...transcript.Entry) {
		m.Update(transcriptMsg{session: "1", size: 9, end: 9, appended: true, entries: e})
	}
	for range 60 {
		m.detailUp()
	}
	was := seen()
	first, _, _ := strings.Cut(was, "|")
	if was == "" {
		t.Fatal("nothing in sight")
	}
	same := func(when string) {
		t.Helper()
		if got := seen(); got != was {
			t.Fatalf("%s: moved\n%s\nwas\n%s", when, got, was)
		}
	}
	events(m, l, wire.Event{Kind: wire.State, State: "running"})
	for i := range 5 {
		events(m, l, wire.Event{Kind: wire.Delta, Text: "More " + itoa(i) + "\n\n"})
		same("writing")
	}
	events(m, l, wire.Event{Kind: wire.Message, Text: "More, whole"})
	same("whole")
	read(transcript.Entry{Kind: transcript.Text, Text: "More, whole"}, transcript.Entry{Kind: transcript.Tool, Name: "Bash", Text: "ls"})
	same("read, past the entries kept")
	read(transcript.Entry{Kind: transcript.Tool, Name: "Bash", Text: "pwd"}, transcript.Entry{Kind: transcript.Tool, Name: "Bash", Text: "id"})
	same("its tools folded")
	m.pending["1"] = []pendingPrompt{{id: 1, text: "then this", queued: true}}
	if got := seen(); !strings.HasPrefix(got, first) {
		t.Errorf("a prompt queued: from %q, was %q", got, first)
	}
	m.pending["1"] = nil
	same("no longer")

	m.detailUp()
	m.detailUp()
	if got := seen(); got == was || !strings.Contains(got, first) {
		t.Errorf("scrolled since: %q", got)
	}
	m.detailEdge(true)
	m.View()
	read(transcript.Entry{Kind: transcript.Text, Text: "The end"})
	if v := screen(m); !strings.Contains(v, "\uf5ee The end") || m.scroll != 0 {
		t.Errorf("at its end, not following (scroll %d)", m.scroll)
	}
	if n := len(m.logs["1"].entries); n != keepEntries {
		t.Errorf("%d entries kept", n)
	}
}

// Its process ended, restarted say: watched no more, what it ran on not
// told over what the next one does
func TestLiveEnded(t *testing.T) {
	m, _, _ := liveModel(t)
	_ = os.MkdirAll(filepath.Dir(wire.Socket()), 0o755)
	daemon, err := net.Listen("unix", wire.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer daemon.Close()
	go func() { // left open, as the daemon does
		c, err := daemon.Accept()
		if err != nil {
			return
		}
		var q wire.Request
		_ = json.NewDecoder(c).Decode(&q)
		out := json.NewEncoder(c)
		_ = out.Encode(wire.Reply{Re: q.ID, OK: true, Agents: []wire.Info{{ID: "1", Model: "claude-opus-5"}}})
		_ = out.Encode(wire.Reply{Agent: "1", Event: &wire.Event{Kind: wire.Ended}})
	}()
	done := make(chan struct{})
	l := &liveAgent{session: "1", events: make(chan wire.Event, 16), quit: sync.OnceFunc(func() { close(done) })}
	defer l.quit()
	m.live = l
	m.running = map[string]wire.Info{"1": {Model: "claude-opus-5-6"}}
	go l.watch(done)
	var told []wire.Event
	for late := time.After(5 * time.Second); ; {
		select {
		case e, ok := <-l.events:
			if ok {
				told = append(told, e)
				continue
			}
		case <-late:
			t.Fatalf("still watched, told %+v", told)
		}
		break
	}
	m.gotLive(liveMsg{l: l, events: told, closed: true})
	if got := ansi.Strip(m.runsOn()); m.live != nil || !strings.HasPrefix(got, "claude-opus-5-6") {
		t.Errorf("bottom line: %q", got)
	}
}

// Watched anew mid-turn (the daemon restarted), the turn told again from its
// start: what was said before a prompt taken in since isn't new
func TestLiveToldAgain(t *testing.T) {
	entry := func(k transcript.Kind, text string) transcript.Entry { return transcript.Entry{Kind: k, Text: text} }
	message := func(text string) wire.Event { return wire.Event{Kind: wire.Message, Text: text} }
	running := wire.Event{Kind: wire.State, State: "running"}
	for name, c := range map[string]struct {
		read []transcript.Entry
		told []wire.Event
	}{
		"nothing said since": {[]transcript.Entry{entry(transcript.Text, "Reading the list."), entry(transcript.Prompt, "By the way")},
			[]wire.Event{message("Reading the list."), running}},
		"let go of, its next kept": {[]transcript.Entry{entry(transcript.Prompt, "By the way"), entry(transcript.Text, "Got it.")},
			[]wire.Event{message("Reading the list."), message("Got it."), running}},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, l := liveModel(t)
			m.selected().Agent = "running"
			m.logs["1"] = &agentLog{entries: c.read}
			if events(m, l, c.told...); len(l.said) > 0 {
				t.Errorf("taken as new: %q", l.said)
			}
			if events(m, l, message("Reading the list.")); len(l.said) != 1 { // said again
				t.Errorf("new, not shown: %q", l.said)
			}
		})
	}
}

// The last turn's card as boxed once, what it says since under it: as boxed
// whole
func TestLiveBox(t *testing.T) {
	entries := []transcript.Entry{{Kind: transcript.Prompt, Text: "Tell me"}}
	for range 2 {
		log := &agentLog{}
		log.lines, log.last, log.lastCard = turns.Draw(entries, 60, turns.View{})
		was := slices.Clone(log.lastCard)
		for _, live := range [][]string{nil, {"One"}, {"One", "", "Two"}} {
			turn := withLive(log.last, live)
			got := log.box(turn, 60)
			if want := ui.CardBox(slices.Clone(turn), 60); !slices.Equal(got, want) {
				t.Errorf("%q: %q, want %q", live, got, want)
			}
			got[len(got)-1] = "Thinking"
			if !slices.Equal(log.lastCard, was) {
				t.Fatal("the card kept, written over")
			}
		}
		entries = append(entries, transcript.Entry{Kind: transcript.Text, Text: "So it goes\n\n| a | b |\n|---|---|\n| 1 | 2 |"})
	}
}

// Neovim's colors come once a turn is drawn: on it still, nothing else said
func TestTurnColoredSince(t *testing.T) {
	m, _, l := liveModel(t)
	colorsOn(t, termenv.TrueColor)
	ui.StartCode()
	t.Cleanup(func() { ui.Codes.On = false; clear(ui.MdCache) })
	clear(ui.MdCache)
	m.logs["1"].entries = append(m.logs["1"].entries, transcript.Entry{Kind: transcript.Text, Text: "So:\n```ruby\nputs 1\n```"})
	events(m, l, wire.Event{Kind: wire.Message, Text: "Then:\n```ruby\nputs 2\n```"})
	keys := []ui.CodeKey{{Lang: "ruby", Text: "puts 1"}, {Lang: "ruby", Text: "puts 2"}}
	for _, k := range keys {
		if !ui.Codes.Wanted[k] {
			t.Fatalf("not asked: %+v, %v", k, ui.Codes.Wanted)
		}
	}
	m.Update(ui.CodeMsg{Keys: keys, Lines: [][]string{{"PUTS 1"}, {"PUTS 2"}}})
	wantIn(t, screen(m), "PUTS 1", "PUTS 2")
}
