package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/source"
)

// world: a machine of its own: home, runtime directory, the scripts (the
// real libraries, agent-list telling list), kitty on PATH answering ls with
// title and keeping what it's sent (see sent)
type world struct{ home, runtime, scripts, bin string }

func newWorld(t *testing.T, list, title string) *world {
	t.Helper()
	w := &world{home: t.TempDir(), runtime: t.TempDir(), scripts: t.TempDir(), bin: t.TempDir()}
	lib, _ := filepath.Abs("../../scripts/lib")
	_ = os.Symlink(lib, filepath.Join(w.scripts, "lib"))
	_ = os.WriteFile(filepath.Join(w.scripts, "agent-list"), []byte("#!/bin/sh\ncat <<'EOF'\n"+list+"EOF\n"), 0o755)
	_ = os.WriteFile(filepath.Join(w.bin, "kitty"), []byte(`#!/bin/bash
printf '%s\n' "$*" >>"$KITTY_SENT"
case "$*" in *" ls "*) printf '[{"tabs": [{"windows": [{"title": "%s"}]}]}]' "$KITTY_TITLE" ;; *--stdin*) cat >>"$KITTY_SENT"; echo >>"$KITTY_SENT" ;; esac
`), 0o755)
	for k, v := range map[string]string{"HOME": w.home, "XDG_RUNTIME_DIR": w.runtime, "DECK_SCRIPTS": w.scripts,
		"PATH": w.bin + ":" + os.Getenv("PATH"), "KITTY_SENT": w.runtime + "/sent", "KITTY_TITLE": title, "AGENT_HARNESS": ""} {
		t.Setenv(k, v)
	}
	_ = os.MkdirAll(source.AgentsDir(), 0o755)
	return w
}

// sent: what kitty was told, since last asked
func (w *world) sent() string {
	b, _ := os.ReadFile(w.runtime + "/sent")
	_ = os.Remove(w.runtime + "/sent")
	return string(b)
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
	return itoa(cmd.Process.Pid)
}

func itoa(n int) string { return strconv.Itoa(n) }

// sh: a helper of the shell's (source.Shell, on this world's scripts)
func sh(fn string, args ...string) (string, error) { return source.Shell(fn, args...) }

const list = "#session\tstate\tpr\tproject\n" +
	"s1\tidle\to/r#1\tp\n" +
	"s2\tattention\to/r#1\tp\n" +
	"s3\trunning\to/r#2\tp\n" +
	"s4\tmonitoring\to/r#3\tp\n" +
	"s5\tdone\to/r#2\tp\n"

// PRAgent, Free: as pr_agent, agent_free
func TestStates(t *testing.T) {
	newWorld(t, list, "")
	for _, pr := range []string{"o/r#1", "o/r#2", "o/r#3", "o/r#9"} {
		got, err := PRAgent(pr)
		want, werr := sh("pr_agent", pr)
		if got != want || err != nil || werr != nil {
			t.Errorf("%s: %q %v, shell %q %v", pr, got, err, want, werr)
		}
	}
	for _, s := range []string{"s1", "s2", "s3", "s4", "s5", "gone"} {
		got, err := Free(s)
		want, werr := sh("agent_free", s)
		if got != want || (err == nil) != (werr == nil) {
			t.Errorf("%s: %q %v, shell %q %v", s, got, err, want, werr)
		}
	}
}

// Paste, Type, Send: what kitty's told, as agent_paste, agent_type,
// agent_send tell it; a background agent's terminal: the view showing it
func TestKitty(t *testing.T) {
	w := newWorld(t, list, "✳ Fix the flaky test")
	w.agent(t, "s1", "idle", "1", "0", "123", "unix:/k1", "7", "p", "/none", "0", "-", "-", "-", "claude", "-")
	text := "Two\nlines \x1b[31mred\x1b[0m, $HOME and 'quotes'"
	for _, c := range []struct {
		fn   string
		args []string
		run  func() error
	}{
		{"agent_paste", []string{"s1", text}, func() error { return Paste("s1", text) }},
		{"agent_paste", []string{"s1", ""}, func() error { return Paste("s1", "") }},
		{"agent_type", []string{"s1", "!"}, func() error { return Type("s1", "!") }},
		{"agent_send", []string{"s1", text}, func() error { return Send("s1", text) }},
		{"agent_send", []string{"nobody", text}, func() error { return Send("nobody", text) }},
	} {
		err := c.run()
		got := w.sent()
		_, werr := sh(c.fn, c.args...)
		if want := w.sent(); got != want || (err == nil) != (werr == nil) {
			t.Errorf("%s %q: %v\n%q\nshell: %v\n%q", c.fn, c.args, err, got, werr, want)
		}
	}
	// In the background: shown by a view (a claude window titled as it is)
	pid := claudeProcess(t, w)
	transcript := filepath.Join(w.home, "t.jsonl")
	_ = os.WriteFile(transcript, []byte(`{"type":"ai-title","aiTitle":"Something"}`+"\n"+`{"type":"custom-title","customTitle":"Fix the flaky test"}`+"\n"), 0o644)
	w.agent(t, "bg", "running", "1", "0", "-", "-", "-", "p", transcript, "0", "-", "-", "-", "claude", "-")
	w.agent(t, "view", "view", pid, "0", "456", "unix:/k2", "9", "p", "/none", "0", "-", "-", "-", "claude", "-")
	_ = os.WriteFile(filepath.Join(source.AgentsDir(), ".prompts"), nil, 0o644) // (a dot file: no session)
	err := Paste("bg", "hi")
	got := w.sent()
	_, werr := sh("agent_paste", "bg", "hi")
	if want := w.sent(); got != want || err != nil || werr != nil || !strings.Contains(got, "unix:/k2 send-text --match id:9") {
		t.Errorf("%v\n%q\nshell: %v\n%q", err, got, werr, want)
	}
}

func TestStop(t *testing.T) {
	w := newWorld(t, list, "")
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

// claudeTitle, claudeSkills: as claude_title, claude_skills
func TestClaude(t *testing.T) {
	w := newWorld(t, list, "")
	for i, transcript := range []string{
		`{"type":"ai-title","aiTitle":"First"}` + "\n" + `{"type":"ai-title","aiTitle":"` + strings.Repeat("é", 100) + `"}`,
		`{"type":"agent-name","agentName":"Agent"}` + "\n" + `{"type":"custom-title","customTitle":null}` + "\n" + `{"type":"ai-title","aiTitle":"x"}`,
		`{"type":"custom-title","customTitle":""}` + "\n" + `{"type":"agent-name","agentName":"Agent"}`,
		`{"type":"user","message":"no title"}`,
	} {
		file := filepath.Join(w.home, "t.jsonl")
		_ = os.WriteFile(file, []byte(transcript+"\n"), 0o644)
		want, _ := sh("claude_title", file)
		if got := claudeTitle(file); got != want {
			t.Errorf("%d: %q, shell %q", i, got, want)
		}
	}
	skill := func(root, dir, md string) {
		_ = os.MkdirAll(filepath.Join(root, dir), 0o755)
		_ = os.WriteFile(filepath.Join(root, dir, "SKILL.md"), []byte(md), 0o644)
	}
	mine, repo := filepath.Join(w.home, ".claude", "skills"), filepath.Join(w.home, "repo")
	skill(mine, "review", "---\nname: review\ndescription: \"Review the diff\"\n---\nbody\nname: not this\n")
	skill(mine, "deploy", "---\ndescription:   'Ship it'\n---\n")
	skill(mine, "plain", "No frontmatter\nname: x\n")
	skill(mine, ".hidden", "---\nname: hidden\n---\n")
	skill(repo+"/.claude/skills", "review", "---\nname: review\ndescription: the repo's\n---\n")
	skill(repo+"/.claude/skills", "lint", "---\nname: \"lint\"\ndescription: Lint, \"strictly\"\n---\n")
	for _, dir := range []string{"", repo} {
		want, _ := sh("harness_do", "claude", "skills", dir)
		got, err := HarnessDo("claude", "skills", dir)
		if got != want || err != nil {
			t.Errorf("%q: %q %v, shell %q", dir, got, err, want)
		}
	}
	if !claudeAlive(claudeProcess(t, w)) || claudeAlive(itoa(os.Getpid())) || claudeAlive("x1") {
		t.Error("alive: wrong")
	}
}

// PromptTold, SpawningNow: as agent_prompt_told, pr_spawning_now
func TestMarks(t *testing.T) {
	newWorld(t, list, "")
	told := filepath.Join(source.AgentsDir(), ".prompts")
	var lines []string
	for i := range 600 {
		lines = append(lines, "h"+itoa(i+1)+"\tl")
	}
	for _, text := range []string{"Fix it", "  Fix\n\tthe   CI \n"} {
		_ = os.WriteFile(told, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
		_, _ = sh("agent_prompt_told", text, "agent-pr: fix #1")
		want, _ := os.ReadFile(told)
		_ = os.WriteFile(told, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
		if err := PromptTold(text, "agent-pr: fix #1"); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(told)
		if string(got) != string(want) {
			t.Errorf("%q: %d lines, shell %d", text, strings.Count(string(got), "\n"), strings.Count(string(want), "\n"))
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
	for _, pr := range []string{"o/r#1", "o/r#2", "o/r#3"} {
		_, werr := sh("pr_spawning_now", pr)
		if SpawningNow(pr) != (werr == nil) {
			t.Errorf("%s: %v, shell %v", pr, SpawningNow(pr), werr)
		}
	}
	if !reflect.DeepEqual([]bool{SpawningNow("o/r#1"), SpawningNow("o/r#2")}, []bool{true, false}) {
		t.Error("marks: wrong")
	}
}
