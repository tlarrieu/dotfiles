package board

import "testing"

// Linear's sources, either stale or signed out: said (the projects' view's
// as its tickets')
func TestLinearStatus(t *testing.T) {
	l := &Loader{reads: map[string]read{"linear-projects": {code: 1}}}
	if st := l.status(); !st.LinearStale {
		t.Error("linear-projects stale: not said")
	}
	l.reads = map[string]read{"linear-projects": {code: 2, complaint: "linear-projects: signed out of the portal\n"}}
	if st := l.status(); st.LinearOut != "signed out of the portal" {
		t.Errorf("linear-projects signed out: %q", st.LinearOut)
	}
	l.reads = map[string]read{"linear-issues": {code: 1}, "linear-projects": {}}
	if st := l.status(); !st.LinearStale {
		t.Error("linear-issues stale, linear-projects not: not said")
	}
}
