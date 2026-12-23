package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeNotifications: notify-send and gdbus, told in a log (its path), not
// shown; every id 7
func fakeNotifications(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(bin, "log")
	for name, script := range map[string]string{
		"notify-send": "#!/bin/sh\nprintf '%s|' \"$@\" >> " + log + "\necho 7\n",
		"gdbus":       "#!/bin/sh\nfor last; do :; done\necho \"closed $last\" >> " + log + "\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	return log
}

// A spawn's: the one before closed (its color kept, were it replaced), a
// failure staying up
func TestSpawnNotify(t *testing.T) {
	log := fakeNotifications(t)
	t.Setenv("AGENT_NOTIFICATION", "")
	spawnNotify("started", "a")
	spawnNotify("failed", "b")
	b, _ := os.ReadFile(log)
	got := string(b)
	first, second, ok := strings.Cut(got, "closed 7\n")
	if !ok || !strings.Contains(first, "agents.spawn.started|") || !strings.Contains(second, "agents.spawn.failed|") ||
		!strings.Contains(second, "--urgency=critical|") || strings.Contains(got, "--replace-id") {
		t.Errorf("sent %q", got)
	}
}
