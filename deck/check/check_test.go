package check

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// repo: a clone with one commit pushed; its settings, reports of its own
func repo(t *testing.T) (dir string, git func(args ...string), write func(name, text string)) {
	t.Helper()
	h := t.TempDir()
	for k, v := range map[string]string{"HOME": h, "XDG_STATE_HOME": h + "/state", "XDG_CONFIG_HOME": h + "/config", "GIT_CONFIG_GLOBAL": "/dev/null",
		"GIT_AUTHOR_NAME": "a", "GIT_AUTHOR_EMAIL": "a@b", "GIT_COMMITTER_NAME": "a", "GIT_COMMITTER_EMAIL": "a@b"} {
		t.Setenv(k, v)
	}
	dir = filepath.Join(h, "w")
	git = func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write = func(name, text string) {
		t.Helper()
		path := filepath.Join(dir, name)
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.MkdirAll(dir, 0o755)
	git("init", "-q", "-b", "main")
	write("a.rb", "one\ntwo\nthree\n")
	git("add", "-A")
	git("commit", "-qm", "Base")
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	git("checkout", "-qb", "feat")
	return dir, git, write
}

// What's committed, not yet, and not tracked is checked; specs aside, docs
// alone not at all. The same code: the same report
func TestOf(t *testing.T) {
	dir, git, write := repo(t)
	if _, err := Of(t.Context(), dir, "", ""); !errors.Is(err, ErrNothing) {
		t.Errorf("no change: %v", err)
	}
	write("README.md", "Words\n")
	write("spec/a_spec.rb", "a spec\n")
	if _, err := Of(t.Context(), dir, "", ""); !errors.Is(err, ErrNothing) {
		t.Errorf("docs and specs alone: %v", err)
	}
	write("a.rb", "one\n2\nthree\n")
	git("add", "-A")
	git("commit", "-qm", "Count better\n\nWhy.")
	write("a.rb", "one\n2\nthree\nfour\n")
	write("new.rb", "new\n")
	j, err := Of(t.Context(), filepath.Join(dir, "spec"), "", "")
	if err != nil {
		t.Fatal(err)
	}
	rules, prompt := j.Texts("people")
	if want := "== README.md\n@ line 1\n+Words\n== a.rb\n@ line 2\n+2\n@ line 4\n+four\n== new.rb\n@ line 1\n+new\n"; !strings.Contains(prompt, want) {
		t.Errorf("no %q in:\n%s", want, prompt)
	}
	if !strings.Contains(prompt, "Count better\n\nWhy.") || strings.Contains(prompt, "a spec") || strings.Contains(prompt, "two") || strings.Contains(prompt, "git diff") {
		t.Errorf("the prompt, no old line in it:\n%s", prompt)
	}
	if !strings.Contains(rules, "You check a change") || !strings.Contains(rules, "Your question: is everything people get") {
		t.Errorf("rules:\n%s", rules)
	}
	if _, prompt = j.Texts("failures"); !strings.Contains(prompt, "git diff "+j.Base+" "+j.Tree) {
		t.Errorf("failures:\n%s", prompt)
	}
	told, err := Of(t.Context(), dir, "", "Mine")
	if _, prompt = told.Texts("meaning"); err != nil || !strings.Contains(prompt, "<purpose>\nMine\n</purpose>") || strings.Contains(prompt, "Count better") {
		t.Errorf("its purpose told (%v):\n%s", err, prompt)
	}
	if told.File() != j.File() {
		t.Error("the same code, two reports")
	}
	write("new.rb", "newer\n")
	if other, _ := Of(t.Context(), dir, "", ""); other.File() == j.File() {
		t.Error("other code, the same report")
	}
}

// The base not known: told, no other taken. Noise not seeded yet: as its
// .gitattributes has it
func TestOfBase(t *testing.T) {
	dir, git, write := repo(t)
	write(".gitattributes", "gen/** linguist-generated\n")
	git("add", "-A")
	git("commit", "-qm", "Attributes")
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	write("gen/a.rb", "made\n")
	if _, err := Of(t.Context(), dir, "main", ""); !errors.Is(err, ErrNothing) {
		t.Errorf("generated alone: %v", err)
	}
	write("app/.credentials/bank.yml", "key: hush\n")
	write(".env", "TOKEN=hush\n")
	if _, err := Of(t.Context(), dir, "main", ""); !errors.Is(err, ErrNothing) {
		t.Errorf("secrets alone: %v", err)
	}
	write("a.rb", "new\n")
	j, err := Of(t.Context(), dir, "main", "")
	if _, prompt := j.Texts("people"); err != nil || strings.Contains(prompt, "hush") || !strings.Contains(prompt, "== app/.credentials/bank.yml (may hold secrets") {
		t.Errorf("secrets given, or not named (%v):\n%s", err, prompt)
	}
	if _, err := Of(t.Context(), dir, "origin/main", ""); err == nil || !strings.Contains(err.Error(), "no branch origin/main") {
		t.Errorf("a base not there: %v", err)
	}
	git("symbolic-ref", "--delete", "refs/remotes/origin/HEAD")
	if _, err := Of(t.Context(), dir, "", ""); err == nil || errors.Is(err, ErrNothing) {
		t.Errorf("no default branch: %v", err)
	}
	if _, err := Of(t.Context(), dir, "main", ""); err != nil {
		t.Errorf("told: %v", err)
	}
}

// What a repository's checkers may run is told, how to use it with it
func TestAllow(t *testing.T) {
	if rules, _ := (Job{}).Texts("people"); strings.Contains(rules, "The commands:") {
		t.Error("none: told of")
	}
	rules, _ := Job{Allow: []string{"bin/ask --ro"}, about: "A copy, last night's"}.Texts("people")
	if !strings.Contains(rules, "The commands:\n\n- bin/ask --ro\n\nA copy, last night's\n\nYour question: ") {
		t.Errorf("%s", rules)
	}
}

// Each question has its prompt; the schema is JSON
func TestPrompts(t *testing.T) {
	for _, q := range Questions {
		if rules, _ := (Job{}).Texts(q.Name); !strings.Contains(rules, "Your question: ") {
			t.Errorf("%s: no question", q.Name)
		}
	}
	if !json.Valid([]byte(Schema)) {
		t.Error("the schema isn't JSON")
	}
}

func TestReport(t *testing.T) {
	_, _, _ = repo(t)
	r := Job{Dir: "/w", Base: "0123456789abcdef", Tree: "t"}.Report()
	p := func(title, file string, line int, sure bool) Problem {
		return Problem{Title: title, File: file, Line: line, Sure: sure, Expected: "x"}
	}
	r.Parts[0].Problems = []Problem{p("maybe", "a.rb", 10, false), p("its neighbour", "a.rb", 12, false)}
	r.Parts[1].Problems = []Problem{p("sure", "a.rb", 18, true), p("far", "a.rb", 40, true)}
	r.Same = [][]int{{2, 0, 2, 9}, {-1}, {0, 1}} // a model's, as it may come
	var got []string
	for _, p := range r.Problems() {
		titles := p.Title
		for _, a := range p.Also {
			titles += "+" + a.Title
		}
		got = append(got, titles)
	}
	if s := strings.Join(got, ", "); s != "sure+maybe, far, its neighbour" { // none lost
		t.Errorf("problems: %s", s)
	}
	r.Parts[2].Places = []Place{{At: "a.rb:18", What: "a job", Answer: "told already"}, {At: "b.rb:2", What: "a read", Answer: "may lag"}, {At: "b.rb:3", Right: true, Answer: "fine"}}
	if s := r.Text(); !strings.Contains(s, "Not settled:\n- b.rb:2, a read: may lag\n") || strings.Contains(s, "told already") || strings.Contains(s, "fine") {
		t.Errorf("what isn't settled:\n%s", s)
	}
	if rules, prompt := r.SameTexts(); rules == "" || !strings.Contains(prompt, "2. sure\n") {
		t.Errorf("to tell which are one:\n%s", prompt)
	}
	if err := r.Write(); err != nil {
		t.Fatal(err)
	}
	if back, err := Read(r.File()); err != nil || back.Over() || back.Whole() {
		t.Errorf("under way: %+v, %v", back, err)
	}
	r.Daemon = 1 << 30
	_ = r.Write()
	if back, _ := Read(r.File()); !back.Over() || back.Whole() || !strings.Contains(back.Text(), "Cut short: what ran it is gone") {
		t.Errorf("its daemon gone: %+v", back)
	}
	for i := range r.Parts {
		r.Parts[i].State = Done
	}
	r.Ended = time.Now()
	_ = r.Write()
	if back, _ := Read(r.File()); !back.Whole() {
		t.Errorf("over: %+v", back)
	}
	old := time.Now().Add(-kept - time.Hour)
	_ = os.Chtimes(r.File(), old, old)
	if Prune(); exists(r.File()) {
		t.Error("too old, kept")
	}
}

func exists(f string) bool { _, err := os.Stat(f); return err == nil }
