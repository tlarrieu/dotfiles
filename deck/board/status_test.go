package board

import "testing"

// Linear's sources, either stale or signed out: said (the projects' view's
// as its tickets')
func TestLinearStatus(t *testing.T) {
	l := &Loader{reads: map[string]read{"linear-projects": {code: 1, why: "timed out · retrying"}}}
	if st := l.status(); st.LinearStale != "timed out · retrying" {
		t.Error("linear-projects stale: not said")
	}
	l.reads = map[string]read{"linear-projects": {code: 2, complaint: "linear-projects: signed out of the portal\n"}}
	if st := l.status(); st.LinearOut != "signed out of the portal" {
		t.Errorf("linear-projects signed out: %q", st.LinearOut)
	}
	l.reads = map[string]read{"linear-issues": {code: 1, why: "offline · retrying"}, "linear-projects": {}}
	if st := l.status(); st.LinearStale != "offline · retrying" {
		t.Error("linear-issues stale, linear-projects not: not said")
	}
}

// GitHub's trackers stale: why, as told; agent-list failing: its own, not
// GitHub's
func TestStaleStatus(t *testing.T) {
	l := &Loader{reads: map[string]read{"review-queue": {code: 1, why: "signed out · run gh auth login"}, "agents": {code: 1}}}
	st := l.status()
	if st.Stale != "signed out · run gh auth login" || st.Agents != "agent-list failed (exit 1)" {
		t.Errorf("stale %q, agents %q", st.Stale, st.Agents)
	}
	l.reads = map[string]read{"agents": {code: 1}}
	if st := l.status(); st.Stale != "" {
		t.Errorf("agent-list failing, GitHub said stale: %q", st.Stale)
	}
}
