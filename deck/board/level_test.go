package board

import (
	"testing"
	"time"

	"deck/source"
)

// level: the agent's state first (none while it works, unless stuck),
// else the most urgent reason
func TestLevel(t *testing.T) {
	cases := []struct {
		agent   string
		stuck   bool
		reasons []string
		want    Level
	}{
		{"attention", false, []string{"ci"}, Blocked},
		{"running", false, []string{"ci"}, None},
		{"monitoring", false, nil, None},
		{"running", true, nil, Stuck},
		{"done", false, []string{"ticket"}, Done},
		{"idle", false, nil, None},
		{"idle", false, []string{"unpushed"}, Work},
		{"", false, []string{"ticket", "ci", ""}, MyPR},
		{"", false, []string{"requested"}, Quiet},
		{"", false, []string{"hot"}, Sentry},
		{"", false, []string{"changes", "threads"}, Work},
		{"", false, []string{"", "nonsense"}, None},
	}
	for _, c := range cases {
		if got := level(c.agent, c.stuck, c.reasons...); got != c.want {
			t.Errorf("level(%q, %v, %q) = %s, want %s", c.agent, c.stuck, c.reasons, got, c.want)
		}
	}
	for i := 1; i < len(Levels); i++ {
		if !Levels[i-1].Over(Levels[i]) || Levels[i].Over(Levels[i-1]) || !Levels[i].Over(None) || None.Over(Levels[i]) {
			t.Errorf("%s over %s", Levels[i-1], Levels[i])
		}
	}
}

func TestRowLevels(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	ago := func(d time.Duration) string { return itoa64(now.Add(-d).Unix()) }
	pr := func(number, state, ci, review, threads string) string {
		return tab("other", "o/api", number, "-", state, ago(time.Hour), "10", "0", "-", "u"+number, "q", "T", "-", ci, review,
			threads, "0", "b"+number, "-", "-", "h", "yes", "-")
	}
	in := Inputs{
		Now: now,
		Mine: records(mineHeader+"\tci_running",
			pr("1", "CHECKS_FAILING", "FAILURE", "REVIEW_REQUIRED", "0")+"\t-",
			pr("2", "DRAFT", "SUCCESS", "DRAFT", "0")+"\t-",
			pr("3", "DRAFT", "PENDING", "DRAFT", "0")+"\tyes", // its checks still running: not yet
			pr("4", "REVIEW_REQUIRED", "SUCCESS", "REVIEW_REQUIRED", "2")+"\tyes",
			pr("5", "REVIEW_REQUIRED", "SUCCESS", "REVIEW_REQUIRED", "0")+"\t-",
		),
		Reviews: records(reviewHeader,
			tab(ago(time.Hour), "o/api", "20", "bob", "5", "0", "u20", "Theirs", "SUCCESS", "0", "0", "-", "-")),
		Work: records(workHeader,
			tab("o/api", "/c/api", "w1", "/c/api-1", "yes", "2", "0", "s3", "-", ago(time.Minute)), // idle, commits left
			tab("o/api", "/c/api", "w2", "/c/api-2", "yes", "0", "3", "s4", "-", ago(time.Minute)), // idle, changes left
			tab("o/api", "/c/api", "w3", "/c/api-3", "yes", "0", "3", "s5", "-", ago(time.Minute)), // at work on them
		),
		Agents: records(agentHeader,
			tab("1", "attention", "-", "s1", "api-7", "-"),
			tab("1", "running", ago(11*time.Minute), "s2", "api-8", "-"),
			tab("1", "idle", "-", "s3", "api-1", "-"),
			tab("1", "idle", "-", "s4", "api-2", "-"),
			tab("1", "running", ago(time.Minute), "s5", "api-3", "-"),
			tab("1", "done", "-", "s6", "api-9", "-"),
			tab("1", "idle", "-", "s7", "api-6", "-"), // nothing left behind
			tab("1", "running", ago(time.Minute), "s8", "api-5", "-"),
			tab("1", "running", ago(time.Hour), "s9", "api-10", "-"),    // a long turn, writing still
			tab("1", "running", ago(time.Hour), "s10", "api-11", "-"),   // silent since
			tab("1", "running", ago(time.Minute), "s11", "api-12", "-"), // silent before its turn alone
		),
		AgentFiles: map[string]source.Record{},
		Failing:    map[string]bool{"s8": true},
		Active: map[string]time.Time{"s9": now.Add(-time.Minute), "s10": now.Add(-11 * time.Minute),
			"s11": now.Add(-time.Hour)},
	}
	rows := Build(in)
	want := map[string]Level{
		"agent:s1": Blocked, "agent:s2": Stuck, "agent:s8": Stuck, "agent:s6": Done, "agent:s7": None,
		"agent:s9": None, "agent:s10": Stuck, "agent:s11": None,
		"local:/c/api:w1:/c/api-1": Work, "local:/c/api:w2:/c/api-2": Work, "local:/c/api:w3:/c/api-3": None,
		"pr:o/api#1": MyPR, "pr:o/api#2": MyPR, "pr:o/api#3": None, "pr:o/api#4": MyPR, "pr:o/api#5": None,
		"pr:o/api#20": Quiet,
	}
	for key, l := range want {
		r := find(t, rows, key)
		if r.Level != l || r.NeedsMe != l.Lit() || r.Faded == l.Lit() {
			t.Errorf("%s: level %s (needs me %v, faded %v), want %s", key, r.Level, r.NeedsMe, r.Faded, l)
		}
	}
}
