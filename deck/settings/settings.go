// Package settings: deck's settings, what ties it and the scripts to a
// workplace, kept out of the dotfiles in ~/.config/deck/settings.json (see
// scripts/lib/settings.sh, which documents each and creates the file
// missing). Read again at each Load: the file changes while deck runs
// (see watchSettings)
package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Settings: the file's, as lib/settings.sh lists them
type Settings struct {
	GitHub struct {
		Repos           []string // owner/repo, those watched
		ReviewTeams     []string `json:"review_teams"`     // owner/slug
		IgnoredChecks   []string `json:"ignored_checks"`   // no say on merging
		ReviewWorkflows []string `json:"review_workflows"` // prefixes of a bot's review workflows
		Bots            []string // reviewers that are bots, users to GitHub
		Muted           []string // those whose words deck ignores
		Deploy          struct{ Workflow, Tested string }
	} `json:"github"`
	Sentry struct{ View, Token string }
	Linear struct {
		MCP          string `json:"mcp"`
		Pinned       []string
		Mine, Others []string
		Glyphs       map[string]string
		Agents       []string
	}
	Agents struct {
		Projects []struct{ Name, Short string }
	}
}

// File: where they're kept ($XDG_CONFIG_HOME/deck/settings.json)
func File() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "deck", "settings.json")
}

// Shown: File as told ("missing <setting> in ~/.config/deck/settings.json",
// as deck_settings_shown)
func Shown() string {
	file := File()
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(file, home+"/") {
		return "~" + file[len(home):]
	}
	return file
}

// Load: the settings as the file has them now (unreadable, not JSON: none
// set, as deck_settings' {})
func Load() Settings {
	var s Settings
	if data, err := os.ReadFile(File()); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	return s
}
