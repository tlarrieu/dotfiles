package github

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestToggleAcked(t *testing.T) {
	file := filepath.Join(t.TempDir(), "acknowledged")
	toggle := func(pr string, ids []string, want string) {
		t.Helper()
		if said, err := toggleAcked(file, pr, ids, nil); err != nil || said != want {
			t.Errorf("%s: %q, %v, want %q", pr, said, err, want)
		}
	}
	kept := func(want string) {
		t.Helper()
		if data, _ := os.ReadFile(file); string(data) != want {
			t.Errorf("kept %q, want %q", data, want)
		}
	}
	toggle("o/r#1\t", nil, "")
	toggle("o/r#1\t", []string{"a", "b"}, "acknowledged 2 0")
	toggle("o/r#2\t", []string{"c"}, "acknowledged 1 0")
	kept("o/r#1\ta\no/r#1\tb\no/r#2\tc\n")
	toggle("o/r#1\t", nil, "unacknowledged 2")
	kept("o/r#2\tc\n")

	var many []string
	for i := range ackedKept {
		many = append(many, fmt.Sprint(i))
	}
	toggle("o/r#3\t", many, fmt.Sprintf("acknowledged %d 0", ackedKept))
	data, _ := os.ReadFile(file)
	if n := strings.Count(string(data), "\n"); n != ackedKept || strings.Contains(string(data), "#2") {
		t.Errorf("%d kept, the oldest first gone: %v", n, !strings.Contains(string(data), "#2"))
	}
}
