package ui

import (
	"slices"
	"testing"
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
		if got := ParseTerms(typed).Match(text); got != want {
			t.Errorf("%q: %v", typed, got)
		}
	}
	if lit := ParseTerms("^Round !not totals$ ^x$").Lit(); !slices.Equal(lit, []string{"round", "totals", "x"}) {
		t.Errorf("lit: %q", lit)
	}
}
