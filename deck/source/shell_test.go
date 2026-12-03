package source

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Against the real libraries, with functions that change nothing
func TestShell(t *testing.T) {
	if _, err := os.Stat(filepath.Join(Scripts(), "lib", "github.sh")); err != nil {
		t.Skip("no scripts here")
	}
	out, err := Shell("queue_concerns", "FAILURE", "DRAFT", "-", "2", "0", "o/r", "1", "no")
	want := "Its CI fails\nIt's a draft\nNone of my teams was asked to review it\n2 review threads unresolved"
	if err != nil || out != want {
		t.Errorf("queue_concerns: %q, %v", out, err)
	}
	if out, err := Shell("agent_free", "no-such-session"); err == nil || out != "gone" {
		t.Errorf("agent_free: %q, %v", out, err)
	}
	if _, err := Shell("pr_spawning_now", "o/r#1"); err == nil {
		t.Error("pr_spawning_now: an agent starting on o/r#1")
	}
	out, err = Shell("harness_do", "claude", "skills", "")
	if err != nil || !strings.Contains(out, "\t") {
		t.Errorf("skills: %q, %v", out, err)
	}
}
