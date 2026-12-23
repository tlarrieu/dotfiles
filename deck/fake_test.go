package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	lifecycle "deck/agents"
	"deck/source" // (agents: the test's agents directory)
)

// TestFakeHarness: the agents' commands' checks (fake-test's, before it
// went): the fake harness (deck/agents/fake.go) driven through them
// (agent-state, agent-list, agent-spawn, agent-sweep, agent-jump,
// agent-pr), each step's outcome checked: they need nothing Claude's.
// Black-box: run as commands of this deck, built for the test (DECK_BIN,
// first on PATH too). In a throwaway directory
// (state, runtime files, a git repository and its agent worktree), kitty,
// notifications, sounds and awesome stubbed: nothing shows on screen,
// nothing of the live agents is touched
func TestFakeHarness(t *testing.T) {
	if testing.Short() {
		t.Skip("drives the agents' commands for some seconds")
	}
	// (not t.TempDir: what the scripts leave in the background, a refresh,
	// may still write there as the test ends)
	T, err := os.MkdirTemp("", "deck-fake-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		time.Sleep(time.Second)
		_ = os.RemoveAll(T)
	})
	for _, d := range []string{"bin", "run", "state", "home/.config"} {
		if err := os.MkdirAll(filepath.Join(T, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	deck := filepath.Join(T, "bin", "deck")
	build := exec.Command("go", "build", "-o", deck, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	calls := filepath.Join(T, "calls")
	// Stubs: each logs its call; kitty saves the session it's given; setsid
	// runs kitty at once (its session read next), the rest in the
	// background (local-work's refresh, notifications waiting for a click).
	// An agent's notifications (waiting for a click) get an id, to close
	stub := func(name, body string) {
		if err := os.WriteFile(filepath.Join(T, "bin", name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []string{"notify-send", "paplay", "awesome-client", "gdbus"} {
		body := fmt.Sprintf("echo \"%s $*\" >>\"%s\"\n", s, calls)
		if s == "notify-send" {
			body += "case \" $* \" in *\" --wait \"*) echo 7 ;; esac\n"
		}
		stub(s, body)
	}
	stub("kitty", fmt.Sprintf("while [ $# -gt 0 ]; do [ \"$1\" = --session ] && cp \"$2\" \"%s/session\"; shift; done\n", T))
	stub("setsid", "[ \"$1\" = -f ] && shift\n[ \"$1\" = kitty ] && exec \"$@\"\n\"$@\" >/dev/null 2>&1 &\n")

	var env []string
	for _, e := range os.Environ() {
		switch strings.SplitN(e, "=", 2)[0] {
		case "PATH", "XDG_RUNTIME_DIR", "XDG_STATE_HOME", "XDG_CACHE_HOME", "FAKE_AGENT_DELAY", "FAKE_TOOL_SECONDS", "WINDOWID", "KITTY_LISTEN_ON",
			"KITTY_WINDOW_ID", "AGENT_HARNESS", "AGENT_NOTIFICATION", "DECK_BIN", "DECK_AGENT", "HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME":
			continue
		}
		env = append(env, e)
	}
	env = append(env, "PATH="+filepath.Join(T, "bin")+":"+os.Getenv("PATH"), "XDG_RUNTIME_DIR="+filepath.Join(T, "run"),
		"XDG_STATE_HOME="+filepath.Join(T, "state"), "XDG_CACHE_HOME="+filepath.Join(T, "cache"), "FAKE_AGENT_DELAY=0.2", "FAKE_TOOL_SECONDS=1",
		"DECK_BIN="+deck,
		// (its home too: what's left in the background, local-work, a
		// freshen, would work on my clones, their slots unknown to it)
		"HOME="+filepath.Join(T, "home"), "XDG_CONFIG_HOME="+filepath.Join(T, "home", ".config"))
	if err := os.WriteFile(filepath.Join(T, "home", ".gitconfig"), []byte("[user]\n\tname = Test\n\temail = test@example.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	agents := filepath.Join(T, "run", "agents")

	run := func(dir string, extra []string, name string, args ...string) string {
		cmd := exec.Command(name, args...)
		cmd.Dir, cmd.Env = dir, append(append([]string{}, env...), extra...)
		out, _ := cmd.Output()
		return string(out)
	}
	// script: one of deck's commands, by its name (agent-list: deck agent list)
	script := func(name string, args ...string) string {
		return run(T, nil, deck, append(append([]string{}, source.Commands[name]...), args...)...)
	}
	start := time.Now()
	check := func(what string, ok bool) {
		t.Helper()
		t.Logf("%5.1fs %s", time.Since(start).Seconds(), what)
		if !ok {
			t.Errorf("FAIL  %s", what)
		}
	}
	// until: f, true within 10 seconds
	until := func(f func() bool) bool {
		for range 100 {
			if f() {
				return true
			}
			time.Sleep(100 * time.Millisecond)
		}
		return false
	}
	// record: the only agent's, from agent-list: <state> <pr> <project>
	record := func() string {
		lines := strings.Split(script("agent-list"), "\n")
		if len(lines) < 2 || lines[1] == "" {
			return ""
		}
		f := strings.Split(lines[1], "\t")
		if len(f) < 6 {
			return lines[1]
		}
		return f[1] + " " + f[5] + " " + f[4]
	}
	is := func(want string) func() bool { return func() bool { return record() == want } }
	// reach: waited for, to go on (never: no use going on)
	reach := func(want string) {
		t.Helper()
		if !until(is(want)) {
			t.Fatalf("never %q: %q", want, record())
		}
	}
	stateFile := func() string {
		files, _ := filepath.Glob(filepath.Join(agents, "*"))
		for _, f := range files {
			if info, err := os.Stat(f); err == nil && info.Mode().IsRegular() && !strings.HasPrefix(filepath.Base(f), ".") {
				return f
			}
		}
		return ""
	}
	field := func(n int) string {
		b, _ := os.ReadFile(stateFile())
		f := strings.Fields(string(b))
		if n <= len(f) {
			return f[n-1]
		}
		return ""
	}
	called := func(s string) func() bool {
		return func() bool { b, _ := os.ReadFile(calls); return strings.Contains(string(b), s) }
	}
	reset := func() { _ = os.WriteFile(calls, nil, 0o644) }

	// A project to work in: a git repository
	project := filepath.Join(T, "fakeproject")
	create := exec.Command("sh", "-c", "git init -q \"$1\" && git -C \"$1\" commit -q --allow-empty -m init", "sh", project)
	create.Env = env
	if out, err := create.CombinedOutput(); err != nil {
		t.Fatalf("git: %v\n%s", err, out)
	}
	// agent: a fake agent, in dir, on prompt; its stdin, to tell it more
	agent := func(dir, prompt string) (*exec.Cmd, io.WriteCloser) {
		cmd := exec.Command(deck, "agent", "fake", "--", prompt)
		cmd.Dir, cmd.Env = dir, env
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		return cmd, in
	}
	say := func(in io.Writer, line string) { _, _ = io.WriteString(in, line+"\n") }

	t.Log("-- a fake agent's turns (agent-state, agent-list)")
	// Its spawn under way (as agent-pr marks it), before it's up
	_ = os.MkdirAll(agents, 0o755)
	spawning := filepath.Join(agents, ".spawning.acme:app#42")
	_ = os.WriteFile(spawning, nil, 0o644)
	script("agent-pr", "review", "acme/app", "42")
	check("another spawn on its pull request, before it's up: none, told so", called("is starting already")())
	icon := filepath.Join(T, "cache", "deck", "claude.png")
	check("under the default harness's icon, written out", called("--icon="+icon)() && func() bool { _, err := os.Stat(icon); return err == nil }())
	reset() // (told under the default harness's icon)
	cmd, in := agent(project, "Fix https://github.com/acme/app/pull/42 for me")
	check("its first turn ends: done, on the pull request its prompt names", until(is("done acme/app#42 fakeproject")))
	check("its state file tells its harness", field(13) == "fake")
	_, err = os.Stat(spawning)
	check("up: its spawn's mark dropped", os.IsNotExist(err))
	check("told: Done, with its name and last words", until(called("Done: fakeproject #42 Did: Fix https://github.com/acme/app/pull/42 for me")))
	check("under no icon (the fake harness has none)", !called("--icon")())
	check("with no sound (none either)", !called("paplay")())
	reset()
	script("agent-pr", "review", "acme/app", "42")
	check("another spawn on its pull request, once up: none, told so (no jump)", called("An agent is on acme/app#42 already")())
	check("and no jump to it", !called("Can't find this agent's terminal")())
	t.Setenv("XDG_RUNTIME_DIR", filepath.Dir(agents)) // (agents.Title reads its state file there)
	check("its title", lifecycle.Title(filepath.Base(stateFile())) == "Fix https://github.com/acme/app/pull/42 for me")
	say(in, "?Which branch")
	check("asking something: attention", until(is("attention acme/app#42 fakeproject")))
	check("told: what it asks", until(called("fakeproject #42 Which branch")))
	say(in, "main")
	check("answered: done again", until(is("done acme/app#42 fakeproject")))
	say(in, "!Run it")
	check("asking permission: attention", until(is("attention acme/app#42 fakeproject")))
	reset() // (closes before, from earlier turns)
	say(in, "y")
	check("granted, its tool running (no hook telling): running", until(is("running acme/app#42 fakeproject")))
	check("its notification closed", until(called("CloseNotification 7")))
	check("its tool over: done", until(is("done acme/app#42 fakeproject")))
	say(in, "/quit")
	check("ended: gone from the list", until(is("")))
	check("its state file too", stateFile() == "")
	in.Close()
	_ = cmd.Wait()

	t.Log("-- a fake agent killed (agent-list prunes it)")
	cmd, in = agent(project, "Something")
	check("listed while it runs", until(is("done - fakeproject")))
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	check("dead: pruned", until(is("")))
	in.Close()

	t.Log("-- its own spawn's mark, the agent up on no pull request")
	// Swept from under it, say: tied to it no more. Its mark held i off
	// for 15 minutes; a later spawn's, made since it started, stays
	mine := filepath.Join(agents, ".spawning.acme:app#43")
	_ = os.WriteFile(mine, []byte("Fix it\n"), 0o644)
	env = append(env, "DECK_SPAWNING="+mine)
	cmd, in = agent(project, "Something")
	reach("done - fakeproject")
	_, err = os.Stat(mine)
	check("its spawn's mark dropped as it's up", os.IsNotExist(err))
	_ = os.WriteFile(mine, []byte("Fix it\n"), 0o644)
	later := time.Now().Add(time.Hour)
	_ = os.Chtimes(mine, later, later)
	say(in, "Again")
	reach("done - fakeproject")
	_, err = os.Stat(mine)
	check("a later spawn's kept", err == nil)
	env = env[:len(env)-1]
	_ = os.Remove(mine)
	say(in, "/quit")
	reach("")
	in.Close()
	_ = cmd.Wait()

	t.Log("-- spawning one (agent-spawn), run by the daemon")
	daemon := exec.Command(deck, "agentd")
	daemon.Env = env
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = daemon.Process.Signal(syscall.SIGTERM); _ = daemon.Wait() })
	if !until(func() bool { return strings.HasPrefix(run(T, nil, deck, "agentd", "list"), "#id") }) {
		t.Fatal("the daemon never answers")
	}
	agentd := func() []string { // (the last one's: its id, its directory)
		rows := strings.Split(strings.TrimSpace(run(T, nil, deck, "agentd", "list")), "\n")
		f := strings.Split(rows[len(rows)-1], "\t")
		return []string{f[0], f[len(f)-1]}
	}
	run(T, []string{"AGENT_HARNESS=fake", "AGENT_DIR=" + project, "AGENT_PR=sentry:42"}, deck, "agent", "spawn", "Do it")
	check("told: launched, in the fake harness's name", called("agents.spawn.launched --urgency=normal Fake")())
	spawned := agentd()
	worktree := spawned[1]
	info, err := os.Stat(worktree)
	check("in an agent worktree of its own", err == nil && info.IsDir() && worktree != project)
	check("on its row, its prompt told", until(is("done sentry:42 "+filepath.Base(worktree))))
	run(T, nil, deck, "agentd", "stop", spawned[0])
	check("stopped: gone", until(is("")))
	run(T, []string{"AGENT_HARNESS=nope", "AGENT_DIR=" + project}, deck, "agent", "spawn", "Do it")
	check("a harness the daemon doesn't know: not started, told why", called("deck can't drive the nope harness")())

	t.Log("-- its worktree (agent-sweep)")
	// Every slot not fresh, the sweep free to drop them: its worktree's, and
	// the one the nope harness's spawn set up before failing (fresh, it'd
	// have the sweep wait its minute out, then sweep again)
	slots, _ := filepath.Glob(filepath.Join(T, "state", "agents", "slots", "*", "[0-9]*"))
	old := time.Now().Add(-2 * time.Minute)
	for _, s := range slots {
		_ = os.Chtimes(s, old, old)
	}
	cmd, in = agent(worktree, "Something")
	reach("done sentry:42 " + filepath.Base(worktree)) // (its row still, the worktree's)
	script("agent-sweep")
	_, err = os.Stat(worktree)
	check("kept while a fake agent runs in it", err == nil)
	slotFree := func() bool {
		slots, _ := filepath.Glob(filepath.Join(T, "state", "agents", "slots", "*", "[0-9]*"))
		for _, s := range slots {
			if b, _ := os.ReadFile(s); strings.HasPrefix(string(b), worktree+" ") {
				return false
			}
		}
		return true
	}
	say(in, "/quit")
	in.Close()
	_ = cmd.Wait()
	check("its slot freed once its session ended (a sweep behind, no window closing)", until(slotFree))
	_, err = os.Stat(worktree)
	check("kept once it stopped (a pool slot)", err == nil)
	head := exec.Command("git", "-C", worktree, "symbolic-ref", "-q", "HEAD")
	check("on a detached HEAD", head.Run() != nil)
	run(T, []string{"AGENT_HARNESS=fake", "AGENT_DIR=" + project}, deck, "agent", "spawn", "Do it again")
	spawned = agentd()
	check("the next spawn reuses it", spawned[1] == worktree)
	times, _ := os.ReadFile(filepath.Join(T, "state", "deck", "spawn-times"))
	check("timed as reused", strings.Contains(string(times), " worktree-reused\n"))
	check("its slot taken again", !slotFree())
	run(T, nil, deck, "agentd", "stop", spawned[0])
	reach("")

	t.Log("-- jumping to one (agent-jump)")
	cmd, in = agent(project, "Something")
	reach("done - fakeproject")
	reset()
	script("agent-jump")
	check("picked (done): deck brought up on it", called(`require("deck").show()`)())
	say(in, "/quit")
	in.Close()
	_ = cmd.Wait()
}
