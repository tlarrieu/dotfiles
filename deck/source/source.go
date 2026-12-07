// Package source reads what the shell side writes: the GitHub trackers'
// records (merge-queue, review-queue, local-work), agent-list's, and the
// agents' state files. Formats: scripts/lib/records.sh, scripts/lib/agents.sh
package source

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
				r[f] = values[i]
			}
		}
		records = append(records, r)
	}
	return records
}

// Scripts is where the shell side lives (~/scripts, linked to the
// dotfiles' scripts/); $DECK_SCRIPTS overrides it
func Scripts() string {
	if dir := os.Getenv("DECK_SCRIPTS"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "scripts")
}

// Run runs one of the scripts, returning its output and exit status (0 on
// success, -1 when it couldn't run). Exiting 2 (not configured, signed
// out): its complaint instead, what it said on stderr
func Run(script string, args ...string) ([]byte, int) {
	cmd := exec.Command(filepath.Join(Scripts(), script), args...)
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
// agent_fields in scripts/lib/agents.sh)
var agentFields = []string{"state", "pid", "started", "window", "listen_on", "kitty_window", "project",
	"transcript", "since", "pr", "root", "untold", "harness", "tools"}

// AgentsDir holds the agents' state files, one per session
func AgentsDir() string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = "/tmp"
	}
	return filepath.Join(dir, "agents")
}

// Unspawned: why agents weren't started, by what they were for: a pull
// request (owner/repo#number), a Sentry issue (sentry/<id>), a Linear
// ticket (linear/<id>): what agent-pr told (see pr_unspawned in
// scripts/lib/agents.sh), until dismissed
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

// SettingsFile holds deck's settings, the scripts' too (see
// scripts/lib/settings.sh)
func SettingsFile() string {
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		home, _ := os.UserHomeDir()
		config = filepath.Join(home, ".config")
	}
	return filepath.Join(config, "deck", "settings.json")
}

// StateDirs are the trackers' cache directories: a change there means new
// records to show
func StateDirs() []string {
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		home, _ := os.UserHomeDir()
		state = filepath.Join(home, ".local", "state")
	}
	var dirs []string
	for _, t := range []string{"merge-queue", "reviews", "local-work"} {
		dirs = append(dirs, filepath.Join(state, "github", t))
	}
	return append(dirs, filepath.Join(state, "sentry", "issues"), // sentry-issues
		filepath.Join(state, "linear", "issues"),   // linear-issues
		filepath.Join(state, "linear", "projects")) // linear-projects
}
