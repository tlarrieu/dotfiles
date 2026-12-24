package main

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// Linear signed out: the status line says how to sign in from deck (L),
// not the command its trackers name
func TestSignedOutSaysL(t *testing.T) {
	m, _ := demoModel(t)
	m.status.LinearOut = "signed out (no refresh token): run deck mcp-portal login"
	m.failUntil = m.now.Add(failShown)
	got := ansi.Strip(m.viewBottom())
	if !strings.Contains(got, "Linear: signed out (no refresh token) · L MCP login") || strings.Contains(got, "mcp-portal") {
		t.Fatalf("status line: %q", got)
	}
}

// L: signed in, then everything refreshed (Linear's trackers following
// again); a failure said, nothing refreshed
func TestSignIn(t *testing.T) {
	m, s := demoModel(t)
	calls := 0
	m.login = func() error { calls++; return nil }
	press(m, "L")
	if calls != 1 || m.signingIn || s.last(s.told) != "Signed in to Linear" {
		t.Fatalf("signed in: %d calls, signing in %v, note %q", calls, m.signingIn, s.last(s.told))
	}
	if !strings.Contains(s.last(s.reran), "linear-issues") {
		t.Fatalf("not refreshed: %q", s.reran)
	}
	reran := len(s.reran)
	m.login = func() error { return errors.New("mcp-portal: not signed in: no answer") }
	press(m, "L")
	if len(s.failed) == 0 || s.last(s.failed) != "Linear: not signed in: no answer" || len(s.reran) != reran {
		t.Fatalf("failed: note %q (failed %v), reran %q", s.last(s.failed), len(s.failed) > 0, s.reran)
	}
}

// L again while the browser's answer is awaited: not a second sign-in
// (its callback's port taken)
func TestSignInOnce(t *testing.T) {
	m, _ := demoModel(t)
	block := make(chan struct{})
	defer close(block)
	var calls atomic.Int32 // (each in a goroutine of its own)
	m.login = func() error { calls.Add(1); <-block; return nil }
	press(m, "L", "L")
	if calls.Load() != 1 || !m.signingIn {
		t.Fatalf("%d sign-ins, signing in %v", calls.Load(), m.signingIn)
	}
}
