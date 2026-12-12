package board

import "time"

// Level: how much a row needs me, the most urgent first (see level): what
// deck ranks rows by (the next view, super+u), what each row shows. None:
// it needs nothing of me (faded)
type Level int

const (
	None    Level = iota
	Blocked       // its agent waits on me: a permission, a question
	Stuck         // its agent at work too long (see StuckAfter), or failing over and over (see Inputs.Failing)
	Done          // its agent's turn is over, not seen yet
	Work          // work left behind: commits to push, changes to commit (an agent's, idle or gone)
	MyPR          // a pull request of mine needs me: red, changes asked, conflicting, talked on, ready…
	Sentry        // a Sentry issue to triage
	Quiet         // asked of me, no hurry: reviews, my Linear tickets
)

// Levels: all of them, the most urgent first
var Levels = []Level{Blocked, Stuck, Done, Work, MyPR, Sentry, Quiet}

// Lit: whether it needs me at all
func (l Level) Lit() bool { return l != None }

// Over: whether l is more urgent than o (any level is, over None)
func (l Level) Over(o Level) bool { return l != None && (o == None || l < o) }

func (l Level) String() string {
	return [...]string{"none", "blocked", "stuck", "done", "work", "my pr", "sentry", "quiet"}[l]
}

// StuckAfter: how long an agent's turn goes on before it counts as stuck
const StuckAfter = 10 * time.Minute

// reasonLevels: what a row's reasons to need me make it (see openReasons,
// and the reasons each row gives)
var reasonLevels = map[string]Level{
	"unpushed": Work, "changes": Work,
	"ci": MyPR, "feedback": MyPR, "conflict": MyPR, "queue": MyPR, "threads": MyPR, "comments": MyPR,
	"ready": MyPR, "draft": MyPR, "reviewer": MyPR, "team": MyPR,
	"hot":   Sentry,
	"asked": Quiet, "requested": Quiet, "ticket": Quiet,
}

// level: a row's, by the state of the agent on it (stuck: at work too
// long, or failing) and its reasons ("": none): none while its agent works
// (unless stuck), the agent's when it waits on me or is done; else the
// most urgent of its reasons'. An idle agent (its turn seen) needs nothing
// of its own: what it left behind tells (see Work)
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

// SetLevel: r's level, and whether it needs me so
func (r *Row) SetLevel(l Level) {
	r.Level, r.NeedsMe = l, l.Lit()
}
