package agents

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"deck/source"
)

// Show: leaves the session for deck to take (TakeShown); awesome brings
// deck's window up, as it knows it and is signaled.
func Show(session string) error {
	file := shownFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(session+"\n"), 0o600); err != nil {
		return err
	}
	// a Lua error: printed, no failure
	out, err := exec.Command("awesome-client", `require("deck").show()`).CombinedOutput()
	if err == nil && strings.Contains(strings.ToLower(string(out)), "error") {
		return errors.New(strings.TrimSpace(string(out)))
	}
	return err
}

func shownFile() string { return filepath.Join(source.RuntimeHome(), "deck", "show") }

// TakeShown: the agent deck's asked to show, or the project (its path: left
// there by awesome) ("": none), taken once. One left over a minute ago
// (awesome gone, say) is not taken.
func TakeShown() string {
	info, err := os.Stat(shownFile())
	if err != nil {
		return ""
	}
	b, _ := os.ReadFile(shownFile())
	_ = os.Remove(shownFile())
	if time.Since(info.ModTime()) > time.Minute {
		return ""
	}
	return strings.TrimSpace(string(b))
}
