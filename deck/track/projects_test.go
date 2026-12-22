package track

import (
	"os"
	"slices"
	"testing"
)

// TestPatchRows: as linear-projects' patch_awk patched testdata's cache
// (patched.tsv: awk's output): the last patch of each id, a gone one's row
// dropped, the missing ones added, the cycle kept where the patch can't
// tell it
func TestPatchRows(t *testing.T) {
	want, err := os.ReadFile("testdata/patched.tsv")
	if err != nil {
		t.Fatal(err)
	}
	got := joinLines(patchRows(Lines("testdata/projects.tsv"), Lines("testdata/patches")))
	if got != string(want) {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestSortRows(t *testing.T) {
	rows := []string{"2\tb", "10\ta", "2\ta", "-\tz"}
	if got := sortRows(rows, func(s string) string { return s }, "-rn"); !slices.Equal(got, []string{"10\ta", "2\tb", "2\ta", "-\tz"}) {
		t.Errorf("sort -rn: got %q", got)
	}
}

// A page of tickets that doesn't read: told, not taken for an empty one
func TestTicketPage(t *testing.T) {
	rows, next, err := ticketPage(`{"rows": "[[\"INV-1\", 2]]", "next": "c2"}`)
	if err != nil || len(rows) != 1 || next == nil || *next != "c2" {
		t.Errorf("got %v, %v, %v", rows, next, err)
	}
	for _, bad := range []string{"", "oops", `{"rows": "[[", "next": "-"}`} {
		if _, _, err := ticketPage(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}
