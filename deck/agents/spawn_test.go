package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeNotifications: notify-send and gdbus, logged to a file (its path)
// rather than shown; every id is 7.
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

// A board's outcome notifies as a spawn's does: the last one closed first,
// its color kept when replaced, its markup escaped, a failure expiring too.
func TestOutcome(t *testing.T) {
	log := fakeNotifications(t)
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	icon := "--icon=" + filepath.Join(cache, "deck", "deck.png") + "|"
	for _, c := range []struct {
		id     string
		failed bool
		want   string
	}{
		{"", false, "--print-id|--app-name=agents.spawn.launched|--urgency=normal|" + icon + "--|deck|a &lt;b&gt;|"},
		{"7", true, "closed 7\n--print-id|--app-name=agents.spawn.failed|--urgency=normal|" + icon + "--|deck|a &lt;b&gt;|"},
	} {
		_ = os.Remove(log)
		id, err := Outcome(c.id, c.failed, "a <b>")
		if got, _ := os.ReadFile(log); id != "7" || err != nil || string(got) != c.want {
			t.Errorf("id %q, %v, sent %q, want %q", id, err, got, c.want)
		}
	}
}

// A spawn's notification closes the one before, keeping its color if
// replaced; a failure stays up.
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
