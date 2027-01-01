package main

import (
	"deck/board"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	codecheck "deck/check"
	"deck/work"
)

// verifyOn: my pull request's row, changes to push in its checkout; p pressed
func verifyOn(t *testing.T) (m *model, s *stubs, r func() *board.Row, press_ func()) {
	t.Helper()
	was := verifyPoll
	verifyPoll = 0
	verifyLog = filepath.Join(t.TempDir(), "checks.jsonl")
	t.Cleanup(func() { verifyPoll, verifyLog = was, "" })
	m, s = demoModel(t)
	dir := t.TempDir()
	pickKey(t, m, "pr:acme/api#4127")
	pr := m.selected()
	pr.At, pr.Dir, pr.Changed, pr.Task, pr.Base = dir, dir, 2, "fix", "parent"
	pr.Session, pr.Agent = "pushes", "idle"
	pr.SetLevel(board.None)
	return m, s, func() *board.Row { return rowOf(t, m, "pr:acme/api#4127") }, func() {
		t.Helper()
		press(m, "p")
	}
}

// deckAgain: deck started again, on the same pull request, before it runs; read:
// what its first commands tell taken in
func deckAgain(t *testing.T, dir string) (m *model, s *stubs, r *board.Row, read func()) {
	t.Helper()
	m, s = demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	r = m.selected()
	r.At, r.Dir, r.Changed, r.Task, r.Session, r.Agent = dir, dir, 2, "fix", "pushes", "idle"
	r.SetLevel(board.None)
	m.loadVerifies()
	return m, s, r, func() { drain(m, m.resumeVerifies()) }
}

func reportOf(over bool, cut string, problems ...codecheck.Problem) string {
	r := codecheck.Job{Tree: "t"}.Report()
	r.Parts[0].State, r.Parts[0].Problems = codecheck.Done, problems
	if r.Cut = cut; over {
		r.Ended = r.Started.Add(220 * time.Second)
		for i := range r.Parts {
			r.Parts[i].State = codecheck.Done
		}
	}
	out, _ := json.Marshal(r)
	return string(out)
}

// pushes: how many times its agent was told to
func pushes(s *stubs) int { return strings.Count(strings.Join(s.ran, "\n"), " push acme/api 4127") }

func TestVerifyClean(t *testing.T) {
	m, s, r, p := verifyOn(t)
	s.replies["check_start"], s.replies["check_read"] = "/r/1.json", reportOf(true, "")
	p()
	if pushes(s) != 1 || m.verifies[r().Key] != nil || !strings.Contains(strings.Join(s.told, "\n"), "verified in 3m40") {
		t.Errorf("nothing found: %d pushes, told %q", pushes(s), s.told)
	}
	if got, _ := os.ReadFile(verifyLog); !strings.Contains(string(got), `"did":"pushed, nothing sure"`) || !strings.Contains(string(got), `"took":220`) {
		t.Errorf("kept %s", got)
	}
	s.replies["check_start"] = "" // docs alone
	if p(); pushes(s) != 2 {
		t.Error("nothing to check: not pushed")
	}
}

func TestVerifyHeld(t *testing.T) {
	m, s, r, p := verifyOn(t)
	sure := codecheck.Problem{Title: "Totals are lost", File: "a.rb", Line: 3, Sure: true, Steps: []string{"it saves"}, Expected: "Kept"}
	doubt := codecheck.Problem{Title: "Maybe slow", File: "b.rb", Line: 4, Expected: "Fast"}
	s.replies["check_start"], s.replies["check_read"] = "/r/1.json", reportOf(true, "", doubt, sure)
	p()
	if pushes(s) != 0 || !r().NeedsMe || r().Level != board.Blocked || !strings.Contains(s.last(s.failed), "not pushed: 1 problem found") {
		t.Fatalf("held: %d pushes, %+v, told %q", pushes(s), r(), s.failed)
	}
	showTab(m, tabJobs)
	inOrder(t, screen(m), "Not pushed: 1 problem found · i: to its agent · p: push as it is", "● Totals are lost", "a.rb:3 · 1 step", "Kept", "○ Maybe slow", "╰─ check · 3m40 ─")
	press(m, "h")
	if v := strings.Join(m.verifyCards(r(), 80), "\n"); !strings.Contains(v, "it saves") {
		t.Errorf("unfolded:\n%s", v)
	}
	press(m, "h")
	if mark := m.marks(r(), false, plainly, 0); !strings.Contains(mark, gVerify+" 1") {
		t.Errorf("its mark: %q", mark)
	}
	press(m, "i")
	if m.ask == nil || !strings.Contains(m.ask.Input.Value(), "1. Totals are lost\na.rb:3\n- it saves\nExpected: Kept") {
		t.Fatal("i: not filled with them")
	}
	press(m, "ctrl+c")
	if p(); pushes(s) != 1 || m.verifies[r().Key] != nil || r().Level == board.Blocked {
		t.Errorf("p again: %d pushes, level %v", pushes(s), r().Level)
	}
}

// The code changed since it was held: checked anew, not pushed as it was
func TestVerifyHeldThenFixed(t *testing.T) {
	m, s, r, p := verifyOn(t)
	s.replies["check_start"], s.replies["check_read"] = "/r/1.json", reportOf(true, "", codecheck.Problem{Title: "A", Sure: true})
	p()
	s.replies["check_start"], s.replies["check_read"] = "/r/2.json", reportOf(true, "", codecheck.Problem{Title: "B", Sure: true})
	if p(); pushes(s) != 0 || m.verifies[r().Key].file != "/r/2.json" {
		t.Error("other code pushed for the one held")
	}
	showTab(m, tabJobs)
	if press(m, "x"); m.verifies[r().Key] != nil || r().Level == board.Blocked || pushes(s) != 0 {
		t.Error("x: not let go of, or pushed")
	}
}

// Only doubts: pushed, them kept to read
func TestVerifyDoubts(t *testing.T) {
	m, s, r, p := verifyOn(t)
	s.replies["check_start"], s.replies["check_read"] = "/r/1.json", reportOf(true, "", codecheck.Problem{Title: "Maybe"})
	p()
	if pushes(s) != 1 || r().Level == board.Blocked {
		t.Fatalf("%d pushes", pushes(s))
	}
	showTab(m, tabJobs)
	wantIn(t, screen(m), "Pushed, with 1 doubt", "○ Maybe", "not sure")
}

func TestVerifyRunning(t *testing.T) {
	m, s, r, _ := verifyOn(t)
	s.replies["check_start"], s.replies["check_read"] = "/r/1.json", reportOf(false, "")
	step := func(cmd func() any) { m.Update(cmd()) }
	start := m.pushFor(r())
	step(func() any { return start() })
	v := m.verifies[r().Key]
	step(func() any { return m.readVerify(v, 0)() })
	if mark := m.marks(r(), false, plainly, 0); !strings.Contains(mark, gVerify+" 1/3") || !m.verifyingAny() || m.jobsCount(r()) == "" {
		t.Errorf("under way: %q", mark)
	}
	showTab(m, tabJobs)
	wantIn(t, screen(m), "Verifying before the push", "What people see", "nothing found", "p: push now")
	if pushes(s) != 0 {
		t.Fatal("pushed before it's over")
	}
	press(m, "p")
	if pushes(s) != 1 || s.times("check_stop") != 1 || m.verifies[r().Key] != nil {
		t.Errorf("p while it runs: %d pushes, %d stops", pushes(s), s.times("check_stop"))
	}
	m.verifyRead(verifyReadMsg{v: v}) // what was asked meanwhile
	if pushes(s) != 1 || m.verifies[r().Key] != nil {
		t.Error("let go of, it came back")
	}
}

// Failed: p pushes. Changed meanwhile: p checks again
func TestVerifyFailed(t *testing.T) {
	m, s, r, p := verifyOn(t)
	s.replies["check_start"] = "!Over your limit"
	if p(); pushes(s) != 0 || !strings.Contains(s.last(s.failed), "not verified, not pushed: Over your limit") {
		t.Fatalf("failed: %d pushes, told %q", pushes(s), s.failed)
	}
	if p(); pushes(s) != 1 || s.times("check_start") != 1 {
		t.Errorf("p again: %d pushes, %d checks", pushes(s), s.times("check_start"))
	}
	s.replies["check_start"], s.replies["check_read"] = "/r/1.json", reportOf(true, codecheck.CutChanged)
	p()
	if p(); pushes(s) != 1 || s.times("check_start") != 3 || m.verifies[r().Key].state != verifyChanged {
		t.Errorf("changed: %d pushes, %d checks", pushes(s), s.times("check_start"))
	}
}

// My pull request's: its agent pushes, once checked against its base
func TestVerifyPullRequest(t *testing.T) {
	m, s, r, p := verifyOn(t)
	s.replies["check_start"], s.replies["check_read"] = "/r/1.json", reportOf(true, "")
	p()
	if got := s.lastOf("check_start"); !strings.HasPrefix(got, "check_start "+r().At+" parent ") {
		t.Errorf("asked %q, at %q", got, m.checkoutOf(r()))
	}
}

// No pull request: pushed once confirmed, not checked
func TestVerifyNoPullRequest(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "agent:1")
	m.selected().Dir = t.TempDir()
	out, _ := json.Marshal(work.Push{Branch: "feat", To: "origin/feat", Tip: "t", At: "o", Commits: commitsOf(1, "C")})
	s.replies["work_to_push"] = string(out)
	press(m, "p")
	press(m, "y")
	if s.times("work_push") != 1 || s.times("check_start") != 0 {
		t.Errorf("asked %q", s.called)
	}
}

// No agent there: a Jobs tab for the check alone
func TestVerifyAlone(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "local:1")
	r := m.selected()
	if m.checkAlone(r) {
		t.Fatal("no check: a tab")
	}
	m.verifies = map[string]*verify{r.Key: {key: r.Key, began: m.now}}
	showTab(m, tabJobs)
	if m.shownTab() != tabJobs {
		t.Errorf("tab %d", m.shownTab())
	}
	wantIn(t, screen(m), "Verifying before the push")
	for _, width := range []int{20, 40, 90} {
		fitsWidth(t, m.verifyCards(r, width), width)
	}
}

func TestVerifyKept(t *testing.T) {
	sure, doubt := codecheck.Problem{Title: "Totals are lost", Sure: true}, codecheck.Problem{Title: "Maybe"}
	// one under way, deck closed, then what its report is by the next start
	start := func(t *testing.T) (dir, file string) {
		verifyDir = t.TempDir()
		t.Cleanup(func() { verifyDir = "" })
		m, s, r, _ := verifyOn(t)
		file = filepath.Join(t.TempDir(), "1.json")
		s.replies["check_start"] = file
		m.Update(m.pushFor(r())())
		if len(keptIn(t)) != 1 {
			t.Fatal("not kept")
		}
		return r().Dir, file
	}
	t.Run("under way", func(t *testing.T) {
		dir, file := start(t)
		putFile(t, file, reportOf(false, "")) // by us, alive
		m, _, r, _ := deckAgain(t, dir)
		showTab(m, tabJobs)
		wantIn(t, screen(m), "Verifying before the push", "What people see")
		if !m.verifyRuns(r) {
			t.Error("not running")
		}
	})
	t.Run("over since, clean", func(t *testing.T) {
		dir, file := start(t)
		putFile(t, file, reportOf(true, ""))
		m, s, _, read := deckAgain(t, dir)
		other, s2, _, read2 := deckAgain(t, dir) // another deck
		for _, x := range []*stubs{s, s2} {
			x.replies["check_read"], x.replies["check_tree"] = reportOf(true, ""), "t"
		}
		read()
		read2()
		if pushes(s) != 1 || pushes(s2) != 0 || len(m.verifies)+len(other.verifies)+len(keptIn(t)) != 0 {
			t.Errorf("%d and %d pushes, left %v", pushes(s), pushes(s2), keptIn(t))
		}
	})
	t.Run("over since, then the code changed", func(t *testing.T) {
		dir, file := start(t)
		putFile(t, file, reportOf(true, ""))
		m, s, r, read := deckAgain(t, dir)
		s.replies["check_read"], s.replies["check_tree"] = reportOf(true, ""), "other"
		if read(); pushes(s) != 0 || m.verifies[r.Key].state != verifyChanged {
			t.Errorf("%d pushes of code not checked", pushes(s))
		}
	})
	t.Run("held", func(t *testing.T) {
		dir, file := start(t)
		putFile(t, file, reportOf(true, "", sure))
		_, s, _, read := deckAgain(t, dir)
		s.replies["check_read"] = reportOf(true, "", sure)
		read()
		m, s, r, read := deckAgain(t, dir)
		if read(); r.Level != board.Blocked || len(s.called) > 0 && s.times("check_") != 0 {
			t.Errorf("level %v, asked %q", r.Level, s.called)
		}
		showTab(m, tabJobs)
		wantIn(t, screen(m), "Not pushed: 1 problem found", "Totals are lost")
		press(m, "x")
		if r.Level == board.Blocked || len(keptIn(t)) != 0 {
			t.Error("let go of, still there")
		}
	})
	t.Run("doubts", func(t *testing.T) {
		dir, file := start(t)
		putFile(t, file, reportOf(true, "", doubt))
		_, s, _, read := deckAgain(t, dir)
		s.replies["check_read"], s.replies["check_tree"] = reportOf(true, "", doubt), "t"
		if read(); pushes(s) != 1 {
			t.Fatalf("%d pushes", pushes(s))
		}
		m, s, _, read := deckAgain(t, dir)
		read()
		showTab(m, tabJobs)
		if wantIn(t, screen(m), "Pushed, with 1 doubt"); pushes(s) != 0 {
			t.Error("pushed twice")
		}
	})
}

func keptIn(t *testing.T) []string {
	t.Helper()
	all, err := filepath.Glob(filepath.Join(verifyDir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	return all
}
