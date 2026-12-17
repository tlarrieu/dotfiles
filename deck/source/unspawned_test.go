package source

import (
	"os"
	"path/filepath"
	"testing"
)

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
