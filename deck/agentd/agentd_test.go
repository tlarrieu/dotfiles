package agentd

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"deck/agentd/wire"
)

// world: a machine of its own: deck built in it, its daemon run as systemd
// would, screen calls stubbed and logged in calls.
type world struct {
	t            *testing.T
	dir, project string
	deck, calls  string
}

// Where a test run apart finds deck, built once for all.
const builtEnv = "AGENTD_TEST_DECK"

var builtIn string

var built = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "agentd-built-")
	if err != nil {
		return "", err
	}
	builtIn = dir
	out, err := exec.Command("go", "build", "-o", filepath.Join(dir, "deck"), "deck").CombinedOutput()
	if err != nil {
		err = fmt.Errorf("go build: %w\n%s", err, out)
	}
	return dir, err
})

func TestMain(m *testing.M) {
	code := m.Run()
	if builtIn != "" {
		_ = os.RemoveAll(builtIn)
	}
	os.Exit(code)
}

// apart: runs t in a process of its own; its world is that process's
// environment, none shared. Reports whether it ran apart.
func apart(t *testing.T) bool {
	t.Helper()
	if testing.Short() {
		t.Skip("drives the daemon for some seconds")
	}
	if os.Getenv(builtEnv) != "" {
		return false
	}
	t.Parallel()
	dir, err := built()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.count=1", "-test.timeout=1m")
	cmd.Env = append(os.Environ(), builtEnv+"="+filepath.Join(dir, "deck"))
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "--- PASS: "+t.Name()+" ") {
		t.Errorf("%v\n%s", err, out)
	}
	return true
}

func newWorld(t *testing.T) *world {
	t.Helper()
	// not t.TempDir: the path may be too long for a socket, and the
	// background may still write there.
	dir, err := os.MkdirTemp("", "agentd-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { time.Sleep(300 * time.Millisecond); _ = os.RemoveAll(dir) })
	w := &world{t: t, dir: dir, project: filepath.Join(dir, "project"), deck: filepath.Join(dir, "bin", "deck"), calls: filepath.Join(dir, "calls")}
	for _, d := range []string{"bin", "run", "project"} {
		_ = os.MkdirAll(filepath.Join(dir, d), 0o755)
	}
	if err := os.Link(os.Getenv(builtEnv), w.deck); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"notify-send", "paplay", "awesome-client", "gdbus", "kitty", "systemctl"} {
		body := fmt.Sprintf("#!/bin/sh\necho \"%s $*\" >>'%s'\n", s, w.calls)
		if s == "systemctl" { // systemd: runs the daemon
			body += "[ -n \"$NO_SYSTEMD\" ] && { echo no unit; exit 5; }\nsetsid -f '" + w.deck + "' agentd >>'" + dir + "/log' 2>&1\n"
		}
		_ = os.WriteFile(filepath.Join(dir, "bin", s), []byte(body), 0o755)
	}
	for k, v := range map[string]string{"HOME": dir, "PATH": filepath.Join(dir, "bin") + ":/usr/bin:/bin", // not mine: the real claude is on it

		"XDG_RUNTIME_DIR": filepath.Join(dir, "run"), "XDG_STATE_HOME": filepath.Join(dir, "state"),
		"XDG_CACHE_HOME": filepath.Join(dir, "cache"), "XDG_CONFIG_HOME": filepath.Join(dir, "config"),
		"DECK_BIN": w.deck, "AGENT_HARNESS": "fake", "FAKE_AGENT_DELAY": "0.2", "DECK_AGENT": "", "WINDOWID": "42", "NO_SYSTEMD": "",
		"DISABLE_AUTOUPDATER": "1"} {
		t.Setenv(k, v)
	}
	return w
}

// called: the screen calls so far
func (w *world) called() string {
	b, _ := os.ReadFile(w.calls)
	return string(b)
}

func (w *world) told(text string) bool { return strings.Contains(w.called(), text) }

func (w *world) daemon() *exec.Cmd {
	w.t.Helper()
	cmd := exec.Command(w.deck, "agentd")
	var errs bytes.Buffer
	cmd.Stderr = &errs
	if err := cmd.Start(); err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_ = cmd.Wait()
		if w.t.Failed() {
			w.t.Logf("the daemon: %s", errs.String())
		}
		if strings.Contains(errs.String(), "panic") || strings.Contains(errs.String(), "DATA RACE") {
			w.t.Error(errs.String())
		}
	})
	w.until("the daemon answers", func() bool {
		// not Dial alone: a killed daemon's socket takes connections a
		// moment still
		return wire.Do(Request{Do: "list"}) == nil
	})
	return cmd
}

func (w *world) until(what string, f func() bool) {
	w.t.Helper()
	for range 100 {
		if f() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	w.t.Fatalf("never: %s (listed: %q)", what, w.listed())
}

func (w *world) cli(args ...string) (string, error) {
	cmd := exec.Command(w.deck, append([]string{"agentd"}, args...)...)
	cmd.Dir = w.project
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (w *world) client() *wire.Client {
	w.t.Helper()
	c, err := Dial()
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(c.Close)
	return c
}

func (w *world) ask(c *wire.Client, q Request) Reply {
	w.t.Helper()
	r, err := c.Ask(q)
	if err != nil {
		w.t.Fatalf("%+v: %v", q, err)
	}
	return r
}

// listed: agent-list's rows, <state> <project>
func (w *world) listed() string {
	out, _ := exec.Command(w.deck, "agent", "list").Output()
	var rows []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n")[1:] {
		f := strings.Split(l, "\t")
		rows = append(rows, f[1]+" "+f[4])
	}
	sort.Strings(rows)
	return strings.Join(rows, ", ")
}

// upTo: the events till one of kind (in state, if given), as "kind text"
func upTo(t *testing.T, c *wire.Client, kind, state string) []string {
	t.Helper()
	late := time.AfterFunc(10*time.Second, c.Close)
	defer late.Stop()
	var said []string
	for {
		r, err := c.Next()
		if err != nil {
			t.Fatalf("no %s %s, only %q: %v", kind, state, said, err)
		}
		if r.Event == nil {
			continue
		}
		said = append(said, strings.TrimSpace(r.Event.Kind+" "+r.Event.Text+r.Event.State))
		if r.Event.Kind == kind && (state == "" || r.Event.State == state) {
			return said
		}
	}
}

func TestLife(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	w.daemon()
	id, err := w.cli("spawn")
	if err != nil {
		t.Fatal(id, err)
	}
	w.until("listed idle", func() bool { return w.listed() == "idle project" })
	b, _ := os.ReadFile(filepath.Join(w.dir, "run", "agents", id))
	if f := strings.Fields(string(b)); len(f) < 6 || f[3] != "-" || f[4] != "-" || f[5] != "-" {
		t.Errorf("a terminal in its state file: %s", b)
	}

	one, two := w.client(), w.client()
	if r := w.ask(one, Request{Do: "watch", Agent: id}); r.Agents[0].State != "idle" || len(r.Turn) != 0 {
		t.Errorf("watched: %+v", r)
	}
	w.ask(two, Request{Do: "watch", Agent: id})
	if out, err := w.cli("prompt", id, "Fix", "it"); err != nil {
		t.Fatal(out)
	}
	want := []string{"state running", "prompt Fix it", "delta Did:", "delta Fix", "delta it", "message Did: Fix it", "over", "state done"}
	for _, c := range []*wire.Client{one, two} {
		if got := upTo(t, c, State, "done"); !reflect.DeepEqual(got, want) {
			t.Errorf("told %q\nwant %q", got, want)
		}
	}
	w.until("listed done", func() bool { return w.listed() == "done project" })
	w.until("its Done told", func() bool { return w.told("Done: project · Fix it Did: Fix it") })
	// a watch after the turn: its whole turn, no pieces
	r := w.ask(w.client(), Request{Do: "watch", Agent: id})
	if len(r.Turn) != 2 || r.Turn[0].Text != "Fix it" || r.Turn[1].Kind != Message {
		t.Errorf("its turn: %+v", r.Turn)
	}

	// Interrupted: the session goes on. Not at work, nothing to interrupt.
	ask := w.client()
	w.ask(ask, Request{Do: "prompt", Agent: id, Prompt: strings.Repeat("long ", 5)})
	upTo(t, one, Delta, "")
	w.ask(ask, Request{Do: "interrupt", Agent: id})
	if got := upTo(t, one, State, "idle"); slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, Message) }) {
		t.Errorf("interrupted, yet said it all: %q", got)
	}
	if _, err := ask.Ask(Request{Do: "interrupt", Agent: id}); err == nil {
		t.Error("interrupted, idle")
	}

	w.ask(ask, Request{Do: "prompt", Agent: id, Prompt: "a"})
	w.ask(ask, Request{Do: "prompt", Agent: id, Prompt: "b"})
	got := strings.Join(append(upTo(t, one, State, "done"), upTo(t, one, State, "done")...), "|")
	if !strings.Contains(got, "message Did: a") || !strings.Contains(got, "message Did: b") {
		t.Errorf("two prompts: %q", got)
	}

	w.ask(ask, Request{Do: "stop", Agent: id})
	if got := upTo(t, one, Ended, ""); got[len(got)-1] != "ended" {
		t.Errorf("stopped, told a failure: %q", got)
	}
	if got := w.listed(); got != "" {
		t.Errorf("stopped, still listed: %q", got)
	}
	if out, err := w.cli("prompt", id, "x"); err == nil || !strings.Contains(out, "no such agent") {
		t.Errorf("prompted, gone: %q", out)
	}
}

// Done is idle once seen: with a terminal watching it on screen, at once, no
// notification.
func TestSeen(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	w.daemon()
	c, ask := w.client(), w.client()
	id := w.ask(ask, Request{Do: "spawn", Dir: w.project, Prompt: "x"}).Agents[0].ID
	w.until("done", func() bool { return w.listed() == "done project" })
	w.ask(ask, Request{Do: "seen", Agent: id})
	w.until("idle, seen", func() bool { return w.listed() == "idle project" })

	_ = os.WriteFile(filepath.Join(w.dir, "bin", "awesome-client"), []byte("#!/bin/sh\ncase \"$*\" in *77*) echo true ;; esac\n"), 0o755)
	_ = os.Remove(w.calls)
	w.ask(c, Request{Do: "watch", Agent: id, Term: &wire.Term{Window: "77", Socket: "-", ID: "-"}})
	w.ask(ask, Request{Do: "prompt", Agent: id, Prompt: "y"})
	upTo(t, c, State, "done")
	w.until("idle, under my eyes", func() bool { return w.listed() == "idle project" })
	w.ask(ask, Request{Do: "prompt", Agent: id, Prompt: "!make it"}) // asking, in sight too
	upTo(t, c, State, "attention")
	w.until("listed asking", func() bool { return w.listed() == "attention project" })
	w.ask(ask, Request{Do: "answer", Agent: id, Asked: "ask-1", Decision: []byte(`{"behavior":"allow"}`)})
	upTo(t, c, State, "done")
	w.until("idle again", func() bool { return w.listed() == "idle project" })
	if w.told("notify-send") {
		t.Errorf("told, under my eyes: %s", w.called())
	}
}

// Its row looked at while it ends, its worktree still being freed: the daemon
// lives on
func TestSeenEnding(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	_ = os.WriteFile(filepath.Join(w.dir, "bin", "git"), []byte("#!/bin/sh\nsleep 0.4\nexec /usr/bin/git \"$@\"\n"), 0o755)
	w.daemon()
	c := w.client()
	id := w.ask(c, Request{Do: "spawn", Dir: w.project, Prompt: "hello"}).Agents[0].ID
	w.until("done", func() bool {
		for _, a := range w.ask(c, Request{Do: "list"}).Agents {
			if a.ID == id && a.State == "done" {
				return true
			}
		}
		return false
	})
	stopping, looking := w.client(), w.client()
	go func() { _, _ = stopping.Ask(Request{Do: "stop", Agent: id}) }()
	time.Sleep(200 * time.Millisecond)
	_, _ = looking.Ask(Request{Do: "seen", Agent: id})
	if _, err := looking.Ask(Request{Do: "list"}); err != nil {
		t.Fatalf("the daemon went: %v", err)
	}
}

// Asking shows attention, told to late watchers too; interrupted while
// asking, the ask is taken back.
func TestAsks(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	w.daemon()
	c, ask := w.client(), w.client()
	id := w.ask(ask, Request{Do: "spawn", Dir: w.project}).Agents[0].ID
	w.ask(c, Request{Do: "watch", Agent: id})
	w.ask(ask, Request{Do: "prompt", Agent: id, Prompt: "!make it"})
	upTo(t, c, State, "attention")
	w.until("listed asking", func() bool { return w.listed() == "attention project" })
	w.until("told what", func() bool { return w.told("Wants to use Bash") })
	late := w.client()
	w.ask(late, Request{Do: "watch", Agent: id})
	r, err := late.Next()
	if err != nil || r.Event.Kind != Asked || r.Event.Ask.ID != "ask-1" || !strings.Contains(string(r.Event.Ask.Input), "make it") {
		t.Fatalf("come later: %+v %v", r, err)
	}
	if _, err := ask.Ask(Request{Do: "answer", Agent: id, Asked: "ask-9", Decision: []byte(`{}`)}); err == nil {
		t.Error("answered what it doesn't ask")
	}
	w.ask(ask, Request{Do: "answer", Agent: id, Asked: "ask-1", Decision: []byte(`{"behavior":"allow"}`)})
	got := strings.Join(upTo(t, c, State, "done"), "|")
	if !strings.HasPrefix(got, "answered|state running|") || !strings.Contains(got, `message Told: {"behavior":"allow"}`) {
		t.Errorf("answered: %s", got)
	}
	if _, err := ask.Ask(Request{Do: "answer", Agent: id, Asked: "ask-1", Decision: []byte(`{}`)}); err == nil {
		t.Error("answered twice")
	}
	w.ask(ask, Request{Do: "prompt", Agent: id, Prompt: "!again"})
	upTo(t, c, State, "attention")
	w.ask(ask, Request{Do: "interrupt", Agent: id})
	if got := upTo(t, c, State, "idle"); got[0] != "answered" {
		t.Errorf("interrupted: %q", got)
	}
	w.until("listed idle", func() bool { return w.listed() == "idle project" })
}

// Clients gone, the daemon carries on; stopped, its agents stop too.
func TestApart(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	d := w.daemon()
	c := w.client()
	id := w.ask(c, Request{Do: "spawn", Dir: w.project, Prompt: "one two three"}).Agents[0].ID
	w.ask(c, Request{Do: "watch", Agent: id})
	c.Close()
	w.until("done, its client gone", func() bool { return w.listed() == "done project" })

	c = w.client()
	w.ask(c, Request{Do: "watch", Agent: id})
	w.ask(w.client(), Request{Do: "prompt", Agent: id, Prompt: "/crash"})
	if got := upTo(t, c, Ended, ""); !strings.Contains(got[len(got)-1], "exit status 3: fake-agent: crashed, as asked") {
		t.Errorf("crashed: %q", got)
	}
	w.until("gone from the list", func() bool { return w.listed() == "" })

	for range 3 {
		w.ask(w.client(), Request{Do: "spawn", Dir: w.project, Prompt: "x"})
	}
	w.until("all three listed", func() bool { return strings.Count(w.listed(), "project") == 3 })
	_ = d.Process.Signal(syscall.SIGTERM)
	if err := d.Wait(); err != nil {
		t.Errorf("the daemon: %v", err)
	}
	left, _ := filepath.Glob(filepath.Join(w.dir, "run", "agents", "*"))
	if len(left) > 0 {
		t.Errorf("left behind: %q", left)
	}
	if _, err := Dial(); err == nil {
		t.Error("stopped, still answering")
	}
}

// A refused request is told why; the daemon is unharmed.
func TestRefused(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	w.daemon()
	if out, err := w.cli(); err == nil || !strings.Contains(out, "one runs already") {
		t.Errorf("a second daemon: %q %v", out, err)
	}
	c := w.client()
	for want, q := range map[string]Request{
		"no such request":           {Do: "dance", Agent: ""},
		"no such agent":             {Do: "watch", Agent: "nobody"},
		"can't drive the nope":      {Do: "spawn", Dir: w.project, Harness: "nope"},
		"claude not found":          {Do: "spawn", Dir: w.project, Harness: "claude", Env: []string{"PATH=/nope"}},
		"no Claude session":         {Do: "spawn", Dir: w.project, Harness: "claude", Resume: "../../x"},
		"not a full path":           {Do: "spawn", Dir: "project"},
		"no such directory: /nope/": {Do: "spawn", Dir: "/nope/"},
	} {
		if q.Do == "dance" {
			q.Agent = w.ask(c, Request{Do: "spawn", Dir: w.project}).Agents[0].ID
		}
		if _, err := c.Ask(q); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", q, err, want)
		}
	}
	raw, err := net.Dial("unix", Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	_, _ = raw.Write([]byte("garbage\n"))
	b := make([]byte, 200)
	if n, err := raw.Read(b); err != nil || !strings.Contains(string(b[:n]), "not a request") {
		t.Errorf("garbage: %q %v", b[:n], err)
	}
	w.ask(c, Request{Do: "list"})
}

// A socket left by a killed daemon is taken over by the next.
func TestStarted(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	t.Setenv("NO_SYSTEMD", "1")
	if out, err := w.cli("spawn", "x"); err == nil || !strings.Contains(out, "couldn't be started: no unit") {
		t.Errorf("no systemd: %q %v", out, err)
	}
	if out, err := w.cli("list"); err == nil {
		t.Errorf("list started one: %q", out)
	}
	first := w.daemon()
	_ = first.Process.Kill()
	_ = first.Wait()
	if _, err := os.Stat(Socket()); err != nil {
		t.Fatal("no socket left: nothing tested")
	}
	t.Setenv("NO_SYSTEMD", "")
	id, err := w.cli("spawn", "--", "--dashed", "prompt")
	if err != nil {
		t.Fatal(id)
	}
	t.Cleanup(func() { _ = exec.Command("pkill", "-TERM", "-f", w.deck+" agentd").Run() })
	r := w.ask(w.client(), Request{Do: "watch", Agent: id})
	if r.Agents[0].Dir != w.project || len(r.Turn) == 0 || r.Turn[0].Text != "--dashed prompt" {
		t.Errorf("spawned: %+v", r)
	}
}

func TestEnvironment(t *testing.T) {
	got := environment([]string{"PATH=/bin", "KITTY_WINDOW_ID=1", "WINDOWID=2", "CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=x",
		"CLAUDE_CODE_USE_BEDROCK=1", "AWS_PROFILE=p", "AGENT_PR=o/r#1", "DECK_ROW=o/r#1", "TEST_ENV_NUMBER=3"})
	if want := []string{"PATH=/bin", "CLAUDE_CODE_USE_BEDROCK=1", "AWS_PROFILE=p", "TEST_ENV_NUMBER=3"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
