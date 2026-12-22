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

// Show: deck brought up on agent session, or started on it: its session
// left for deck to take (TakeShown), awesome doing the rest (see
// config/awesome/deck.lua: it knows deck's window, and signals it)
func Show(session string) error {
	file := shownFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(session+"\n"), 0o600); err != nil {
		return err
	}
	// (a Lua error: printed, no failure)
	out, err := exec.Command("awesome-client", `require("deck").show()`).CombinedOutput()
	if err == nil && strings.Contains(strings.ToLower(string(out)), "error") {
		return errors.New(strings.TrimSpace(string(out)))
	}
	return err
}

func shownFile() string { return filepath.Join(source.RuntimeHome(), "deck", "show") }

// TakeShown: the agent deck's asked to show, or the project (its path: left
// there by awesome, see config/awesome/deck.lua) ("": none), taken: once. One
// left long ago (awesome gone, say): not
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
