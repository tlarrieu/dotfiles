package agents

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"deck/agentd/wire"
	"deck/source"
)

// world: a machine of its own: home, runtime directory, deck (DECK_BIN: deck
// agent list telling list)
type world struct{ home, runtime, bin string }

func newWorld(t *testing.T, list string) *world {
	t.Helper()
	w := &world{home: t.TempDir(), runtime: t.TempDir(), bin: t.TempDir()}
	_ = os.WriteFile(filepath.Join(w.bin, "deck"), []byte("#!/bin/sh\n[ \"$*\" = 'agent list' ] || exit 3\ncat <<'EOF'\n"+list+"EOF\n"), 0o755)
	for k, v := range map[string]string{"HOME": w.home, "XDG_RUNTIME_DIR": w.runtime, "DECK_BIN": filepath.Join(w.bin, "deck"),
		"PATH": w.bin + ":" + os.Getenv("PATH"), "AGENT_HARNESS": ""} {
		t.Setenv(k, v)
	}
	// (what PR and Spawn leave set)
	for _, k := range []string{"AGENT_CONTEXT", "AGENT_PR", "AGENT_DIR", "AGENT_IN_PLACE", "AGENT_AT", "AGENT_BRANCH", "AGENT_NOTIFICATION", "DECK_SPAWN"} {
		t.Setenv(k, "")
	}
	// (never my systemd, nor my fish's configuration, nor what my environment
	// holds: a test failing prints it)
	_ = os.WriteFile(filepath.Join(w.bin, "systemctl"), []byte("#!/bin/sh\necho no unit\nexit 5\n"), 0o755)
	_ = os.WriteFile(filepath.Join(w.bin, "fish"), []byte("#!/bin/sh\nexec env -i \"PATH=$PATH\" FROM_FISH=yes env -0\n"), 0o755)
	_ = os.MkdirAll(source.AgentsDir(), 0o755)
	return w
}

// daemon: a stand-in for deck's daemon, what it's asked kept
func (w *world) daemon(t *testing.T) func() []wire.Request {
	t.Helper()
	dir, err := os.MkdirTemp("", "agents-") // t.TempDir's path: too long for a socket's
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", dir)
	_ = os.MkdirAll(source.AgentsDir(), 0o755)
	_ = os.MkdirAll(filepath.Dir(wire.Socket()), 0o755)
	l, err := net.Listen("unix", wire.Socket())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close(); _ = os.RemoveAll(dir) })
	var mu sync.Mutex
	var asked []wire.Request
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			var q wire.Request
			if json.NewDecoder(c).Decode(&q) == nil {
				mu.Lock()
				asked = append(asked, q)
				mu.Unlock()
				if q.Do == "shell" {
					_ = exec.Command("bash", "-c", "cd \"$1\" && eval \"$2\"", "-", source.ReadAgent(q.Agent).Get("root"), q.Prompt).Run()
				}
				_, _ = c.Write(wire.Line(wire.Reply{Re: q.ID, OK: true, Agents: []wire.Info{{ID: "a1"}}}))
			}
			c.Close()
		}
	}()
	return func() []wire.Request { mu.Lock(); defer mu.Unlock(); return slices.Clone(asked) }
}

// agent: a state file (its fields, as agent-state writes them)
func (w *world) agent(t *testing.T, session string, fields ...string) {
	t.Helper()
	_ = os.WriteFile(filepath.Join(source.AgentsDir(), session), []byte(strings.Join(fields, " ")+"\n"), 0o644)
}

// claudeProcess: a process named claude (sleep, as claude), its pid
func claudeProcess(t *testing.T, w *world) string {
	t.Helper()
	sleep, _ := exec.LookPath("sleep")
	b, _ := os.ReadFile(sleep)
	_ = os.WriteFile(filepath.Join(w.bin, "claude"), b, 0o755)
	cmd := exec.Command(filepath.Join(w.bin, "claude"), "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	time.Sleep(50 * time.Millisecond)
	return strconv.Itoa(cmd.Process.Pid)
}

const list = "#session\tstate\tpr\tproject\n" +
	"s1\tidle\to/r#1\tp\n" +
	"s2\tattention\to/r#1\tp\n" +
	"s3\trunning\to/r#2\tp\n" +
	"s4\tmonitoring\to/r#3\tp\n" +
	"s5\tdone\to/r#2\tp\n"

// PRAgent: the agent on a pull request wanting me the most; Free: whether an
// agent can take a prompt, else what it's at
func TestStates(t *testing.T) {
	newWorld(t, list)
	for pr, want := range map[string]string{"o/r#1": "s2", "o/r#2": "s5", "o/r#3": "s4", "o/r#9": ""} {
		if got, err := PRAgent(pr); got != want || err != nil {
			t.Errorf("%s: %q %v, want %q", pr, got, err, want)
		}
	}
	for s, want := range map[string]string{"s1": "", "s2": "waiting on you", "s3": "still working", "s4": "", "s5": "",
		"gone": "gone"} {
		if got, err := Free(s); got != want || (err == nil) != (want == "") {
			t.Errorf("%s: %q %v, want %q", s, got, err, want)
		}
	}
}

// Send: through the daemon; one in a terminal: not, why told
func TestSend(t *testing.T) {
	w := newWorld(t, list)
	asked := w.daemon(t)
	w.agent(t, "s1", "idle", "1", "0", "123", "unix:/k1", "7", "p", "/none", "0", "-", "-", "-", "claude", "-")
	w.agent(t, "s2", "idle", "1", "0", "-", "-", "-", "p", "/none", "0", "-", "-", "-", "claude", "-", "yes")
	if err := Send("s1", "hi"); err == nil || !strings.Contains(err.Error(), "in a terminal") || len(asked()) > 0 {
		t.Errorf("in a terminal: %v, asked %+v", err, asked())
	}
	if err := Send("s2", "hi"); err != nil {
		t.Fatal(err)
	}
	if q := asked(); len(q) != 1 || q[0].Do != "prompt" || q[0].Agent != "s2" || q[0].Prompt != "hi" {
		t.Errorf("asked %+v", q)
	}
}

func TestStop(t *testing.T) {
	w := newWorld(t, list)
	pid := claudeProcess(t, w)
	w.agent(t, "s1", "idle", pid, "0", "123", "unix:/k1", "7", "p", "/none", "0", "-", "-", "-", "claude", "-")
	w.agent(t, "s2", "idle", "1", "0", "123", "unix:/k1", "7", "p", "/none", "0", "-", "-", "-", "claude", "-")
	if err := Stop("s2"); err == nil {
		t.Error("init stopped")
	}
	if err := Stop("s1"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if b, _ := os.ReadFile("/proc/" + pid + "/stat"); len(b) > 0 && !strings.Contains(string(b), ") Z ") {
		t.Errorf("still alive: %s", b)
	}
}

func TestClaude(t *testing.T) {
	w := newWorld(t, list)
	titles := []string{strings.Repeat("é", 90), "Agent", "", ""}
	for i, transcript := range []string{
		`{"type":"ai-title","aiTitle":"First"}` + "\n" + `{"type":"ai-title","aiTitle":"` + strings.Repeat("é", 100) + `"}`,
		`{"type":"agent-name","agentName":"Agent"}` + "\n" + `{"type":"custom-title","customTitle":null}` + "\n" + `{"type":"ai-title","aiTitle":"x"}`,
		`{"type":"custom-title","customTitle":""}` + "\n" + `{"type":"agent-name","agentName":"Agent"}`,
		`{"type":"user","message":"no title"}`,
	} {
		file := filepath.Join(w.home, "t.jsonl")
		_ = os.WriteFile(file, []byte(transcript+"\n"), 0o644)
		if got := claudeTitle(file); got != titles[i] {
			t.Errorf("%d: %q, want %q", i, got, titles[i])
		}
	}
	skill := func(root, dir, md string) {
		_ = os.MkdirAll(filepath.Join(root, dir), 0o755)
		_ = os.WriteFile(filepath.Join(root, dir, "SKILL.md"), []byte(md), 0o644)
	}
	mine, repo := filepath.Join(w.home, ".claude", "skills"), filepath.Join(w.home, "repo")
	skill(mine, "review", "---\nname: review\ndescription: \"Review the diff\"\n---\nbody\nname: not this\n")
	skill(mine, "deploy", "---\ndescription:   'Ship it'\nargument-hint: \"[env]\"\n---\n")
	skill(mine, "plain", "No frontmatter\nname: x\n")
	skill(mine, ".hidden", "---\nname: hidden\n---\n")
	skill(repo+"/.claude/skills", "review", "---\nname: review\ndescription: the repo's\n---\n")
	skill(repo+"/.claude/skills", "lint", "---\nname: \"lint\"\ndescription: Lint, \"strictly\"\n---\n")
	mineOnly := "deploy\tShip it\t[env]\nplain\t\nreview\tReview the diff"
	for dir, want := range map[string]string{"": mineOnly, repo: mineOnly + "\nlint\tLint, \"strictly\""} {
		got, err := HarnessDo("claude", "skills", dir)
		if got != want || err != nil {
			t.Errorf("%q: %q %v, want %q", dir, got, err, want)
		}
	}
	if !claudeAlive(claudeProcess(t, w)) || claudeAlive(strconv.Itoa(os.Getpid())) || claudeAlive("x1") {
		t.Error("alive: wrong")
	}
	for line, want := range map[string]bool{"claude": false, "claude -p --verbose": false, "claude daemon run": true, "claude -p --no-session-persistence": true} {
		if noSession(strings.Fields(line)) != want {
			t.Errorf("%s: no session: %v", line, !want)
		}
	}
}

// PromptTold: by the sha256 of its text, its whitespace collapsed, the
// latest 500 kept past 600; SpawningNow: marks under 15 minutes old
func TestMarks(t *testing.T) {
	newWorld(t, list)
	told := filepath.Join(source.AgentsDir(), ".prompts")
	var lines []string
	for i := range 600 {
		lines = append(lines, "h"+strconv.Itoa(i+1)+"\tl")
	}
	for _, c := range [][2]string{ // the last one's read back below
		{"Fix it", "8c6c8d92dfc9629db098a304705ff137117450bb551fa3021149b83a0bf4e2fa"},
		{"  Fix\n\tthe   CI \n", "1ccb018185da55438316ff5042fd816ab0d3f66fb91f3a4fa88fc02f3e3afc9a"},
	} {
		text, hash := c[0], c[1]
		_ = os.WriteFile(told, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
		if err := PromptTold(text, "agent-pr: fix #1"); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(told)
		if want := strings.Join(lines[101:], "\n") + "\n" + hash + "\tagent-pr: fix #1\n"; string(got) != want {
			t.Errorf("%q: %d lines, want %d", text, strings.Count(string(got), "\n"), strings.Count(want, "\n"))
		}
	}
	if got := source.TaskPrompts()[source.PromptKey("Fix the CI")]; got != "agent-pr: fix #1" {
		t.Errorf("told %q", got)
	}
	mark := filepath.Join(source.AgentsDir(), ".spawning.o:r#1")
	_ = os.WriteFile(mark, nil, 0o644)
	old := filepath.Join(source.AgentsDir(), ".spawning.o:r#2")
	_ = os.WriteFile(old, nil, 0o644)
	_ = os.Chtimes(old, time.Now().Add(-16*time.Minute), time.Now().Add(-16*time.Minute))
	if got := []bool{SpawningNow("o/r#1"), SpawningNow("o/r#2"), SpawningNow("o/r#3")}; !reflect.DeepEqual(got, []bool{true, false, false}) {
		t.Errorf("marks: %v", got)
	}
}

// Told by their hooks, or gone without: killed
func TestSubagentsListed(t *testing.T) {
	w := newWorld(t, list)
	pid := claudeProcess(t, w)
	Tell(Told{State: "running", Harness: "claude", Session: "s1", Transcript: "-", Cwd: t.TempDir(), Quiet: true, PID: pid}, os.Stderr)
	listed := func() string {
		var out strings.Builder
		List(&out)
		rows := source.Parse([]byte(out.String()))
		if len(rows) != 1 {
			t.Fatalf("listed %q", out.String())
		}
		return rows[0].Get("subagents")
	}
	hook := func(id string, done bool) {
		Tell(Told{State: "subagent", Harness: "claude", Session: "s1", Subagent: id, SubagentDone: done}, os.Stderr)
	}
	if got := listed(); got != "0" {
		t.Errorf("none: %s", got)
	}
	for _, id := range []string{"a", "b", "c"} {
		hook(id, false)
	}
	hook("a", true)
	if got := listed(); got != "2" {
		t.Errorf("two: %s", got)
	}
	SubagentsGone("s1", []string{"b", "c", "never"})
	_, err := os.Stat(file("s1") + ".subagents")
	if got := listed(); got != "0" || err == nil {
		t.Errorf("killed: %s", got)
	}
}
