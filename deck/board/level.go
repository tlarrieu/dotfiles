package board

import "time"

// Level: how much a row needs me, the most urgent first. None: nothing of me
// (faded)
type Level int

const (
	None    Level = iota
	Blocked       // its agent waits on me: a permission, a question
	Stuck         // its agent at work too long, or failing over and over
	Done          // its agent's turn is over, not seen yet
	Work          // work left behind: commits to push, changes to commit (an agent's, idle or gone)
	MyPR          // a pull request of mine needs me: red, changes asked, conflicting, talked on, ready…
	Sentry        // a Sentry issue to triage
	Quiet         // asked of me, no hurry: reviews, my Linear tickets
)

var Levels = []Level{Blocked, Stuck, Done, Work, MyPR, Sentry, Quiet}

func (l Level) Lit() bool { return l != None }

func (l Level) Over(o Level) bool { return l != None && (o == None || l < o) }

func (l Level) String() string {
	return [...]string{"none", "blocked", "stuck", "done", "work", "my pr", "sentry", "quiet"}[l]
}

const StuckAfter = 10 * time.Minute

var reasonLevels = map[string]Level{
	"unpushed": Work, "changes": Work,
	"ci": MyPR, "feedback": MyPR, "conflict": MyPR, "queue": MyPR, "threads": MyPR, "comments": MyPR,
	"ready": MyPR, "draft": MyPR, "reviewer": MyPR, "team": MyPR,
	"hot":   Sentry,
	"asked": Quiet, "requested": Quiet, "ticket": Quiet,
}

// level: none while its agent works (unless stuck), the agent's when it
// waits on me or is done; else the most urgent of its reasons'. An idle
// agent needs nothing of its own: what it left behind tells
func level(agent string, stuck bool, reasons ...string) Level {
	switch agent {
	case "attention":
		return Blocked
	case "running", "monitoring":
		if stuck {
			return Stuck
		}
		return None
	case "done":
		return Done
	}
	out := None
	for _, r := range reasons {
		if l, ok := reasonLevels[r]; ok && l.Over(out) {
			out = l
		}
	}
	return out
}

func (r *Row) SetLevel(l Level) {
	r.Level, r.NeedsMe = l, l.Lit()
}
