package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestTerms(t *testing.T) {
	const text = "#12\nacme/api\nround the totals\n:review\n:agent"
	for typed, want := range map[string]bool{
		"": true, "!": true, "^": true, "$": true, "!^": true, "^$": true,
		"round totals": true, "round missing": false, "!missing": true, "!totals": false, "ROUND": true,
		"^round": true, "^totals": false, "totals$": true, "round$": false, "^#12$": true, "^#1$": false,
		"!^totals": true, "!^round": false, "!round$": true, "!totals$": false, "!^:review$": false, "!^:rev$": true,
		"^api": false, "api$": true, "round !^:local": true,
	} {
		if got := parseTerms(typed).match(text); got != want {
			t.Errorf("%q: %v", typed, got)
		}
	}
	if lit := parseTerms("^Round !not totals$ ^x$").lit(); !slices.Equal(lit, []string{"round", "totals", "x"}) {
		t.Errorf("lit: %q", lit)
	}
}

// ctrl+f takes them as the pickers do; what's left out isn't lit
func TestFilterTerms(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 60)
	listed := func(typed string) (keys []string) {
		m.filter.SetValue(typed)
		m.list(false)
		for _, r := range m.visible {
			keys = append(keys, r.Key)
		}
		return keys
	}
	const dependabot, dave = "pr:acme/web#975", "pr:acme/api#4111"
	for typed, want := range map[string][2]bool{
		":review !rails": {false, true}, "^upgrade": {true, false}, "^rails": {false, false}, "8.1$": {true, false},
		"payments.reference !^upgrade": {false, true}, "!^:sentry$": {true, true},
	} {
		keys := listed(typed)
		if got := [2]bool{slices.Contains(keys, dependabot), slices.Contains(keys, dave)}; got != want {
			t.Errorf("%q: %v, want %v", typed, got, want)
		}
	}
	if keys := listed("!^:sentry$"); slices.Contains(keys, "sentry:101") {
		t.Errorf("left out, listed: %q", keys)
	}
	m.filter.SetValue("!rails")
	if words := m.filterWords(); len(words) > 0 || ansi.Strip(m.lit("rails", false)) != "rails" {
		t.Errorf("lit: %q", words)
	}
}

// Its prompts tell how, until something's typed; the search's, plain, never
func TestTermsHint(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 40)
	for _, key := range []string{"ctrl+f", "a"} {
		pick(t, m, "#4127")
		press(m, key)
		if v := screen(m); !strings.Contains(v, termsHint) {
			t.Errorf("%s: no hint:\n%s", key, v)
		}
		typed(m, "x")
		if strings.Contains(screen(m), termsHint) {
			t.Errorf("%s: hint kept, typing", key)
		}
		press(m, "esc")
	}
	press(m, "é")
	if !m.search.typing || strings.Contains(screen(m), termsHint) {
		t.Error("the search's: told")
	}
}
