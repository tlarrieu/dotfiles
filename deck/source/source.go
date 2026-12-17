// Package source reads what the shell side writes: the trackers' records
// (merge-queue, review-queue, local-work, sentry-issues, linear-issues,
// linear-projects), agent-list's, and the agents' state files. Formats:
// records.go (the records), deck/agents (the state files)
package source

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"deck/clean"
	"deck/settings"
)

// Record is one line of a tracker's output, by field name. Missing fields
// read as "-", as the trackers write them
type Record map[string]string

func (r Record) Get(field string) string {
	if v := r[field]; v != "" {
		return v
	}
	return "-"
}

// Has tells whether field holds something (neither missing nor "-")
func (r Record) Has(field string) bool { return r.Get(field) != "-" }

// Parse reads records: tab separated lines under a "#<field>\t<field>…"
// header. Lines before it, and lines without a tab (failure messages), are
// skipped. A line with more fields than the header gives the last field the
// rest, as bash's read does
func Parse(out []byte) []Record {
	var fields []string
	var records []Record
	for _, line := range strings.Split(string(out), "\n") {
		if fields == nil {
			if strings.HasPrefix(line, "#") {
				fields = strings.Split(strings.TrimPrefix(line, "#"), "\t")
			}
			continue
		}
		if !strings.Contains(line, "\t") {
			continue
		}
		values := strings.SplitN(line, "\t", len(fields))
		r := Record{}
		for i, f := range fields {
			if i < len(values) {
				r[f] = clean.String(values[i]) // (others' text: titles, branches)
			}
		}
		records = append(records, r)
	}
	return records
}

// Scripts is where what's left of the shell side lives, deck's assets
// among it (claude.png, lib/emoji.tsv, harness/fake-agent): ~/scripts,
// linked to the dotfiles' scripts/; $DECK_SCRIPTS overrides it
func Scripts() string {
	if dir := os.Getenv("DECK_SCRIPTS"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "scripts")
}

// Run runs one of deck's commands (see Commands), returning its output and
// exit status (0 on success, -1 when it couldn't run). Exiting 2 (not
// configured, signed out): its complaint instead, what it said on stderr
func Run(name string, args ...string) ([]byte, int) {
	line := Command(name, args...)
	if line == nil {
		return nil, -1
	}
	cmd, _, cancel := limited(line[0], line[1:], runLimit)
	defer cancel()
	var out, complaint bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &complaint
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return out.Bytes(), 0
	case errors.As(err, &exit) && exit.ExitCode() == 2:
		return complaint.Bytes(), 2
	case errors.As(err, &exit):
		return out.Bytes(), exit.ExitCode()
	}
	return nil, -1
}

// The fields of an agent's state file, space separated, in this order (see
// deck/agents)
var agentFields = []string{"state", "pid", "started", "window", "listen_on", "kitty_window", "project",
	"transcript", "since", "pr", "root", "untold", "harness", "tools"}

// AgentsDir holds the agents' state files, one per session
func AgentsDir() string { return filepath.Join(RuntimeHome(), "agents") }

// TouchedDir: where agents' changes are told, a file a session (see
// deck agent claude-changed): what changed (github, linear, push), tab, the
// tickets named
func TouchedDir() string { return filepath.Join(RuntimeHome(), "deck", "touched") }

// Unspawned: why agents weren't started, by what they were for: a pull
// request (owner/repo#number), a Sentry issue (sentry/<id>), a Linear
// ticket (linear/<id>): what agent-pr told (see unspawned in
// deck/agents), until dismissed
func Unspawned() map[string]string {
	out := map[string]string{}
	paths, _ := filepath.Glob(filepath.Join(AgentsDir(), ".unspawned.*"))
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		pr := strings.Replace(strings.TrimPrefix(filepath.Base(p), ".unspawned."), ":", "/", 1)
		out[pr] = strings.TrimSpace(string(data))
	}
	return out
}

// TaskPrompts: what the prompts scripts sent agents stand for (agent-pr's
// tasks: "agent-pr: fix #12"), by their text's key (see PromptKey), as
// agents.PromptTold records them
func TaskPrompts() map[string]string {
	out := map[string]string{}
	data, _ := os.ReadFile(filepath.Join(AgentsDir(), ".prompts"))
	for _, line := range strings.Split(string(data), "\n") {
		if key, label, ok := strings.Cut(line, "\t"); ok && label != "" {
			out[key] = label
		}
	}
	return out
}

// PromptKey: a prompt's key, as agent_prompt_told makes it: the sha256 of
// its text, its whitespace collapsed (a transcript wrapping or trimming it
// alike)
func PromptKey(text string) string {
	sum := sha256.Sum256([]byte(strings.Join(strings.Fields(text), " ")))
	return hex.EncodeToString(sum[:])
}

// DismissUnspawned: pull request pr's why (see Unspawned), gone
func DismissUnspawned(pr string) error {
	err := os.Remove(filepath.Join(AgentsDir(), ".unspawned."+strings.Replace(pr, "/", ":", 1)))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// ReadAgent reads session's state file (an empty record when there's none)
func ReadAgent(session string) Record {
	r := Record{}
	data, err := os.ReadFile(filepath.Join(AgentsDir(), session))
	if err != nil {
		return r
	}
	line, _, _ := strings.Cut(string(data), "\n")
	values := strings.Fields(line)
	for i, f := range agentFields {
		if i < len(values) {
			r[f] = values[i]
		}
	}
	if i := len(agentFields) - 1; len(values) > len(agentFields) {
		r[agentFields[i]] = strings.Join(values[i:], " ")
	}
	if !r.Has("harness") {
		r["harness"] = "claude"
	}
	return r
}

// SettingsFile holds deck's settings, the scripts' too (see deck/settings)
func SettingsFile() string { return settings.File() }

// Trackers: the trackers whose caches deck reads, their state directory
// (under $XDG_STATE_HOME) and cache file, as the scripts keep them
var Trackers = []struct{ Script, Dir, File string }{
	{"merge-queue", "github/merge-queue", "queue.tsv"},
	{"review-queue", "github/reviews", "queue.tsv"},
	{"local-work", "github/local-work", "work.tsv"},
	{"sentry-issues", "sentry/issues", "issues.tsv"},
	{"linear-issues", "linear/issues", "issues.tsv"},
	{"linear-projects", "linear/projects", "projects.tsv"},
}

// StateHome, ConfigHome, RuntimeHome: $XDG_STATE_HOME, $XDG_CONFIG_HOME,
// $XDG_RUNTIME_DIR, else their defaults (as the scripts fall back:
// ~/.local/state, ~/.config, /tmp)
func StateHome() string  { return xdg("XDG_STATE_HOME", ".local/state") }
func ConfigHome() string { return xdg("XDG_CONFIG_HOME", ".config") }
func RuntimeHome() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return dir
	}
	return "/tmp"
}

// xdg: the variable's directory, else under home
func xdg(variable, under string) string {
	if dir := os.Getenv(variable); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, under)
}

// StateDir: tracker script's cache directory ("": not a tracker's)
func StateDir(script string) string {
	for _, t := range Trackers {
		if t.Script == script {
			return filepath.Join(StateHome(), t.Dir)
		}
	}
	return ""
}

// Cached: what `<script> --cached` prints and how it exits (see Run), read
// here, no shell started: its cache (1: stale, its last refresh failed);
// misconfigured: why, exiting 2 (see track's Misconfigured).
// local-work's, not computed yet: from local-work, which computes it
func Cached(script string) ([]byte, int) {
	for _, t := range Trackers {
		if t.Script != script {
			continue
		}
		dir := filepath.Join(StateHome(), t.Dir)
		data, err := os.ReadFile(filepath.Join(dir, t.File))
		if script == "local-work" { // (never stale nor misconfigured)
			if err != nil {
				return Run(script, "--cached")
			}
			return data, 0
		}
		if why, _ := os.ReadFile(filepath.Join(dir, ".misconfigured")); len(why) > 0 {
			return why, 2
		}
		if fileExists(filepath.Join(dir, ".stale")) {
			return data, 1
		}
		return data, 0
	}
	return Run(script, "--cached")
}

// StaleWhy: why script's last refresh failed, as it told in its .stale
// (see the scripts' github_why), its first line ("": none told)
func StaleWhy(script string) string {
	for _, t := range Trackers {
		if t.Script == script {
			data, _ := os.ReadFile(filepath.Join(StateHome(), t.Dir, ".stale"))
			why, _, _ := strings.Cut(strings.TrimSpace(string(data)), "\n")
			return why
		}
	}
	return ""
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }
