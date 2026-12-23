package agentd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Its harness updated under it: told; restarted: on the new one, as it was;
// at work: refused
func TestRestart(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	// (deck, the fake harness's program, installed as claude is: a binary by version, a link)
	bin := filepath.Join(w.dir, "versions")
	_ = os.MkdirAll(bin, 0o755)
	b, err := os.ReadFile(w.deck)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(w.dir, "bin", "harness")
	install := func(v string) {
		if err := os.WriteFile(filepath.Join(bin, v), b, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(link)
		if err := os.Symlink(filepath.Join(bin, v), link); err != nil {
			t.Fatal(err)
		}
	}
	install("1.0.9")
	t.Setenv("DECK_BIN", link)
	w.daemon()
	ask := w.client()
	id := w.ask(ask, Request{Do: "spawn", Dir: w.project, Row: "acme/app#7", Prompt: "Go"}).Agents[0].ID
	w.until("done", func() bool { return w.listed() == "done project" })
	told := func() Info { return w.ask(w.client(), Request{Do: "list"}).Agents[0] }
	was := told()
	if was.Version != "1.0.9" || was.Installed != "" {
		t.Errorf("up to date: %+v", was)
	}
	install("1.0.10")
	if i := told(); i.Version != "1.0.9" || i.Installed != "1.0.10" {
		t.Errorf("updated under it: %+v", i)
	}
	pid := pidOf(w, id)
	_ = os.Remove(w.calls)
	if out, err := w.cli("restart", id); err != nil {
		t.Fatal(out)
	}
	if i := told(); i.ID != id || i.Version != "1.0.10" || i.Installed != "" || i.State != "done" || i.Started != was.Started {
		t.Errorf("restarted: %+v, was %+v", i, was)
	}
	w.until("listed again", func() bool { return w.listed() == "done project" && pidOf(w, id) != pid })
	if b, _ := os.ReadFile(w.calls); strings.Contains(string(b), "Done:") {
		t.Errorf("notified again: %s", b)
	}
	w.ask(ask, Request{Do: "prompt", Agent: id, Prompt: "!make it"})
	w.until("asking", func() bool { return w.listed() == "attention project" })
	pid = pidOf(w, id)
	if out, err := w.cli("restart", id); err == nil || !strings.Contains(out, "in the middle of a turn") || pidOf(w, id) != pid {
		t.Errorf("at work: %q", out)
	}
	if out, err := w.cli("restart", "nobody"); err == nil || !strings.Contains(out, "no such agent") {
		t.Errorf("none: %q", out)
	}
}

// claude updated when it's time, once; not told to where I said not to
func TestUpdate(t *testing.T) {
	dir := t.TempDir()
	for k, v := range map[string]string{"HOME": dir, "PATH": filepath.Join(dir, "bin") + ":/usr/bin:/bin", "XDG_STATE_HOME": filepath.Join(dir, "state"),
		"XDG_CONFIG_HOME": filepath.Join(dir, "config"), "DISABLE_AUTOUPDATER": ""} {
		t.Setenv(k, v)
	}
	calls, stamp := filepath.Join(dir, "calls"), filepath.Join(dir, "state", "deck", "claude-updated")
	ran := func() int {
		if err := update(); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(calls)
		return strings.Count(string(b), "update\n")
	}
	if ran() != 0 {
		t.Error("no claude, run")
	}
	_ = os.MkdirAll(filepath.Join(dir, "bin"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "bin", "claude"), []byte("#!/bin/sh\necho \"$*\" >>'"+calls+"'\n"), 0o755)
	settings := filepath.Join(dir, "config", "claude", "settings.json")
	_ = os.MkdirAll(filepath.Dir(settings), 0o755)
	_ = os.WriteFile(settings, []byte(`{"env": {"DISABLE_AUTOUPDATER": "1"}}`), 0o644)
	if ran() != 0 {
		t.Error("turned off in my settings, run")
	}
	_ = os.Remove(settings)
	if ran() != 1 || ran() != 1 {
		t.Error("not run once")
	}
	old := time.Now().Add(-updateEvery - time.Minute)
	_ = os.Chtimes(stamp, old, old)
	if ran() != 2 {
		t.Error("not run again, its time come")
	}
}
