package agents

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"deck/agentd/wire"
	"deck/source"
)

// stubs: what reaches the desktop, and deck's own commands behind, only
// written down: a line each
func (w *world) stubs(t *testing.T) func() string {
	t.Helper()
	dir, err := os.MkdirTemp("", "told-") // one detached may write late: not t.TempDir's, which would fail
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	log := filepath.Join(dir, "log")
	for name, script := range map[string]string{
		"notify-send": `echo "notify-send $*" >>LOG; echo 7`,
		"gdbus":       `echo "gdbus $*" >>LOG`,
		"awesome-client": `case $1 in
*emit_signal*) echo ping >>LOG ;;
*) echo "   boolean ${SHOWN:-false}" ;;
esac`,
		"setsid": `shift
if [ "$1" = sh ]; then echo "notify $6 $7: $8 | $9" >>LOG; else echo "$*" | sed "s#$DECK_BIN#deck#" >>LOG; fi`,
		"deck": `case "$*" in
'agent list') cat "$0.agents" ;;
'track merge-queue --cached') cat "$0.queue" ;;
*) exit 3 ;;
esac`,
	} {
		_ = os.WriteFile(filepath.Join(w.bin, name), []byte("#!/bin/sh\n"+strings.ReplaceAll(script, "LOG", "'"+log+"'")+"\n"), 0o755)
	}
	w.lists("agents", "")
	w.lists("queue", "")
	return func() string { b, _ := os.ReadFile(log); return string(b) }
}

// lists: what deck agent list (agents) or merge-queue --cached (queue) tells
func (w *world) lists(what, rows string) {
	_ = os.WriteFile(filepath.Join(w.bin, "deck."+what), []byte(rows), 0o644)
}

// prWorld: acme/app#7, its head branch feature a commit ahead of main, on
// origin; my clone, on main, feature not there yet
type prWorld struct {
	*world
	t                         *testing.T
	origin, clone, base, head string
	asked                     func() []wire.Request
	told                      func() string
}

func newPRWorld(t *testing.T) *prWorld {
	t.Helper()
	p := &prWorld{world: newWorld(t, ""), t: t}
	for _, k := range []string{"AGENT_SLOTS", "GIT_SSH", "GIT_SSH_COMMAND"} {
		t.Setenv(k, "")
	}
	for _, k := range []string{"XDG_STATE_HOME", "XDG_CONFIG_HOME", "TMPDIR"} {
		t.Setenv(k, t.TempDir())
	}
	asAda(t)
	p.told = p.stubs(t)
	p.asked = p.daemon(t)
	p.origin, p.clone = filepath.Join(t.TempDir(), "acme", "app"), filepath.Join(p.home, "dev", "app")
	run(t, ".", "init", "-q", "-b", "main", p.origin)
	run(t, p.origin, "commit", "-q", "--allow-empty", "-m", "base")
	p.base = run(t, p.origin, "rev-parse", "HEAD")
	run(t, p.origin, "switch", "-q", "-c", "feature")
	run(t, p.origin, "commit", "-q", "--allow-empty", "-m", "work")
	p.head = run(t, p.origin, "rev-parse", "HEAD")
	run(t, p.origin, "update-ref", "refs/pull/7/head", p.head)
	run(t, p.origin, "switch", "-q", "main")
	_ = os.MkdirAll(filepath.Dir(p.clone), 0o755)
	run(t, ".", "clone", "-q", p.origin, p.clone)
	p.gh("feature", p.head)
	return p
}

// gh: what gh tells of the pull request; branch "": it fails
func (p *prWorld) gh(branch, head string) {
	script := "exit 1"
	if branch != "" {
		script = `printf '` + branch + `\tmain\t` + head + `\n'`
	}
	_ = os.WriteFile(filepath.Join(p.bin, "gh"), []byte("#!/bin/sh\n"+script+"\n"), 0o755)
}

// checkout: a worktree of mine on feature
func (p *prWorld) checkout() string {
	dir := filepath.Join(p.t.TempDir(), "mine")
	run(p.t, p.clone, "worktree", "add", "-q", "--track", "-b", "feature", dir, "origin/feature")
	return dir
}

// runs: s1, an agent of the daemon's, in state, on row, in root
func (p *prWorld) runs(state, row, root string) {
	p.lists("agents", "#started\tstate\tsince\tsession\tproject\tpr\n1\t"+state+"\t1\ts1\tapp\t"+row+"\n")
	_ = writeFile(file("s1"), source.Record{"state": state, "pid": strconv.Itoa(os.Getpid()), "harness": "fake", "pr": row, "root": root, "daemon": "yes"})
}

func (p *prWorld) commit(dir string) { run(p.t, dir, "commit", "-q", "--allow-empty", "-m", "more") }

const pr7 = "acme/app#7"

func TestPRUsage(t *testing.T) {
	p := newPRWorld(t)
	for _, args := range [][]string{{}, {"fix"}, {"fix", "acme/app"}, {"merge", "acme/app", "7"}, {"--prompt", "Look", "push", "acme/app", "7"},
		{"--prompt"}, {"--in"}} {
		var errs strings.Builder
		if code := PR(args, &errs); code != 2 || !strings.HasPrefix(errs.String(), "Usage: agent-pr") {
			t.Errorf("%v: exit %d, %q", args, code, errs.String())
		}
	}
	var errs strings.Builder
	dir := t.TempDir()
	if code := PR([]string{"--in", dir, "fix", "acme/app", "7"}, &errs); code != 2 || errs.String() != "agent-pr: not a checkout: "+dir+"\n" {
		t.Errorf("no checkout: exit %d, %q", code, errs.String())
	}
	if len(p.asked()) != 0 || p.told() != "" {
		t.Errorf("asked %v, told %s", p.asked(), p.told())
	}
}

// No agent started, nor told: why, told me; unspawned: kept for its row
func TestPRNothingDone(t *testing.T) {
	absent := strings.Repeat("a", 40)
	for name, c := range map[string]struct {
		args            string
		setup           func(p *prWorld)
		code            int
		told, unspawned string
	}{
		"an agent on it": {args: "fix", setup: func(p *prWorld) { p.runs("idle", pr7, p.clone) },
			told: "An agent is on acme/app#7 already"},
		"an agent in its checkout": {args: "fix", setup: func(p *prWorld) { p.runs("idle", "-", p.checkout()) },
			told: "An agent is on acme/app#7 already"},
		"one starting": {args: "review", setup: func(p *prWorld) { touch(spawningMark(pr7)) },
			told: "An agent to review acme/app#7 is starting already"},
		"push, no checkout": {args: "push", told: pr7 + ": nothing to push"},
		"push, all pushed":  {args: "push", setup: func(p *prWorld) { p.checkout() }, told: pr7 + ": nothing to push"},
		"push, its agent's all pushed": {args: "push", setup: func(p *prWorld) { p.runs("idle", pr7, p.checkout()) },
			told: pr7 + ": nothing to push"},
		"nothing to fix": {args: "fix", setup: func(p *prWorld) {
			p.lists("queue", "#repo\tnumber\tthreads\tcomments\tci\treview\nacme/app\t7\t0\t-\tSUCCESS\tAPPROVED\n")
		}, told: "Nothing to fix on acme/app#7", unspawned: "Nothing to fix: no conflict"},
		"no clone": {args: "fix", setup: func(p *prWorld) { _ = os.RemoveAll(p.clone) }, code: 1,
			told: "Agent to fix acme/app#7 not started: no clone of acme/app", unspawned: "no clone of acme/app"},
		"no fetch": {args: "fix", setup: func(p *prWorld) {
			p.gh("feature", absent)
			run(p.t, p.origin, "update-ref", "-d", "refs/pull/7/head")
		}, code: 1, told: "Agent to fix acme/app#7 not started: could not fetch acme/app#7 (fatal: ", unspawned: "could not fetch acme/app#7"},
		"no fetch, my prompt": {args: "--prompt Look fix", setup: func(p *prWorld) {
			p.gh("feature", absent)
			run(p.t, p.origin, "update-ref", "-d", "refs/pull/7/head")
		}, code: 1, told: "Agent on acme/app#7 not started", unspawned: "could not fetch"},
		"at work": {args: "--send fix", setup: func(p *prWorld) { p.runs("running", pr7, p.clone) },
			told: "notify s1 normal: Fake | The agent is still working: its prompt to fix acme/app#7 not sent to it"},
		"waiting on me": {args: "--prompt Look fix", setup: func(p *prWorld) { p.runs("attention", pr7, p.clone) },
			told: "The agent is waiting on you: your prompt on acme/app#7 not sent to it"},
		"in a terminal": {args: "--send fix", setup: func(p *prWorld) {
			p.runs("idle", pr7, p.clone)
			_ = writeFile(file("s1"), source.Record{"state": "idle", "harness": "fake", "pr": pr7, "root": p.clone})
		}, code: 1, told: "notify s1 critical: Fake | Prompt not sent to the agent on acme/app#7: its agent wasn't told: it's in a terminal"},
		"in a terminal, my prompt": {args: "--prompt Look fix", setup: func(p *prWorld) {
			p.runs("idle", pr7, p.clone)
			_ = writeFile(file("s1"), source.Record{"state": "idle", "harness": "fake", "pr": pr7, "root": p.clone})
		}, code: 1, told: "its agent wasn't told: it's in a terminal"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPRWorld(t)
			if c.setup != nil {
				c.setup(p)
			}
			if code := PR(append(strings.Fields(c.args), "acme/app", "7"), os.Stderr); code != c.code {
				t.Errorf("exit %d, want %d", code, c.code)
			}
			if !strings.Contains(p.told(), c.told) {
				t.Errorf("told %q, want %q", p.told(), c.told)
			}
			if got := source.Unspawned()[pr7]; (got == "") != (c.unspawned == "") || !strings.Contains(got, c.unspawned) {
				t.Errorf("unspawned %q, want %q", got, c.unspawned)
			}
			if q := p.asked(); len(q) != 0 {
				t.Errorf("asked %+v", q)
			}
			if name != "one starting" && SpawningNow(pr7) {
				t.Error("its spawning mark left")
			}
		})
	}
}

// The agent on it, told: its rules with the task's prompt, mine as typed
func TestPRTellsItsAgent(t *testing.T) {
	for name, c := range map[string]struct {
		args    string
		changed bool
		prompt  string // what it starts with
		label   string
		where   string
	}{
		"fix":       {args: "--send fix", label: "agent-pr: fix #7", where: "git push origin feature"},
		"review":    {args: "--send review", label: "agent-pr: review #7"},
		"push":      {args: "push", changed: true, label: "agent-pr: push & resolve #7", where: "git push origin feature"},
		"my prompt": {args: "--prompt Look fix", prompt: "Look"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPRWorld(t)
			dir := p.checkout()
			p.runs("done", pr7, dir)
			if c.changed {
				p.commit(dir)
			}
			if code := PR(append(strings.Fields(c.args), "acme/app", "7"), os.Stderr); code != 0 {
				t.Fatalf("exit %d", code)
			}
			q := p.asked()
			if len(q) != 1 || q[0].Do != "prompt" || q[0].Agent != "s1" {
				t.Fatalf("asked %+v", q)
			}
			if c.prompt != "" && q[0].Prompt != c.prompt {
				t.Errorf("told %q, want %q", q[0].Prompt, c.prompt)
			}
			if c.prompt == "" && strings.Contains(q[0].Prompt, pr7[:8]+" (https://github.com/acme/app/pull/7), at its latest commit") {
				t.Error("told it's at the latest commit: it may not be")
			}
			if !strings.Contains(q[0].Prompt, c.where) {
				t.Errorf("not where to push: %q", q[0].Prompt)
			}
			if got := source.TaskPrompts()[source.PromptKey(q[0].Prompt)]; got != c.label {
				t.Errorf("recorded as %q, want %q", got, c.label)
			}
			if p.told() != "" {
				t.Errorf("told %s", p.told())
			}
		})
	}
}

// A new agent: where, at what commit, on what branch; what becomes of mine
func TestPRSpawns(t *testing.T) {
	const away = "could not be moved to its latest commit"
	for name, c := range map[string]struct {
		args   string
		setup  func(p *prWorld) (in string) // in: where it goes, "": a worktree of its own
		branch string
		local  string // feature after: "base", "head", "": none; "mine": untouched
		told   string // in its context
	}{
		"review": {args: "review"},
		"review, prefetched": {args: "review", setup: func(p *prWorld) string {
			run(p.t, p.origin, "update-ref", "-d", "refs/pull/7/head")
			return ""
		}},
		"fix": {args: "fix", branch: "feature", local: "head"},
		"fix, its branch behind": {args: "fix", branch: "feature", local: "head", setup: func(p *prWorld) string {
			run(p.t, p.clone, "branch", "feature", p.base)
			return ""
		}},
		"fix, its branch ahead": {args: "fix", local: "mine", told: "the local feature holds commits the pull request doesn't", setup: func(p *prWorld) string {
			run(p.t, p.clone, "switch", "-q", "-c", "feature")
			p.commit(p.clone)
			run(p.t, p.clone, "switch", "-q", "main")
			return ""
		}},
		"fix, its branch refused": {args: "fix", told: "feature " + away, setup: func(p *prWorld) string {
			run(p.t, p.clone, "branch", "feature/more", p.base) // git: no feature beside it
			return ""
		}},
		"fix, its branch unknown": {args: "fix", told: "its head branch is unknown", setup: func(p *prWorld) string {
			p.gh("", "")
			return ""
		}},
		"fix, in my checkout": {args: "fix", branch: "feature", local: "head", told: "is on feature, the user's local copy", setup: (*prWorld).checkout},
		"push, in my checkout": {args: "push", branch: "feature", local: "mine", told: "is on feature, the user's local copy", setup: func(p *prWorld) string {
			dir := p.checkout()
			p.commit(dir)
			return dir
		}},
		"fix, the directory given gone":     {args: "--in /nonexistent/app fix", branch: "feature", local: "head"},
		"my prompt, in the directory given": {args: "--in IN --prompt Look fix", branch: "feature", local: "head", setup: (*prWorld).checkout},
		// its slot names it still, git too: it holds the branch
		"fix, its worktree removed by hand": {args: "fix", local: "head", told: "feature " + away, setup: func(p *prWorld) string {
			_, wt, _ := spawned(p.t, p.clone, "", "")
			run(p.t, wt, "switch", "-q", "-c", "feature", "origin/feature")
			_ = os.RemoveAll(wt)
			return ""
		}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPRWorld(t)
			in := ""
			if c.setup != nil {
				in = c.setup(p)
			}
			mine, _ := git(p.clone, "rev-parse", "--verify", "--quiet", "refs/heads/feature")
			unspawned(pr7, "before")
			args := append(strings.Fields(strings.ReplaceAll(c.args, "IN", in)), "acme/app", "7")
			if in == "" {
				args = append(strings.Fields(c.args), "acme/app", "7")
			}
			if code := PR(args, os.Stderr); code != 0 {
				t.Fatalf("exit %d: %s", code, p.told())
			}
			reqs := p.asked()
			if len(reqs) != 1 || reqs[0].Do != "spawn" || reqs[0].Row != pr7 {
				t.Fatalf("asked %+v", reqs)
			}
			q, at := reqs[0], p.head
			if in != "" {
				at = run(t, in, "rev-parse", "HEAD")
			}
			if (in != "" && q.Dir != in) || (in == "" && (q.Dir == p.clone || !strings.Contains(q.Dir, "app-agents"))) {
				t.Errorf("in %s", q.Dir)
			}
			if b, h := run(t, q.Dir, "branch", "--show-current"), run(t, q.Dir, "rev-parse", "HEAD"); b != c.branch || h != at {
				t.Errorf("on %q at %s, want %q at %s", b, h, c.branch, at)
			}
			want := map[string]string{"head": p.head, "base": p.base, "mine": mine}[c.local]
			if got, _ := git(p.clone, "rev-parse", "--verify", "--quiet", "refs/heads/feature"); got != want {
				t.Errorf("feature at %q, want %q", got, want)
			}
			if name == "fix" {
				if up := run(t, p.clone, "rev-parse", "--abbrev-ref", "feature@{upstream}"); up != "origin/feature" {
					t.Errorf("feature follows %q", up)
				}
			}
			if !strings.Contains(q.Context, c.told) || c.told == "" && strings.Contains(q.Context, away) {
				t.Errorf("its context: %q", q.Context)
			}
			if b, _ := os.ReadFile(spawningMark(pr7)); string(b) != q.Prompt+"\n" { // for deck to show, till it's up
				t.Errorf("its mark holds %q", b)
			}
			if len(source.Unspawned()) != 0 {
				t.Error("the last failure still told")
			}
			if said := p.told(); !strings.Contains(said, "agents.spawn.started") || !strings.Contains(said, "agents.spawn.launched") {
				t.Errorf("told %s", said)
			}
		})
	}
}

// Its agent's git looked at, and told, with other spawns let in
func TestPRTellsUnlocked(t *testing.T) {
	p := newPRWorld(t)
	dir := p.checkout()
	p.commit(dir)
	p.runs("idle", pr7, dir)
	seen, watch := filepath.Join(t.TempDir(), "seen"), filepath.Join(p.bin, "watch")
	_ = os.WriteFile(watch, []byte("#!/bin/sh\nflock -n '"+filepath.Join(source.AgentsDir(), ".spawning.lock")+"' echo unlocked >>'"+seen+"'\nexit 1\n"), 0o755)
	run(t, p.clone, "config", "core.fsmonitor", watch) // git status runs it
	if code := PR([]string{"push", "acme/app", "7"}, os.Stderr); code != 0 || len(p.asked()) != 1 {
		t.Fatalf("exit %d, asked %+v", code, p.asked())
	}
	if b, _ := os.ReadFile(seen); !strings.HasPrefix(string(b), "unlocked") {
		t.Error("still locked")
	}
}

// Fetched once its mark tells it's under way, other spawns let in
func TestPRFetchesUnlocked(t *testing.T) {
	p := newPRWorld(t)
	p.gh("feature", "")
	seen := filepath.Join(t.TempDir(), "seen")
	pack := filepath.Join(p.bin, "pack")
	_ = os.WriteFile(pack, []byte("#!/bin/sh\nflock -n '"+filepath.Join(source.AgentsDir(), ".spawning.lock")+"' echo unlocked >>'"+seen+
		"'\n[ -e '"+spawningMark(pr7)+"' ] && echo marked >>'"+seen+"'\nexec git-upload-pack \"$@\"\n"), 0o755)
	run(t, p.clone, "config", "remote.origin.uploadpack", pack)
	if code := PR([]string{"review", "acme/app", "7"}, os.Stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, p.told())
	}
	b, _ := os.ReadFile(seen)
	if got := strings.Fields(string(b)); !slices.Equal(got, []string{"unlocked", "marked"}) {
		t.Errorf("while fetching: %v", got)
	}
}
