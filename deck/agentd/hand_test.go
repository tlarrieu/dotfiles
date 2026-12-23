package agentd

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"deck/agentd/wire"
	"deck/agents"
)

func pidOf(w *world, id string) int {
	b, _ := os.ReadFile(filepath.Join(w.dir, "run", "agents", id))
	f := strings.Fields(string(b))
	if len(f) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(f[1])
	return n
}

// Its program built anew: run in its place, its agents carrying on, at
// work, asking or idle, none restarted; a build that doesn't run: refused
func TestHandOver(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	d := w.daemon()
	ask := w.client()
	spawn := func(prompt string) string {
		return w.ask(ask, Request{Do: "spawn", Dir: w.project, Prompt: prompt, Row: "acme/app#7"}).Agents[0].ID
	}
	t.Setenv("FAKE_AGENT_DELAY", "2")
	busy := w.ask(ask, Request{Do: "spawn", Dir: w.project, Env: os.Environ(), Prompt: "a b c d e f g h i j k l m n o p"}).Agents[0].ID
	asks, idle := spawn("!make it"), spawn("")
	w.until("all up", func() bool {
		return strings.Contains(w.listed(), "attention") && strings.Contains(w.listed(), "running") && strings.Contains(w.listed(), "idle")
	})
	pids := []int{pidOf(w, busy), pidOf(w, asks), pidOf(w, idle)}
	c := w.client()
	w.ask(c, Request{Do: "watch", Agent: busy})
	upTo(t, c, Delta, "")

	// A build that doesn't run
	good, _ := os.ReadFile(w.deck)
	swap := func(b []byte) {
		_ = os.WriteFile(w.deck+".new", b, 0o755)
		if err := os.Rename(w.deck+".new", w.deck); err != nil {
			t.Fatal(err)
		}
	}
	swap([]byte("#!/bin/sh\necho broken\nexit 1\n"))
	if _, err := ask.Ask(Request{Do: "upgrade"}); err == nil || !strings.Contains(err.Error(), "doesn't run") {
		t.Fatalf("a broken build: %v", err)
	}
	swap(good)

	for range 2 { // (and again: its next program's own)
		if out, err := w.cli("upgrade"); err != nil {
			t.Fatalf("upgrade: %s", out)
		}
	}
	if err := d.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatal("another process")
	}
	exe, _ := os.Readlink("/proc/" + strconv.Itoa(d.Process.Pid) + "/exe")
	if exe != w.deck { // ("… (deleted)": the old one)
		t.Errorf("runs %s", exe)
	}
	if _, err := c.Next(); err != nil && err != io.EOF && !strings.Contains(err.Error(), "reset") {
		t.Errorf("its watcher: %v", err)
	}
	c = w.client()
	r := w.ask(c, Request{Do: "watch", Agent: busy})
	if len(r.Turn) < 2 || !strings.HasPrefix(r.Turn[0].Text, "a b c") || r.Agents[0].State != "running" {
		t.Errorf("its turn so far: %+v", r)
	}
	upTo(t, c, State, "done")
	r = w.ask(w.client(), Request{Do: "watch", Agent: busy})
	if got := r.Turn[len(r.Turn)-1].Text; got != "Did: a b c d e f g h i j k l m n o p" {
		t.Errorf("said %q", got)
	}
	ask = w.client()
	w.ask(ask, Request{Do: "answer", Agent: asks, Asked: "ask-1", Decision: []byte(`{"behavior":"allow"}`)})
	w.ask(ask, Request{Do: "prompt", Agent: idle, Prompt: "Go"})
	w.until("all done", func() bool { return strings.Count(w.listed(), "done") == 3 })
	if now := []int{pidOf(w, busy), pidOf(w, asks), pidOf(w, idle)}; !reflect.DeepEqual(now, pids) {
		t.Errorf("restarted: %v, was %v", now, pids)
	}
	// (its end, heard by a program that didn't start it)
	w.ask(ask, Request{Do: "watch", Agent: idle})
	w.ask(w.client(), Request{Do: "prompt", Agent: idle, Prompt: "/crash"})
	if got := upTo(t, ask, Ended, ""); !strings.Contains(got[len(got)-1], "exit status 3: fake-agent: crashed") {
		t.Errorf("crashed: %q", got)
	}
	w.ask(w.client(), Request{Do: "stop", Agent: busy})
	w.ask(w.client(), Request{Do: "stop", Agent: asks})
	if left := wire.AllKept(); len(left) > 0 {
		t.Errorf("over, still kept: %+v", left)
	}
}

// The daemon killed: the next has its agents back, one at work told so, one
// idle as it was; stopped: likewise. One I stopped: not
func TestResume(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	first := w.daemon()
	c := w.client()
	idle := w.ask(c, Request{Do: "spawn", Dir: w.project, Row: "acme/app#7", Context: "Mind this", Own: []string{"DECK_ROW=acme/app#7"}}).Agents[0]
	gone := w.ask(c, Request{Do: "spawn", Dir: w.project}).Agents[0].ID
	w.ask(c, Request{Do: "stop", Agent: gone})
	t.Setenv("FAKE_AGENT_DELAY", "5")
	busy := w.ask(c, Request{Do: "spawn", Dir: w.project, Env: os.Environ(), Prompt: "one two three"}).Agents[0].ID
	w.until("both up", func() bool { return w.listed() == "idle project, running project" })
	_ = first.Process.Kill()
	_ = first.Wait()
	if len(wire.AllKept()) != 2 {
		t.Fatalf("kept: %+v", wire.AllKept())
	}
	for _, f := range wire.AllKept() {
		if info, err := os.Stat(filepath.Join(w.dir, "run", "deck", "agents", f.ID+".json")); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("others can read it: %v %v", info, err)
		}
	}

	second := w.daemon()
	w.until("both back", func() bool { return w.listed() == "done project, idle project" })
	r := w.ask(w.client(), Request{Do: "watch", Agent: busy})
	if len(r.Turn) != 1 || !r.Turn[0].Failed || !strings.Contains(r.Turn[0].Text, "interrupted by a restart") {
		t.Errorf("its turn: %+v", r.Turn)
	}
	w.until("told so", func() bool {
		b, _ := os.ReadFile(w.calls)
		return strings.Contains(string(b), "Its turn was interrupted by a restart")
	})
	r = w.ask(w.client(), Request{Do: "watch", Agent: idle.ID})
	if r.Agents[0].Started != idle.Started {
		t.Error("started anew")
	}
	b, _ := os.ReadFile(filepath.Join(w.dir, "run", "agents", idle.ID))
	if !strings.Contains(string(b), " acme/app#7 ") {
		t.Errorf("its row lost: %s", b)
	}
	w.ask(w.client(), Request{Do: "prompt", Agent: idle.ID, Prompt: "Go"})
	w.until("prompted, done", func() bool { return w.listed() == "done project, done project" })

	// Stopped (systemctl restart): done, not told again
	_ = os.Remove(w.calls)
	_ = second.Process.Signal(syscall.SIGTERM)
	_ = second.Wait()
	if w.listed() != "" {
		t.Errorf("stopped, listed: %s", w.listed())
	}
	w.daemon()
	w.until("back again, as they were", func() bool { return w.listed() == "done project, done project" })
	if b, _ := os.ReadFile(w.calls); strings.Contains(string(b), "Done:") {
		t.Errorf("told again: %s", b)
	}
}

// One a terminal runs, taken over: stopped there, its session here, where
// and as it was; one gone, one of ours: refused
func TestAdopt(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	w.daemon()
	hand := exec.Command(w.deck, "agent", "fake", "--", "Look at it")
	hand.Dir = w.project
	hand.Env = append(os.Environ(), "DECK_ROW=acme/app#9", "MINE=yes")
	in, _ := hand.StdinPipe()
	if err := hand.Start(); err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	ended := make(chan error, 1)
	go func() { ended <- hand.Wait() }()
	w.until("listed", func() bool { return w.listed() == "done project" })
	files, _ := filepath.Glob(filepath.Join(w.dir, "run", "agents", "*"))
	id := filepath.Base(files[0])
	if agents.InDaemon(id) {
		t.Fatal("the daemon's already")
	}
	if out, err := w.cli("adopt", id); err != nil {
		t.Fatal(out)
	}
	<-ended
	w.until("the daemon's, as it was", func() bool { return agents.InDaemon(id) && w.listed() == "done project" })
	k := wire.AllKept()
	if len(k) != 1 || k[0].Dir != w.project || !strings.Contains(strings.Join(k[0].Env, " "), "MINE=yes") || strings.Join(k[0].Own, "") != "DECK_ROW=acme/app#9" {
		t.Errorf("kept: %+v", k)
	}
	w.ask(w.client(), Request{Do: "prompt", Agent: id, Prompt: "Go on"})
	if out, err := w.cli("adopt", id); err == nil || !strings.Contains(out, "runs it already") {
		t.Errorf("twice: %q", out)
	}
	if out, err := w.cli("adopt", "nobody"); err == nil || !strings.Contains(out, "gone") {
		t.Errorf("nobody: %q", out)
	}
}

func TestAdoptedArgs(t *testing.T) {
	got := adoptedArgs([]string{"claude", "--settings", "x", "--model=opus", "--append-system-prompt", "Mind\nthis", "--", "--effort", "low"})
	if want := []string{"--model", "opus", "--append-system-prompt", "Mind\nthis"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
}

// Its model, its mode, its effort set, those watching told, kept past a restart;
// refused: why. A shell command of mine: told it, no turn; interrupted
func TestSetShell(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	first := w.daemon()
	ask, c := w.client(), w.client()
	id := w.ask(ask, Request{Do: "spawn", Dir: w.project, Own: []string{"MINE=plum"}}).Agents[0].ID
	w.ask(c, Request{Do: "watch", Agent: id})
	w.ask(ask, Request{Do: "set", Agent: id, What: "model", Value: "big"})
	w.ask(ask, Request{Do: "set", Agent: id, What: "mode", Value: "plan"})
	w.ask(ask, Request{Do: "set", Agent: id, What: "effort", Value: "xhigh"})
	for range 3 {
		upTo(t, c, wire.Set, "")
	}
	if _, err := ask.Ask(Request{Do: "set", Agent: id, What: "effort", Value: "huge"}); err == nil || !strings.HasPrefix(err.Error(), "no such effort") {
		t.Errorf("an effort it doesn't know: %v", err)
	}
	if _, err := ask.Ask(Request{Do: "set", Agent: id, What: "model", Value: "nope"}); err == nil || err.Error() != "no such model" {
		t.Errorf("refused: %v", err)
	}
	if _, err := ask.Ask(Request{Do: "set", Agent: id, What: "hat", Value: "x"}); err == nil {
		t.Error("set anything")
	}

	w.ask(ask, Request{Do: "shell", Agent: id, Prompt: "pwd; echo $MINE; echo no >&2; exit 4"})
	time.Sleep(500 * time.Millisecond)
	if w.listed() != "idle project" {
		t.Errorf("a turn for it: %s", w.listed())
	}
	w.ask(ask, Request{Do: "prompt", Agent: id, Prompt: "So"})
	got := strings.Join(upTo(t, c, State, "done"), "|")
	if want := "<bash-stdout>" + w.project + "\nplum</bash-stdout><bash-stderr>no\n\n(exit status 4)</bash-stderr>"; !strings.Contains(got, want) {
		t.Errorf("told %q\nwant %q", got, want)
	}
	w.ask(ask, Request{Do: "shell", Agent: id, Prompt: "sleep 30"})
	w.ask(ask, Request{Do: "interrupt", Agent: id})
	w.until("no command left", func() bool { _, err := w.cli("interrupt", id); return err != nil })

	_ = first.Process.Kill()
	_ = first.Wait()
	w.daemon()
	r := w.ask(w.client(), Request{Do: "options", Agent: id})
	if r.Agents[0].Model != "big" || r.Agents[0].Mode != "plan" || r.Agents[0].Effort != "xhigh" || r.Options == nil {
		t.Errorf("after a restart: %+v", r)
	}
}

// Its MCP servers: told; one asked something: its answer, or why not
func TestMCP(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	w.daemon()
	ask := w.client()
	id := w.ask(ask, Request{Do: "spawn", Dir: w.project}).Agents[0].ID
	if r := w.ask(ask, Request{Do: "mcp", Agent: id, What: "status"}); len(r.Servers) != 1 || r.Servers[0].Status != "needs-auth" {
		t.Errorf("told %+v", r)
	}
	if r := w.ask(ask, Request{Do: "mcp", Agent: id, What: "login", Value: "plum"}); r.URL == "" {
		t.Errorf("no page: %+v", r)
	}
	for name, want := range map[string]string{"pear": "Server not found: pear", "": "which server?"} {
		if _, err := ask.Ask(Request{Do: "mcp", Agent: id, What: "reconnect", Value: name}); err == nil || err.Error() != want {
			t.Errorf("%q: %v", name, err)
		}
	}
}

// What its session cost: asked, then told with the agent
func TestCost(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	w.daemon()
	ask := w.client()
	id := w.ask(ask, Request{Do: "spawn", Dir: w.project}).Agents[0].ID
	if r := w.ask(ask, Request{Do: "cost", Agent: id}); r.Spent == nil || r.Spent.Cost != 1.5 {
		t.Errorf("told %+v", r.Spent)
	}
	if r := w.ask(ask, Request{Do: "list"}); r.Agents[0].Cost != 1.5 {
		t.Errorf("listed %+v", r.Agents[0])
	}
}
