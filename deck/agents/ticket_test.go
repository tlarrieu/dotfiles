package agents

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"deck/source"
)

// Started for a ticket or a project: on it still once its branch has a pull request, told
// by the daemon or by a subagent's hook. Started for none: on that one
func TestTicketKept(t *testing.T) {
	newWorld(t, "")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	asAda(t)
	dir := filepath.Join(t.TempDir(), "app")
	run(t, ".", "init", "-q", "-b", "me/x-1/a", dir)
	run(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	run(t, dir, "remote", "add", "origin", "git@github.com:acme/app.git")
	queue := filepath.Join(source.StateHome(), "github", "merge-queue")
	_ = os.MkdirAll(queue, 0o755)
	_ = os.WriteFile(filepath.Join(queue, "queue.tsv"), []byte("#kind\trepo\tnumber\tbranch\nother\tacme/app\t7\tme/x-1/a\n"), 0o644)

	told := func(session, state, row string) string {
		Tell(Told{State: state, Harness: "fake", Session: session, Transcript: "-", Cwd: dir, Turn: true, Quiet: true, Row: row,
			PID: strconv.Itoa(os.Getpid())}, io.Discard)
		return source.ReadAgent(session).Get("pr")
	}
	for _, c := range []struct{ session, row, want string }{
		{"s1", "linear:X-1", "linear:X-1"}, {"s1", "", "linear:X-1"}, {"s2", "", "acme/app#7"}, {"s3", "acme/app#9", "acme/app#7"},
		{"s4", "project:p1", "project:p1"}, {"s4", "", "project:p1"},
	} {
		if got := told(c.session, "running", c.row); got != c.want {
			t.Errorf("%s, started for %q: on %s, want %s", c.session, c.row, got, c.want)
		}
	}
}

// agent-pr where its branch is checked out by an agent: a ticket's, another
// one spawned, on the branch if the first can leave it, else off it, the first
// left alone; the pull request's own, told
func TestPRApartFromTicket(t *testing.T) {
	const branch = "me/x-1/a"
	for name, c := range map[string]struct {
		on, state     string
		dirty, unsent bool
		spawns, aside bool
	}{
		"a ticket's, idle":        {on: "linear:X-1", state: "idle", spawns: true, aside: true},
		"a ticket's, done":        {on: "linear:X-1", state: "done", spawns: true, aside: true},
		"a ticket's, at work":     {on: "linear:X-1", state: "running", spawns: true},
		"a ticket's, monitoring":  {on: "linear:X-1", state: "monitoring", spawns: true},
		"a ticket's, changes":     {on: "linear:X-1", state: "idle", dirty: true, spawns: true},
		"a ticket's, not pushed":  {on: "linear:X-1", state: "idle", unsent: true, spawns: true},
		"the pull request's, own": {on: "-", state: "idle"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, "#started\tstate\tsince\tsession\tproject\tpr\n1\t"+c.state+"\t1\ts1\tapp\t"+c.on+"\n")
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			asAda(t)
			asked := w.daemon(t)
			for _, k := range []string{"AGENT_CONTEXT", "AGENT_PR", "AGENT_DIR", "AGENT_IN_PLACE", "AGENT_AT", "AGENT_BRANCH", "DECK_SPAWN"} {
				t.Setenv(k, "")
			}
			origin, clone, theirs := filepath.Join(t.TempDir(), "acme", "app"), filepath.Join(w.home, "dev", "app"), filepath.Join(t.TempDir(), "theirs")
			run(t, ".", "init", "-q", "-b", "main", origin)
			run(t, origin, "commit", "-q", "--allow-empty", "-m", "base")
			_ = os.MkdirAll(filepath.Dir(clone), 0o755)
			run(t, ".", "clone", "-q", origin, clone)
			run(t, clone, "worktree", "add", "-q", "-b", branch, theirs)
			head := run(t, theirs, "rev-parse", "HEAD")
			if c.dirty {
				_ = os.WriteFile(filepath.Join(theirs, "new"), nil, 0o644)
			}
			if c.unsent {
				run(t, theirs, "commit", "-q", "--allow-empty", "-m", "more")
			}
			was := run(t, theirs, "rev-parse", "HEAD")
			_ = os.WriteFile(filepath.Join(w.bin, "gh"), []byte("#!/bin/sh\nprintf '"+branch+"\\tmain\\t"+head+"\\n'\n"), 0o755)
			_ = os.WriteFile(filepath.Join(w.bin, "notify-send"), []byte("#!/bin/sh\n"), 0o755)
			_ = writeFile(file("s1"), source.Record{"state": c.state, "pid": strconv.Itoa(os.Getpid()), "harness": "claude", "pr": c.on, "root": theirs, "daemon": "yes"})

			if code := PR([]string{"--prompt", "Look at it", "fix", "acme/app", "7"}, os.Stderr); code != 0 {
				t.Fatalf("exit %d", code)
			}
			reqs := asked()
			var did []string
			for _, q := range reqs {
				did = append(did, q.Do)
			}
			want := "prompt"
			if c.aside {
				want = "shell spawn"
			} else if c.spawns {
				want = "spawn"
			}
			if got := strings.Join(did, " "); got != want {
				t.Fatalf("asked %s, want %s", got, want)
			}
			theirBranch, at := run(t, theirs, "branch", "--show-current"), run(t, theirs, "rev-parse", "HEAD")
			if at != was || (theirBranch == "") != c.aside {
				t.Errorf("the first's: on %q at %s, was at %s", theirBranch, at, was)
			}
			if !c.spawns {
				return
			}
			q, its := reqs[len(reqs)-1], ""
			if c.aside {
				its = branch
			}
			if q.Row != "acme/app#7" || q.Dir == theirs || q.Dir == clone || run(t, q.Dir, "rev-parse", "HEAD") != head ||
				run(t, q.Dir, "branch", "--show-current") != its {
				t.Errorf("the new one's: %+v", q)
			}
			if told := strings.Contains(q.Context, "its ticket's agent has "+branch+" checked out"); told == c.aside {
				t.Errorf("told it's off its branch: %v", told)
			}
		})
	}
}
