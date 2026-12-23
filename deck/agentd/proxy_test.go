package agentd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What of claude's, as typed, is a session for the daemon, what the real
// one's
func TestProxied(t *testing.T) {
	const id = "01234567-89ab-cdef-0123-456789abcdef"
	for args, want := range map[string]string{
		"":                             "| |",
		"fix the bug":                  "fix the bug| |",
		"/daily":                       "/daily| |",
		"-- -p is odd":                 "-p is odd| |",
		"--model opus hi":              "hi| |--model opus",
		"hi --model=opus":              "hi| |--model opus",
		"--model= hi":                  "hi| |",
		"-c":                           "|last|",
		"--continue and then":          "and then|last|",
		"-r " + id:                     "|" + id + "|",
		"--resume=" + id + " go":       "go|" + id + "|",
		"--permission-mode plan think": "think| |--permission-mode plan",
		"-r":                           "real", "-r some-name": "real", "--model": "real",
		"-p hi": "real", "hi -p": "real", "mcp list": "real", "update": "real", "--help": "real", "--worktree x": "real",
		"--dangerously-skip-permissions": "real",
	} {
		q, ok, err := proxied(strings.Fields(args), func() string { return "last" })
		got := "real"
		if ok {
			got = fmt.Sprintf("%s|%s|%s", q.Prompt, q.Resume, strings.Join(q.Args, " "))
			want = strings.ReplaceAll(want, "| |", "||")
		}
		if got != want || err != nil {
			t.Errorf("%q: %q %v, want %q", args, got, err, want)
		}
	}
	if _, ok, err := proxied([]string{"-c"}, func() string { return "" }); !ok || err == nil {
		t.Error("nothing to continue: no error")
	}
}

func TestLastSession(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	if got := lastSession(dir); got != "" {
		t.Errorf("none: %q", got)
	}
	for i, id := range []string{"00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002", "agent-x"} {
		f := claudeTranscript(dir, id)
		_ = os.MkdirAll(filepath.Dir(f), 0o755)
		_ = os.WriteFile(f, nil, 0o644)
		at := time.Now().Add(time.Duration(i-5) * time.Hour)
		_ = os.Chtimes(f, at, at)
	}
	if got := lastSession(dir); !strings.HasSuffix(got, "2") {
		t.Errorf("last: %q", got)
	}
}

// Trusted: where Claude was told so, and under; a worktree of a repository
// that is; not one that only claims to be; where I said yes, there alone
func TestTrusted(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	repo, wt, fake, other := filepath.Join(home, "repo"), filepath.Join(home, "wt"), filepath.Join(home, "fake"), filepath.Join(home, "other")
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-c", "user.name=Ada", "-c", "user.email=ada@example.com"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", args, out)
		}
	}
	git("init", "-q", repo)
	git("-C", repo, "commit", "-q", "--allow-empty", "-m", "first")
	git("-C", repo, "worktree", "add", "-q", "--detach", wt)
	for _, d := range []string{filepath.Join(repo, "sub"), fake, filepath.Join(other, "sub")} {
		_ = os.MkdirAll(d, 0o755)
	}
	_ = os.WriteFile(filepath.Join(fake, ".git"), []byte("gitdir: "+repo+"/.git/worktrees/wt\n"), 0o644)
	_ = os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"projects": {"`+repo+`": {"hasTrustDialogAccepted": true}, "`+other+`": {}}}`), 0o644)
	check := func(dir string, want bool) {
		t.Helper()
		if got := trusted(dir); got != want {
			t.Errorf("%s: %v", dir, got)
		}
	}
	check(repo, true)
	check(filepath.Join(repo, "sub"), true)
	check(wt, true)
	check(fake, false)
	check(other, false)
	var out strings.Builder
	if askTrust(other, strings.NewReader("\n"), &out) || trusted(other) {
		t.Error("trusted, unsaid")
	}
	if !askTrust(other, strings.NewReader("y\n"), &out) {
		t.Error("yes: not trusted")
	}
	check(other, true)
	check(filepath.Join(other, "sub"), false)
}

// The real claude in our place, what isn't a session's: its arguments, my
// settings; no terminal: it too
func TestRealClaude(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	_ = os.WriteFile(filepath.Join(w.dir, "bin", "claude"), []byte("#!/bin/sh\necho \"real $*\"\nexit 3\n"), 0o755)
	_ = os.MkdirAll(filepath.Join(w.dir, "config", "claude"), 0o755)
	_ = os.WriteFile(filepath.Join(w.dir, "config", "claude", "settings.json"), []byte("{}"), 0o644)
	for _, args := range []string{"mcp list", "--help", "hello"} {
		out, err := w.cli(append([]string{"claude"}, strings.Fields(args)...)...)
		if e, ok := err.(*exec.ExitError); !ok || e.ExitCode() != 3 || out != "real --settings "+w.dir+"/config/claude/settings.json "+args {
			t.Errorf("%s: %q %v", args, out, err)
		}
	}
}

// What a spawn says of its agent: its row, as nothing it works on tells
// one, its spawn's mark dropped; its own environment; one gone by itself:
// told
func TestSpawnOwn(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	_ = os.WriteFile(filepath.Join(w.dir, "bin", "claude"), []byte("#!/bin/sh\nenv >\"$HOME/env\"\necho \"$*\" >\"$HOME/args\"\nread -r l\nread -r l\necho no luck >&2\nexit 7\n"), 0o755)
	w.daemon()
	mark := filepath.Join(w.dir, "run", "agents", ".spawning.acme:app#7")
	_ = os.MkdirAll(filepath.Dir(mark), 0o755)
	_ = os.WriteFile(mark, nil, 0o644)
	c := w.client()
	r := w.ask(c, Request{Do: "spawn", Harness: "claude", Dir: w.project, Row: "acme/app#7", Context: "Mind this", Own: []string{"DECK_ROW=acme/app#7"},
		Env: append(os.Environ(), "DECK_ROW=other")})
	id := r.Agents[0].ID
	w.until("its row told", func() bool {
		b, _ := os.ReadFile(filepath.Join(w.dir, "run", "agents", id))
		f := strings.Fields(string(b))
		return len(f) > 9 && f[9] == "acme/app#7"
	})
	w.until("its mark dropped", func() bool { return !exists(mark) })
	w.until("run", func() bool { return exists(filepath.Join(w.dir, "args")) })
	env, _ := os.ReadFile(filepath.Join(w.dir, "env"))
	if !strings.Contains(string(env), "DECK_ROW=acme/app#7\n") || strings.Contains(string(env), "DECK_ROW=other") {
		t.Errorf("its environment: %s", env)
	}
	w.ask(c, Request{Do: "prompt", Agent: id, Prompt: "Go"})
	w.until("its fall told", func() bool {
		b, _ := os.ReadFile(w.calls)
		return strings.Contains(string(b), "agents.spawn.failed") && strings.Contains(string(b), "no luck")
	})
}
