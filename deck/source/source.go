// Package source reads what the trackers and the agents write: their records
// (merge-queue, review-queue, local-work, sentry-issues, linear-issues,
// linear-projects, agent-list), and the agents' state files.
package source

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"deck/clean"
	"deck/settings"
)

// Record: one line of a tracker's output, by field name. Missing fields read
// as "-".
type Record map[string]string

func (r Record) Get(field string) string {
	if v := r[field]; v != "" {
		return v
	}
	return "-"
}

func (r Record) Has(field string) bool { return r.Get(field) != "-" }

// Parse reads records: tab separated lines under a "#<field>\t<field>…"
// header. Lines before it, and lines without a tab (failure messages), are
// skipped. A line with more fields than the header gives the last field the
// rest.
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
				r[f] = clean.String(values[i]) // others' text: titles, branches
			}
		}
		records = append(records, r)
	}
	return records
}

// Run: -1 exit when it couldn't run. Exiting 2 (not configured, signed out):
// its complaint instead, what it said on stderr.
func Run(name string, args ...string) ([]byte, int) {
	line := Command(name, args...)
	if line == nil {
		return nil, -1
	}
	cmd, cancel := limited(line[0], line[1:])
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

// AgentFields: an agent's state file's, space separated, in this order
var AgentFields = []string{"state", "pid", "started", "window", "listen_on", "kitty_window", "project",
	"transcript", "since", "pr", "root", "untold", "harness", "tools", "daemon"}

func AgentsDir() string { return filepath.Join(RuntimeHome(), "agents") }

// TouchedDir: where agents' changes are told, a file a session: what changed
// (github, linear, push), tab, the tickets named.
func TouchedDir() string { return filepath.Join(RuntimeHome(), "deck", "touched") }

// Unspawned: why agents weren't started, by what they were for: a pull
// request (owner/repo#number), a Sentry issue (sentry/<id>), a Linear ticket
// (linear/<id>): what agent-pr told, until dismissed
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

// TaskPrompts: what the prompts sent agents stand for (agent-pr's tasks:
// "agent-pr: fix #12"), by their text's key.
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

func DismissUnspawned(pr string) error {
	err := os.Remove(filepath.Join(AgentsDir(), ".unspawned."+strings.Replace(pr, "/", ":", 1)))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// ReadAgent: an empty record when there's none.
func ReadAgent(session string) Record {
	r, ok := ReadState(filepath.Join(AgentsDir(), session))
	if ok && !r.Has("harness") {
		r["harness"] = "claude"
	}
	return r
}

// ReadState: a state file's fields (ok: there's one), the last one taking
// what's left of the line
func ReadState(path string) (r Record, ok bool) {
	r = Record{}
	data, err := os.ReadFile(path)
	if err != nil {
		return r, false
	}
	line, _, _ := strings.Cut(string(data), "\n")
	values := strings.Fields(line)
	last := len(AgentFields) - 1
	if len(values) > last {
		values = append(values[:last:last], strings.Join(values[last:], " "))
	}
	for i, v := range values {
		r[AgentFields[i]] = v
	}
	return r, true
}

func SettingsFile() string { return settings.File() }

var Trackers = []struct{ Script, Dir, File string }{
	{"merge-queue", "github/merge-queue", "queue.tsv"},
	{"review-queue", "github/reviews", "queue.tsv"},
	{"local-work", "github/local-work", "work.tsv"},
	{"sentry-issues", "sentry/issues", "issues.tsv"},
	{"linear-issues", "linear/issues", "issues.tsv"},
	{"linear-projects", "linear/projects", "projects.tsv"},
	{"service-status", "status", "incidents.tsv"},
}

// StateHome, ConfigHome, RuntimeHome: $XDG_STATE_HOME, $XDG_CONFIG_HOME,
// $XDG_RUNTIME_DIR, else ~/.local/state, ~/.config, /tmp.
func StateHome() string  { return xdg("XDG_STATE_HOME", ".local/state") }
func ConfigHome() string { return xdg("XDG_CONFIG_HOME", ".config") }
func RuntimeHome() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return dir
	}
	return "/tmp"
}

func xdg(variable, under string) string {
	if dir := os.Getenv(variable); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, under)
}

// LinksFile: the tickets Linear links the pull requests deck lists to, a line
// each: owner/repo#number, a tab, their ids (space separated; none: linked to
// none). One not there: Linear doesn't know it, not yet maybe
func LinksFile() string { return filepath.Join(StateDir("linear-issues"), "links.tsv") }

// SaidFile: when someone else last commented on each archived ticket, a line
// each: its id, a tab, then (unix); none: not there
func SaidFile() string { return filepath.Join(StateDir("linear-issues"), "said.tsv") }

func Said() map[string]int64 {
	data, _ := os.ReadFile(SaidFile())
	out := map[string]int64{}
	for _, l := range strings.Split(string(data), "\n") {
		id, at, _ := strings.Cut(l, "\t")
		if n, err := strconv.ParseInt(at, 10, 64); err == nil {
			out[id] = n
		}
	}
	return out
}

func Links() map[string][]string {
	data, _ := os.ReadFile(LinksFile())
	out := map[string][]string{}
	for _, l := range strings.Split(string(data), "\n") {
		if pr, ids, ok := strings.Cut(l, "\t"); ok {
			out[pr] = strings.Fields(ids)
		}
	}
	return out
}

// StateDir: tracker script's cache directory ("": not a tracker's)
// WrittenAt: when script's tracker last had anything new to tell. It asked
// then, if not since
func WrittenAt(script string) time.Time {
	for _, t := range Trackers {
		if t.Script == script {
			if info, err := os.Stat(filepath.Join(StateHome(), t.Dir, t.File)); err == nil {
				return info.ModTime()
			}
		}
	}
	return time.Time{}
}

func StateDir(script string) string {
	for _, t := range Trackers {
		if t.Script == script {
			return filepath.Join(StateHome(), t.Dir)
		}
	}
	return ""
}

// Cached: what `<script> --cached` prints and how it exits, read here, no
// shell started: its cache (1: stale, its last refresh failed);
// misconfigured: why, exiting 2. local-work's, not computed yet: from
// local-work, which computes it
func Cached(script string) ([]byte, int) {
	for _, t := range Trackers {
		if t.Script != script {
			continue
		}
		dir := filepath.Join(StateHome(), t.Dir)
		data, err := os.ReadFile(filepath.Join(dir, t.File))
		if script == "local-work" { // never stale nor misconfigured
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

// StaleWhy: "": none told
func StaleWhy(script string) string {
	dir := StateDir(script)
	if dir == "" {
		return ""
	}
	data, _ := os.ReadFile(filepath.Join(dir, ".stale"))
	why, _, _ := strings.Cut(strings.TrimSpace(string(data)), "\n")
	return why
}

// StaleSince: when a tracker's refreshes started failing, by its .stale file;
// zero: they don't, or untold
func StaleSince(file string) time.Time {
	data, _ := os.ReadFile(file)
	_, rest, _ := strings.Cut(string(data), "\n")
	at, err := strconv.ParseInt(strings.TrimSpace(rest), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(at, 0)
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }
