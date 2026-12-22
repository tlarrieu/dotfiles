package agents

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// A slot neovim holds (t): the sweep leaves it while its holder lives,
// HeldFor finding it for its pull request; its holder dead, swept as any
func TestHeldSlot(t *testing.T) {
	_, root, _ := poolRepo(t)
	_, wt, _, err := Worktree(root, "", "")
	if err != nil {
		t.Fatal(err)
	}
	slot := filepath.Join(slotsDir(), "app", "1")
	if SlotIn(wt) != slot {
		t.Fatalf("its slot: %q", SlotIn(wt))
	}
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(slot, old, old)
	_ = os.WriteFile(slot+".held", []byte(strconv.Itoa(os.Getpid())+" acme/api#12\n"), 0o644)
	Sweep(0)
	if !taken(slot) {
		t.Fatal("a held slot swept")
	}
	if got := HeldFor("Acme/API#12"); got != wt {
		t.Errorf("held for: %q", got)
	}
	if got := HeldFor("acme/api#13"); got != "" {
		t.Errorf("held for another: %q", got)
	}
	_ = os.WriteFile(slot+".held", []byte("999999999 acme/api#12\n"), 0o644) // (its holder gone)
	if HeldFor("acme/api#12") != "" {
		t.Error("held by a dead process")
	}
	Sweep(0)
	if taken(slot) {
		t.Error("its holder dead: not swept")
	}
	if _, err := os.Stat(slot + ".held"); !os.IsNotExist(err) {
		t.Error("its marker left")
	}
}

// Hold: neovim run in the worktree, the slot held meanwhile, freed at once
// after (however fresh); left with changes: kept, told, no longer held
func TestHold(t *testing.T) {
	w, root, _ := poolRepo(t)
	seen := filepath.Join(w.runtime, "seen")
	nvim := "#!/bin/sh\npwd >" + seen + "\necho \"$@\" >>" + seen + "\nls " + filepath.Join(slotsDir(), "app") + " >>" + seen +
		"\n[ -z \"$DIRTY\" ] || touch scratch.rb\n"
	_ = os.WriteFile(filepath.Join(w.bin, "nvim"), []byte(nvim), 0o755)
	for _, dirty := range []bool{false, true} {
		t.Setenv("DIRTY", map[bool]string{true: "1"}[dirty])
		_, wt, _, err := Worktree(root, "", "")
		if err != nil {
			t.Fatal(err)
		}
		slot := SlotIn(wt)
		if code := Hold(wt, "acme/api#12", []string{"-c", "drop a.rb"}, io.Discard); code != 0 {
			t.Fatalf("status %d", code)
		}
		b, _ := os.ReadFile(seen)
		if want := wt + "\n-c drop a.rb\n1\n1.held\n"; string(b) != want {
			t.Errorf("neovim saw %q, want %q", b, want)
		}
		if dirty {
			if !taken(slot) || held(slot) || HeldFor("acme/api#12") != "" {
				t.Error("changed: not kept, or still held")
			}
			if _, err := os.Stat(slot + ".kept"); err != nil {
				t.Error("kept, not told")
			}
		} else if taken(slot) {
			t.Error("not freed once neovim's over")
		}
	}
}
