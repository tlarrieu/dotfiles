package agents

import "testing"

// Anything that could close the quotes must not run more.
func TestRowSafe(t *testing.T) {
	for _, row := range []string{"acme/api#4127", "linear:INV-31", "sentry:7781"} {
		if !RowSafe(row) {
			t.Errorf("%q: not safe", row)
		}
	}
	for _, row := range []string{"", `a"; rm -rf ~; "`, "a b", "a'b", "a$(x)", "a;b"} {
		if RowSafe(row) {
			t.Errorf("%q: safe", row)
		}
	}
}
