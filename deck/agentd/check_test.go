package agentd

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/check"
)

// changed: the world's project, a repository, some code of it changed
func (w *world) changed() (write func(text string)) {
	w.t.Helper()
	write = func(text string) { _ = os.WriteFile(filepath.Join(w.project, "a.rb"), []byte(text), 0o644) }
	write("one\n")
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"},
		{"-c", "user.name=a", "-c", "user.email=a@b", "commit", "-qm", "Base"},
		{"update-ref", "refs/remotes/origin/main", "HEAD"}, {"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main"}} {
		if out, err := exec.Command("git", append([]string{"-C", w.project}, args...)...).CombinedOutput(); err != nil {
			w.t.Fatalf("%v: %v %s", args, err, out)
		}
	}
	write("two\n")
	return write
}

// By hand: what's found is told; the same code isn't checked twice, unless
// asked; none of its agents is deck's
func TestCheck(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	w.changed()
	w.daemon()
	out, err := w.cli("check")
	if err != nil || !strings.Contains(out, "1. is everything people get") || !strings.Contains(out, "Told too: ") || !strings.Contains(out, "a.rb:1") {
		t.Fatalf("%v\n%s", err, out)
	}
	if w.listed() != "" || w.told("notify-send") {
		t.Errorf("listed %q, told %q", w.listed(), w.called())
	}
	t.Setenv("FAKE_CHECK", "none")
	if out, _ = w.cli("check"); !strings.Contains(out, "is everything people get") {
		t.Errorf("checked twice:\n%s", out)
	}
	if out, err = w.cli("check", "--again"); err != nil || !strings.Contains(out, "No problem found") {
		t.Errorf("again: %v\n%s", err, out)
	}
	t.Setenv("FAKE_CHECK", "fail")
	if out, err = w.cli("check", "--again"); err == nil || !strings.Contains(out, "failed, as asked") || strings.Contains(out, "No problem found") {
		t.Errorf("failing: %v\n%s", err, out)
	}
	t.Setenv("FAKE_CHECK", "none")
	if out, err = w.cli("check"); err != nil || !strings.Contains(out, "No problem found") { // a failed one: no answer
		t.Errorf("after it failed: %v\n%s", err, out)
	}
}

// Stopped: by hand, by the code changing, by the daemon ending: told why, its
// processes gone
func TestCheckStopped(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	write := w.changed()
	t.Setenv("FAKE_AGENT_DELAY", "30")
	checkLook = 100 * time.Millisecond
	c := newChecks()
	stopped := func(why string, stop func()) {
		t.Helper()
		file, err := c.check(Request{Dir: w.project}, "fake")
		if err != nil {
			t.Fatal(err)
		}
		w.until("it runs", func() bool {
			r, err := check.Read(file)
			return err == nil && r.Parts[2].State == check.Running
		})
		stop()
		w.until("it's over", func() bool { r, err := check.Read(file); return err == nil && r.Over() })
		if r, _ := check.Read(file); r.Cut != why || r.Whole() {
			t.Errorf("%q, want %q", r.Cut, why)
		}
		if out, _ := exec.Command("pgrep", "-f", w.deck+" agent fake").Output(); len(out) > 0 {
			t.Errorf("%s: still running: %s", why, out)
		}
	}
	stopped("the code changed meanwhile", func() { write("three\n") })
	stopped("stopped", func() {
		if c.stop("/elsewhere", errStopped) || !c.stop(filepath.Join(w.project, "lib"), errStopped) {
			t.Error("not that one's")
		}
	})
	link := filepath.Join(t.TempDir(), "link")
	_ = os.Symlink(w.project, link)
	stopped("stopped", func() {
		if !c.stop(link, errStopped) {
			t.Error("through a link: not found")
		}
	})
	checkLook = time.Hour // the last look's to see
	t.Setenv("FAKE_AGENT_DELAY", "1")
	stopped("the code changed meanwhile", func() { write("four\n") })
	checkLook = 100 * time.Millisecond
	t.Setenv("FAKE_AGENT_DELAY", "30")
	stopped("deck's daemon restarted", c.close)
	if _, err := c.check(Request{Dir: w.project}, "fake"); err == nil {
		t.Error("started, closing")
	}
}

// Claude's can only read, and is held to the schema
func TestClaudeCheck(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", home)
	c := &claude{}
	if line, err := c.check("", "", nil); err != nil || slices.Contains(line, "--settings") {
		t.Errorf("no settings of mine: %v %v", line, err)
	}
	_ = os.Mkdir(filepath.Join(home, ".claude"), 0o755)
	_ = os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(`{"model":"opus","env":{"A":"b"},"permissions":{"allow":["Bash(rm:*)"]},"hooks":{"Stop":[]}}`), 0o644)
	line, err := c.check("Mind this", "{}", []string{"bin/ask --ro"})
	if err != nil {
		t.Fatal(err)
	}
	mine := line[slices.Index(line, "--settings")+1]
	b, _ := os.ReadFile(mine)
	if info, err := os.Stat(mine); err != nil || info.Mode().Perm() != 0o600 || string(b) != `{"env":{"A":"b"},"model":"opus"}` {
		t.Errorf("my settings, what they allow and run aside: %v %s", err, b)
	}
	for _, want := range [][]string{{"--permission-mode", "manual"}, {"--permission-prompts", "none"}, {"--tools", "Bash,Read"},
		{"--json-schema", "{}"}, {"--append-system-prompt", "Mind this"}, {"--setting-sources", ""}, {"--allowedTools", "Bash(bin/ask --ro:*)"}, {"-p", "--no-session-persistence"}} {
		if i := slices.Index(line, want[0]); i < 0 || line[i+1] != want[1] {
			t.Errorf("no %v in %v", want, line)
		}
	}
	answer, tokens, cost, err := c.checked([]byte(`{"is_error":false,"result":"x","structured_output":{"right":2},"total_cost_usd":0.5,"usage":{"output_tokens":12}}`))
	if err != nil || string(answer) != `{"right":2}` || tokens != 12 || cost != 0.5 {
		t.Errorf("%s %d %f %v", answer, tokens, cost, err)
	}
	for out, want := range map[string]string{`{"is_error":true,"result":"Over your limit"}`: "Over your limit", `{"result":""}`: "no answer", "oops": "not claude's JSON"} {
		if _, _, _, err := c.checked([]byte(out)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", out, err)
		}
	}
}
