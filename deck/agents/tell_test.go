package agents

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/files"
	"deck/source"
)

// teller: Tell with what the daemon tells of s1, in a directory of no
// repository; what it told since, the panel's pings apart (pinged)
type teller struct {
	*world
	t    *testing.T
	dir  string
	base Told
	told func() string
	read int
}

func newTeller(t *testing.T, harness string) *teller {
	t.Helper()
	w := newWorld(t, "")
	for _, k := range []string{"DECK_SPAWNING", "SHOWN"} {
		t.Setenv(k, "")
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	asAda(t)
	dir := filepath.Join(t.TempDir(), "app")
	_ = os.Mkdir(dir, 0o755)
	return &teller{world: w, t: t, dir: dir, told: w.stubs(t),
		base: Told{Harness: harness, Session: "s1", Transcript: "-", Cwd: dir, PID: strconv.Itoa(os.Getpid())}}
}

// tell: what it told, a line each, and whether the panel was pinged
func (r *teller) tell(state string, with ...func(*Told)) (said []string, pinged bool) {
	r.t.Helper()
	told := r.base
	told.State = state
	for _, f := range with {
		f(&told)
	}
	if code := Tell(told, os.Stderr); code != 0 {
		r.t.Fatalf("%s: exit %d", state, code)
	}
	time.Sleep(60 * time.Millisecond) // the ping: detached
	log := r.told()
	fresh := log[r.read:]
	r.read = len(log)
	for _, l := range strings.Split(strings.TrimSuffix(fresh, "\n"), "\n") {
		switch {
		case l == "ping":
			pinged = true
		case l != "":
			said = append(said, l)
		}
	}
	return said, pinged
}

func (r *teller) state() string { return source.ReadAgent("s1").Get("state") }

func sub(id string) func(*Told) { return func(t *Told) { t.Subagent = id } }
func over(t *Told)              { t.SubagentDone = true }
func turn(t *Told)              { t.Turn = true }
func quiet(t *Told)             { t.Quiet = true }
func shown(t *Told)             { t.Shown = true }

// A subagent asking has its session ask, till it runs again or ends
func TestTellSubagents(t *testing.T) {
	r := newTeller(t, "fake")
	r.tell("running", turn)
	marker := filepath.Join(file("s1")+".subagents", "b1")
	holds := func() string {
		b, err := os.ReadFile(marker)
		if err != nil {
			return "none"
		}
		return strings.TrimSpace(string(b))
	}
	for i, c := range []struct {
		state         string
		with          func(*Told)
		marker, after string
		pinged        bool
	}{
		{"running", nil, "none", "running", false}, // unknown yet
		{"subagent", nil, "", "running", true},
		{"running", nil, "", "running", false},
		{"idle", nil, "", "running", false}, // not its session's
		{"attention", nil, "attention", "attention", true},
		{"running", nil, "", "running", true},
		{"attention", nil, "attention", "attention", true},
		{"subagent", over, "none", "running", true}, // ended while asking
		{"subagent", nil, "", "running", true},
		{"subagent", over, "none", "running", true},
	} {
		with := []func(*Told){sub("b1")}
		if c.with != nil {
			with = append(with, c.with)
		}
		_, pinged := r.tell(c.state, with...)
		if holds() != c.marker || r.state() != c.after || pinged != c.pinged {
			t.Errorf("%d, %s: marker %q, session %s, pinged %v, want %q, %s, %v", i, c.state, holds(), r.state(), pinged, c.marker, c.after, c.pinged)
		}
	}
	if files.DirExists(filepath.Dir(marker)) {
		t.Error("their directory left, empty")
	}
	if said, pinged := r.tell("subagent"); said != nil || pinged || r.state() != "running" {
		t.Errorf("of none: told %v, pinged %v, %s", said, pinged, r.state())
	}
}

// Its files gone, its notification too; a sweep for an agent worktree's only
func TestTellEnd(t *testing.T) {
	r := newTeller(t, "fake")
	r.tell("running", turn)
	r.tell("subagent", sub("b1"))
	_ = os.WriteFile(notification("s1"), []byte("42\n"), 0o644)
	said, pinged := r.tell("end")
	if len(said) > 1 || len(said) == 1 && !strings.Contains(said[0], "CloseNotification 42") || !pinged {
		t.Errorf("told %q, pinged %v", said, pinged)
	}
	for _, f := range []string{file("s1"), file("s1") + ".subagents", notification("s1")} {
		if _, err := os.Stat(f); err == nil {
			t.Error("left: " + f)
		}
	}

	_ = os.MkdirAll(filepath.Join(slotsDir(), "app"), 0o755)
	_ = os.WriteFile(filepath.Join(slotsDir(), "app", "1"), []byte(r.dir+" 0\n"), 0o644)
	r.tell("running", turn)
	if said, _ := r.tell("end"); len(said) != 1 || said[0] != "deck agent sweep --wait 15" {
		t.Errorf("in a slot: told %q", said)
	}
}

// What it notifies, in what state it's left
func TestTellTold(t *testing.T) {
	const own = "s1 %s: %s | %s"
	r := newTeller(t, "claude")
	transcript := filepath.Join(t.TempDir(), "t.jsonl")
	_ = os.WriteFile(transcript, []byte(`{"type":"assistant","message":{"content":[{"type":"text","text":"All good"}]}}`+"\n"), 0o644)
	message := func(m string) func(*Told) { return func(t *Told) { t.Message = m } }
	on := func(row string) func(*Told) { return func(t *Told) { t.Row = row } }
	spoken := func(t *Told) { t.Transcript = transcript }
	none := ""
	for name, c := range map[string]struct {
		state        string
		with         []func(*Told)
		after, told  string
		sound, local bool
	}{
		"asks":                {state: "attention", after: "attention", told: fmt.Sprintf(own, "normal", "app", "Needs your attention"), sound: true},
		"asks, in words":      {state: "attention", with: []func(*Told){message("May I?")}, after: "attention", told: "| May I?", sound: true},
		"asks, seen":          {state: "attention", with: []func(*Told){shown}, after: "attention", told: none},
		"asks, known":         {state: "attention", with: []func(*Told){quiet}, after: "attention", told: none},
		"done":                {state: "done", after: "done", told: fmt.Sprintf(own, "low", "Done: app", "Its turn is over"), sound: true, local: true},
		"done, its words":     {state: "done", with: []func(*Told){spoken}, after: "done", told: "Done: app | All good", sound: true, local: true},
		"done, a message":     {state: "done", with: []func(*Told){spoken, message("Bye")}, after: "done", told: "| Bye", sound: true, local: true},
		"done, its ticket":    {state: "done", with: []func(*Told){on("linear:X-1")}, after: "done", told: "Done: app X-1 |", sound: true, local: true},
		"done, its pull":      {state: "done", with: []func(*Told){on("acme/app#7")}, after: "done", told: "Done: app #7 |", sound: true, local: true},
		"done, under my eyes": {state: "done", with: []func(*Told){shown}, after: "idle", told: none, local: true},
		"done, known":         {state: "done", with: []func(*Told){quiet}, after: "done", told: none},
		"idle":                {state: "idle", after: "idle", told: none, local: true},
	} {
		t.Run(name, func(t *testing.T) {
			r.t = t
			r.tell("running", turn)
			said, pinged := r.tell(c.state, c.with...)
			all := strings.Join(said, "\n")
			if r.state() != c.after || !pinged {
				t.Errorf("left %s, pinged %v", r.state(), pinged)
			}
			if strings.Contains(all, "notify ") != (c.told != none) || !strings.Contains(all, c.told) {
				t.Errorf("told %q, want %q", all, c.told)
			}
			if strings.Contains(all, "paplay ") != c.sound || strings.Contains(all, "deck track local-work") != c.local {
				t.Errorf("sound: %v, local-work: %v: told %q", c.sound, c.local, all)
			}
			r.tell("end")
		})
	}
}

// Nothing new: not written, not pinged; a turn started is, a transcript
// changed too, its turn's start kept
func TestTellAgain(t *testing.T) {
	r := newTeller(t, "fake")
	started := func(t *Told) { t.Started = "100" }
	r.tell("running", turn, started)
	a := source.ReadAgent("s1")
	a["since"] = "200"
	_ = writeFile(file("s1"), a)
	if _, pinged := r.tell("running"); pinged {
		t.Error("the same: pinged")
	}
	if _, pinged := r.tell("running", func(t *Told) { t.Transcript = "/new.jsonl" }); !pinged {
		t.Error("its transcript moved: not pinged")
	}
	if a := source.ReadAgent("s1"); a.Get("transcript") != "/new.jsonl" || a.Get("since") != "200" || a.Get("started") != "100" {
		t.Errorf("then: %v", a)
	}
	if _, pinged := r.tell("running", turn, func(t *Told) { t.Transcript = "/new.jsonl" }); !pinged || source.ReadAgent("s1").Get("since") == "200" {
		t.Errorf("a turn: pinged %v, %v", pinged, source.ReadAgent("s1"))
	}
}

// Its notification closed once it moves on
func TestTellMovesOn(t *testing.T) {
	r := newTeller(t, "fake")
	for _, state := range []string{"running", "idle"} {
		_ = os.WriteFile(notification("s1"), []byte("42\n"), 0o644)
		r.tell(state, turn)
		if _, err := os.Stat(notification("s1")); err == nil {
			t.Error(state + ": its notification left")
		}
	}
	_ = os.WriteFile(notification("s1"), []byte("42\n"), 0o644)
	r.tell("done", turn)
	if _, err := os.Stat(notification("s1")); err != nil {
		t.Error("done: the one to replace gone")
	}
}

// Its turn over, a tool still running: no Done till that's over, told then,
// its turn's start kept
func TestTellWatching(t *testing.T) {
	r := newTeller(t, "claude")
	tool := exec.Command("sh", "-c", ": /.claude/shell-snapshots/a; read x; :")
	in, _ := tool.StdinPipe()
	if err := tool.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	r.tell("running", turn)
	if r.tell("attention", quiet); source.ReadAgent("s1").Get("tools") != strconv.Itoa(tool.Process.Pid) {
		t.Errorf("asking, its tools: %v", source.ReadAgent("s1"))
	}
	said, _ := r.tell("done")
	if a := source.ReadAgent("s1"); a.Get("state") != "done" || a.Get("untold") != "yes" || strings.Contains(strings.Join(said, "\n"), "notify") {
		t.Errorf("watching: %v, told %q", a, said)
	}
	_ = in.Close()
	_ = tool.Wait()
	said, _ = r.tell("done")
	if a := source.ReadAgent("s1"); a.Get("untold") == "yes" || !strings.Contains(strings.Join(said, "\n"), "notify s1 low: Done: app") {
		t.Errorf("over: %v, told %q", a, said)
	}
}

// Fields are space separated: none in a directory's name
func TestTellSpaces(t *testing.T) {
	r := newTeller(t, "fake")
	dir := filepath.Join(r.dir, "my app")
	_ = os.Mkdir(dir, 0o755)
	r.tell("running", func(t *Told) { t.Cwd = dir })
	if a := source.ReadAgent("s1"); a.Get("project") != "my_app" || a["root"] != "-" && a.Has("root") || a.Get("daemon") != "yes" {
		t.Errorf("%v", a)
	}
	t.Chdir(r.dir)
	r.tell("running", turn, func(t *Told) { t.Cwd = "" })
	if a := source.ReadAgent("s1"); a.Get("root") != r.dir {
		t.Errorf("told no directory: %v", a)
	}
}

// Up: its spawn's marks gone, the one it came from too, not a later spawn's
func TestTellSpawnMarks(t *testing.T) {
	const ticket, pull = "linear:X-1", "acme/app#9"
	old, later := time.Now().Add(-time.Minute), time.Now().Add(time.Minute)
	for name, c := range map[string]struct {
		mark string // whose
		made time.Time
		env  bool // told by the environment, not as its row
		left bool
		on   string // the pull request its first prompt names
	}{
		"its row's":                  {mark: ticket, made: old},
		"its environment's":          {mark: pull, made: old, env: true},
		"its environment's, a later": {mark: pull, made: later, env: true, left: true},
		"another's":                  {mark: pull, made: old, left: true},
		"its pull request's":         {mark: pull, made: later, on: "9"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newTeller(t, "fake")
			mark := spawningMark(c.mark)
			touch(mark)
			_ = os.Chtimes(mark, c.made, c.made)
			if c.env {
				t.Setenv("DECK_SPAWNING", mark)
			}
			r.tell("running", turn, func(t *Told) {
				if c.on != "" {
					t.Transcript = filepath.Join(r.dir, "t.jsonl")
					_ = os.WriteFile(t.Transcript, []byte(`{"kind":"prompt","text":"Fix https://github.com/acme/app/pull/`+c.on+`"}`+"\n"), 0o644)
				} else if !c.env {
					t.Row = ticket
				}
			})
			if _, err := os.Stat(mark); (err == nil) != c.left {
				t.Errorf("left: %v", err == nil)
			}
		})
	}
	// (never a file of mine, whatever the environment tells)
	r := newTeller(t, "fake")
	mine := filepath.Join(t.TempDir(), ".spawning.mine")
	touch(mine)
	_ = os.Chtimes(mine, old, old)
	t.Setenv("DECK_SPAWNING", mine)
	r.tell("running", turn)
	if _, err := os.Stat(mine); err != nil {
		t.Error("a file elsewhere removed")
	}
}

// From a terminal: its harness looked for among our parents, its window kept;
// done there under my eyes: idle
func TestTellFromTerminal(t *testing.T) {
	if state := os.Getenv("TELL_CHILD"); state != "" {
		os.Exit(State([]string{state, "--harness", "fake", "--session", "s1"}, os.Stderr))
	}
	r := newTeller(t, "fake")
	var errs strings.Builder
	if code := Tell(Told{State: "running", Harness: "fake", Session: "s1"}, &errs); code != 1 || !strings.HasPrefix(errs.String(), "agent-state: no fake process") {
		t.Errorf("no harness: exit %d, %q", code, errs.String())
	}
	self, _ := os.Executable()
	// bash agent fake: a command line as the fake harness's
	_ = os.WriteFile(filepath.Join(r.dir, "agent"), []byte("'"+self+"' -test.run '^TestTellFromTerminal$'\nexit $?\n"), 0o644)
	for _, c := range []struct{ shown, want string }{{"false", "done"}, {"true", "idle"}} {
		cmd := exec.Command("bash", "agent", "fake")
		cmd.Dir, cmd.Stdout, cmd.Stderr = r.dir, io.Discard, os.Stderr
		cmd.Env = append(os.Environ(), "TELL_CHILD=done", "SHOWN="+c.shown, "WINDOWID=12", "KITTY_LISTEN_ON=", "KITTY_WINDOW_ID=3")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		pid := strconv.Itoa(cmd.Process.Pid)
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
		a := source.ReadAgent("s1")
		if a.Get("state") != c.want || a.Get("pid") != pid || a.Get("window") != "12" || a.Get("kitty_window") != "3" || a.Get("daemon") == "yes" || a.Get("root") != r.dir {
			t.Errorf("shown %s, by %s: %v", c.shown, pid, a)
		}
	}
}
