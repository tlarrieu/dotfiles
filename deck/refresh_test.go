package main

import (
	"deck/pullrequest"
	"strings"
	"testing"
	"time"
)

// A refresh failing: what was there stays, told how old, tried again soon
func TestRefreshFailed(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 50)
	for key, c := range map[string]struct {
		f    func() *fetched
		fail func(why string)
		has  string
	}{
		"pr:acme/api#4127": {func() *fetched { return &m.details["pr:acme/api#4127"].fetched },
			func(why string) { m.Update(detailMsg{key: "pr:acme/api#4127", id: "pr:acme/api#4127", err: why}) }, ""},
		"linear:INV-31": {func() *fetched { return &m.tickets["INV-31"].fetched },
			func(why string) { m.Update(ticketMsg{key: "linear:INV-31", id: "INV-31", err: why}) }, "blocked by INV-30"},
	} {
		pickKey(t, m, key)
		m.setTab(tabMain)
		f := c.f()
		at := m.now.Add(-12 * time.Minute)
		f.static, f.at = false, at
		m.gen++
		before := screen(m)
		c.fail("Could not fetch it: timed out")
		if f = c.f(); !f.at.Equal(at) || f.err == "" {
			t.Fatalf("%s: from %v, %q", key, f.at, f.err)
		}
		v := screen(m)
		if strings.Contains(before, "Could not fetch it") || !strings.Contains(v, "As of 12m ago. Could not fetch it: timed out") {
			t.Errorf("%s: not told:\n%s", key, v)
		}
		if c.has != "" && !strings.Contains(v, c.has) {
			t.Errorf("%s: what was there went:\n%s", key, v)
		}
		if m.stale(f, time.Hour) {
			t.Errorf("%s: tried again at once", key)
		}
		m.now = m.now.Add(errRetry)
		if !m.stale(f, time.Hour) {
			t.Errorf("%s: not tried again", key)
		}
	}
	d := m.details["pr:acme/api#4127"]
	landed(m.details, "pr:acme/api#4127", &detail{Details: pullrequest.Details{Checks: d.Checks}}, "", m.now)
	pickKey(t, m, "pr:acme/api#4127")
	m.gen++
	if shown(m, "Could not fetch it") {
		t.Errorf("came since: told still\n%s", screen(m))
	}
}

// Never fetched, failing: why, alone
func TestFirstFetchFailed(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 50)
	pickKey(t, m, "linear:INV-31")
	delete(m.tickets, "INV-31")
	m.Update(ticketMsg{key: "linear:INV-31", id: "INV-31", err: "Could not fetch it: timed out"})
	if v := screen(m); !strings.Contains(v, "Could not fetch it") || strings.Contains(v, "As of") {
		t.Errorf("\n%s", v)
	}
}
