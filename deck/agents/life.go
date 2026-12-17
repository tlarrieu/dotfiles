package agents

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"deck/source"
)

// The agents' lifecycle (for agent-state, agent-list and the rest): their state files, their
// notifications, what they work on

// fields: a state file's, in order (agent_fields)
var fields = []string{"state", "pid", "started", "window", "listen_on", "kitty_window", "project", "transcript",
	"since", "pr", "root", "untold", "harness", "tools"}

// file: a session's state file
func file(session string) string { return filepath.Join(source.AgentsDir(), session) }

// readFile: a state file's fields (none: missing), its harness defaulting
// to the default one's (read_agent)
func readFile(path string) (source.Record, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return source.Record{}, false
	}
	r := source.Record{}
	line, _, _ := strings.Cut(string(data), "\n")
	values := strings.Fields(line)
	for i, f := range fields {
		if i < len(values) {
			r[f] = values[i]
		}
	}
	if i := len(fields) - 1; len(values) > len(fields) {
		r[fields[i]] = strings.Join(values[i:], " ")
	}
	if r["harness"] == "" {
		r["harness"] = Harness()
	}
	return r, true
}

// writeFile: a state file written at once (through a rename): readers
// never see it half written; what's missing, -: write_agent
func writeFile(path string, r source.Record) error {
	values := make([]string, len(fields))
	for i, f := range fields {
		values[i] = r[f]
		if values[i] == "" {
			values[i] = "-"
		}
	}
	tmp, err := os.CreateTemp(source.AgentsDir(), ".write.")
	if err != nil {
		return err
	}
	_, err = tmp.WriteString(strings.Join(values, " ") + "\n")
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		_ = os.Chmod(tmp.Name(), 0o600) // (as mktemp made them)
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// detach: a command run, not waited for (its output dropped)
func detach(name string, args ...string) {
	cmd := exec.Command(name, args...)
	if cmd.Start() == nil {
		go func() { _ = cmd.Wait() }()
	}
}

// setsid: a command run in a session of its own, outliving us (setsid -f)
func setsid(args ...string) { _ = exec.Command("setsid", append([]string{"-f"}, args...)...).Run() }

// refreshPanel: awesome's agents panel told to reread them
func refreshPanel() { detach("awesome-client", `awesome.emit_signal("agents::update")`) }

// notification: where an agent's notification id is kept (a dot file: no
// session's): agent_notification
func notification(session string) string {
	return filepath.Join(source.AgentsDir(), "."+session+".notification")
}

// notifyScript: agent_notify's, detached: the notification, its id kept,
// clicked: agent-jump to it ($1: deck)
const notifyScript = `
    notify-send --app-name=agents ${8:+--icon="$8"} --urgency="$3" ${6:+--replace-id="$6"} \
      --action=default=Jump --print-id --wait "$4" "$5" | {
      read -r id && echo "$id" >"$7"
      read -r action && [ "$action" = default ] && exec "$1" agent jump "$2"
    }`

// notify: a notification about an agent which, clicked, jumps to it; one
// per agent, a newer one replacing it, under its harness's icon:
// agent_notify
func notify(session, h, urgency, title, body string) {
	id, _ := os.ReadFile(notification(session))
	setsid("sh", "-c", notifyScript, "sh", source.Bin(), session, urgency, title, body,
		strings.TrimRight(string(id), "\n"), notification(session), brand(h, "icon"))
}

// unnotify: an agent's notification closed, once outdated: agent_unnotify
func unnotify(session string) {
	id, err := os.ReadFile(notification(session))
	if err != nil {
		return
	}
	_ = os.Remove(notification(session))
	detach("gdbus", "call", "--session", "--dest", "org.freedesktop.Notifications", "--object-path",
		"/org/freedesktop/Notifications", "--method", "org.freedesktop.Notifications.CloseNotification",
		strings.TrimRight(string(id), "\n"))
}

// Displayed: whether a terminal is on screen: its X window visible in
// awesome and, kitty's remote control reachable, its tab active ("-":
// unknown): agent-displayed
//
// Its usage: deck help agent-displayed (help/text/agent-displayed.txt)
func Displayed(window, socket, id string) bool {
	if window == "" || strings.Trim(window, "0123456789") != "" {
		return false
	}
	out, _ := exec.Command("awesome-client", `
  for _, c in ipairs(client.get()) do
    if c.window == `+window+` then return c:isvisible() end
  end
  return false
`).Output()
	if !strings.Contains(string(out), "true") {
		return false
	}
	if socket == "" || socket == "-" || id == "" || id == "-" {
		return true
	}
	n, err := strconv.Atoi(id)
	if err != nil {
		return false
	}
	ls, err := exec.Command("kitty", "@", "--to", socket, "ls").Output()
	if err != nil {
		return false
	}
	var windows []struct {
		Tabs []struct {
			IsActive bool `json:"is_active"`
			Windows  []struct{ ID int }
		}
	}
	if json.Unmarshal(ls, &windows) != nil {
		return false
	}
	for _, w := range windows {
		for _, t := range w.Tabs {
			for _, win := range t.Windows {
				if t.IsActive && win.ID == n {
					return true
				}
			}
		}
	}
	return false
}

// displayed: whether an agent's terminal is on screen; a background one's
// (no window of its own): one showing it: agent_displayed
func displayed(h, session, transcript, window, socket, id string) bool {
	if window != "-" {
		return Displayed(window, socket, id)
	}
	shown, _ := do(h, "terminals", session, transcript)
	for _, l := range strings.Split(shown, "\n") {
		f := strings.Fields(l)
		for len(f) < 3 {
			f = append(f, "")
		}
		if l != "" && Displayed(f[0], f[1], f[2]) {
			return true
		}
	}
	return false
}

// prompted: agent-pr's agents' first prompts, naming their pull request
var prompted = regexp.MustCompile(`^(Fix|Review) https://github\.com/([^/\s]+/[^/\s]+)/pull/([0-9]+)`)

// sessionPR: the pull request a session works on (<owner/repo>#<number>,
// "": none): the one its first prompt names, else the one agent-pr spawned
// it on (a mark in its worktree's git dir), else the one of mine its
// branch is: session_pr
func sessionPR(h, transcript, root string) string {
	if prompt, ok := do(h, "first_prompt", transcript); ok {
		if m := prompted.FindStringSubmatch(prompt); m != nil {
			return m[2] + "#" + m[3]
		}
	}
	if root == "" || root == "-" {
		return ""
	}
	if dir, err := exec.Command("git", "-C", root, "rev-parse", "--absolute-git-dir").Output(); err == nil {
		if b, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(dir)), "agent-pr")); err == nil {
			line, _, _ := strings.Cut(string(b), "\n")
			if line != "" {
				return line
			}
		}
	}
	return branchPR(root)
}

// branchPR: the pull request of mine (merge-queue's cache) whose head
// branch the worktree at root is on, in the repository its origin is:
// branch_pr
func branchPR(root string) string {
	cache := filepath.Join(source.StateHome(), "github", "merge-queue", "queue.tsv")
	data, err := os.ReadFile(cache)
	if err != nil {
		return ""
	}
	b, err := exec.Command("git", "-C", root, "branch", "--show-current").Output()
	branch := strings.TrimSpace(string(b))
	if err != nil || branch == "" {
		return ""
	}
	o, err := exec.Command("git", "-C", root, "remote", "get-url", "origin").Output()
	if err != nil {
		return ""
	}
	origin := strings.TrimSuffix(strings.TrimSuffix(strings.TrimRight(string(o), "\n"), ".git"), "/")
	origin = strings.ToLower(origin)
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) == 0 {
		return ""
	}
	column := map[string]int{}
	for i, f := range strings.Split(strings.TrimPrefix(lines[0], "#"), "\t") {
		column[f] = i
	}
	get := func(f []string, name string) string {
		if i, ok := column[name]; ok && i < len(f) {
			return f[i]
		}
		return ""
	}
	for _, l := range lines[1:] {
		f := strings.Split(l, "\t")
		if get(f, "branch") != branch {
			continue
		}
		if k := get(f, "kind"); k != "other" && k != "ready" && k != "queued" {
			continue
		}
		repo := strings.ToLower(get(f, "repo"))
		if n := len(origin) - len(repo); n >= 1 && origin[n:] == repo && (origin[n-1] == ':' || origin[n-1] == '/') {
			return get(f, "repo") + "#" + get(f, "number")
		}
	}
	return ""
}

// name: an agent's, for notifications: its project, then its pull request
// (#<number>; sentry:<id>, linear:<id>: as is) or its session's title:
// agent_name
func name(project, pr, h, transcript string) string {
	switch {
	case strings.Contains(pr, "/") && strings.Contains(pr[strings.Index(pr, "/"):], "#"):
		return project + " #" + pr[strings.LastIndex(pr, "#")+1:]
	case pr != "" && pr != "-":
		_, rest, ok := strings.Cut(pr, ":")
		if !ok {
			rest = pr
		}
		return project + " " + rest
	}
	if title, _ := do(h, "title", transcript); title != "" {
		return project + " · " + title
	}
	return project
}
