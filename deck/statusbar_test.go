package main

import (
	"strings"
	"testing"

	"deck/board"
)

// The bar's row block: a branch named for a ticket, up to it; another,
// cut at 12 characters
func TestBarRowBranch(t *testing.T) {
	for branch, want := range map[string]string{
		"tl/taxco-576/sync-teledec-statuses-on-all-declarations": " tl/taxco-576",
		"tl/inv-1234/factur-x":                 " tl/inv-1234",
		"dark-mode":                            " dark-mode",
		"refactor/money-rounding-half-to-even": " refactor/mon…",
	} {
		if got := barRow(&board.Row{Repo: "acme/api", Branch: branch}, nil); !strings.HasSuffix(got, gBranch+want) {
			t.Errorf("%s: %q, want it to end in %q", branch, got, gBranch+want)
		}
	}
}
