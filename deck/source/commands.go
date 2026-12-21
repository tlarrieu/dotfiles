package source

import (
	"os"
	"testing"
)

// Commands: deck's commands by their names, those of the scripts they
// were (scripts/agent-spawn, say, before they went): the subcommand
// running each (deck agent spawn). Their docs, and one another's, still
// call them by those names
var Commands = map[string][]string{
	"agent-close-window": {"agent", "close-window"},
	"agent-displayed":    {"agent", "displayed"},
	"agent-jump":         {"agent", "jump"},
	"agent-list":         {"agent", "list"},
	"agent-notify":       {"agent", "notify"},
	"agent-pr":           {"agent", "pr"},
	"agent-setup":        {"agent", "setup"},
	"agent-setup-wait":   {"agent", "setup-wait"},
	"agent-spawn":        {"agent", "spawn"},
	"agent-state":        {"agent", "state"},
	"agent-spawn-times":  {"agent", "spawn-times"},
	"agent-sweep":        {"agent", "sweep"},
	"agent-worktree":     {"agent", "worktree"},
	"agent-warm":         {"agent", "warm"},
	"agent-freshen":      {"agent", "freshen"},
	"agent-hold":         {"agent", "hold"},
	"claude-ask":         {"agent", "claude-ask"},
	"claude-changed":     {"agent", "claude-changed"},
	"claude-hook":        {"agent", "claude-hook"},
	"fake-agent":         {"agent", "fake"},
	"github-refresh":     {"track", "github-refresh"},
	"linear-issues":      {"track", "linear-issues"},
	"linear-projects":    {"track", "linear-projects"},
	"local-work":         {"track", "local-work"},
	"merge-queue":        {"track", "merge-queue"},
	"review-queue":       {"track", "review-queue"},
	"sentry-issues":      {"track", "sentry-issues"},
	"kitty-at":           {"kitty-at"},
	"nvim-at":            {"nvim-at"},
	"mcp-portal":         {"mcp-portal"},
	"note":               {"note"},
}

// Bin: the deck binary deck's commands run: $DECK_BIN, else this one. ""
// in a test binary without DECK_BIN (running itself, it would run the
// tests again)
func Bin() string {
	if bin := os.Getenv("DECK_BIN"); bin != "" {
		return bin
	}
	if testing.Testing() {
		return ""
	}
	self, err := os.Executable()
	if err != nil {
		return "deck"
	}
	return self
}

// Command: command name's command line, args after it: Bin, then its
// subcommand (nil: no such command, or no Bin)
func Command(name string, args ...string) []string {
	sub, ok := Commands[name]
	bin := Bin()
	if !ok || bin == "" {
		return nil
	}
	return append(append([]string{bin}, sub...), args...)
}
