package agents

import (
	"os"
	"strings"
	"testing"
)

// TestPRTexts: agent-pr's rules and prompts, as the shell script gave them
// to agent-spawn (testdata/pr: AGENT_CONTEXT, then its prompt), each case's
// setup in prJob
func TestPRTexts(t *testing.T) {
	const clone = "/home/someone/home/dev/app"
	base := prJob{repo: "acme/app", number: "42", clone: clone, branch: "feature", base: "main",
		bots: []string{"helper-bot"}, ignored: []string{"Danger", "it's flaky"},
		watch: "in the background (Monitor, or Bash with run_in_background and an until loop), not with sleep in the foreground"}
	cases := map[string]func(j *prJob) (ownPrompt string){
		"review":  func(j *prJob) string { j.task = "review"; return "" },
		"fix-new": func(j *prJob) string { j.task, j.local = "fix", "feature"; return "" },
		"fix-ff":  func(j *prJob) string { j.task, j.local = "fix", "feature"; return "" },
		"fix-diverged": func(j *prJob) string {
			j.task, j.unusable = "fix", "the local feature holds commits the pull request doesn't"
			return ""
		},
		"fix-inplace":  func(j *prJob) string { j.task, j.inPlace, j.local = "fix", true, "feature"; return "" },
		"push-inplace": func(j *prJob) string { j.task, j.inPlace, j.local = "push", true, "feature"; return "" },
		"in":           func(j *prJob) string { j.task, j.inPlace = "fix", true; return "" },
		"own-fix": func(j *prJob) string {
			j.task, j.own, j.local = "fix", true, "feature"
			return "Rename the thing"
		},
		"own-review-empty": func(j *prJob) string { j.task, j.own = "review", true; return "" },
	}
	for name, setup := range cases {
		data, err := os.ReadFile("testdata/pr/" + name + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		_, rest, _ := strings.Cut(text, "AGENT_AT=")
		head, _, _ := strings.Cut(rest, "\n")
		_, rest, _ = strings.Cut(text, "AGENT_CONTEXT=")
		wantRules, wantPrompt, _ := strings.Cut(rest, "\nPROMPT=")
		wantPrompt = strings.TrimSuffix(wantPrompt, "\n")

		j := base
		j.head = head
		rules, prompt := j.texts(setup(&j))
		if rules != wantRules {
			t.Errorf("%s: rules\n%s\nwant\n%s", name, rules, wantRules)
		}
		if prompt != wantPrompt {
			t.Errorf("%s: prompt\n%s\nwant\n%s", name, prompt, wantPrompt)
		}
	}
}

func TestUnwrap(t *testing.T) {
	in := "A paragraph\n  wrapped here.\n\n1. An item\n   going on.\n   a. A sub item\n      too.\n- A dash\n  item.\nAfter."
	want := "A paragraph wrapped here.\n\n1. An item going on.\n   a. A sub item too.\n- A dash item. After."
	if got := unwrap(in); got != want {
		t.Errorf("unwrap:\n%s\nwant\n%s", got, want)
	}
}
