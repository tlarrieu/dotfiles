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

// Whys of agents not started: read by pull request, dismissed
func TestUnspawned(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	if err := os.MkdirAll(AgentsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(AgentsDir(), ".unspawned.acme:api#12"), []byte("Nothing to fix\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Unspawned(); len(got) != 1 || got["acme/api#12"] != "Nothing to fix" {
		t.Fatalf("read %q", got)
	}
	if err := DismissUnspawned("acme/api#12"); err != nil || len(Unspawned()) != 0 {
		t.Fatalf("not dismissed: %v %q", err, Unspawned())
	}
	if err := DismissUnspawned("acme/api#12"); err != nil {
		t.Fatalf("dismissed twice: %v", err)
	}
}
