package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"deck/source"
)

// Claude Code's adapter, the parts deck needs (lib/harness/claude.sh's
// claude_<what>, the same)

// version: claude's process name, as its binary names it (2.1.3, say)
var version = regexp.MustCompile(`^[0-9]+(\.[0-9]+)+$`)

// args: a process's first arguments (n at most)
func args(pid string, n int) []string {
	b, err := os.ReadFile("/proc/" + pid + "/cmdline")
	if err != nil {
		return nil
	}
	l := strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
	if n > 0 && len(l) > n {
		l = l[:n]
	}
	return l
}

// claudeAlive: whether pid is a claude session (not its daemon, nor a
// background session's pty host): claude_alive
func claudeAlive(pid string) bool {
	if pid == "" || strings.Trim(pid, "0123456789") != "" {
		return false
	}
	comm, err := os.ReadFile("/proc/" + pid + "/comm")
	if err != nil {
		return false
	}
	if c := strings.TrimSuffix(string(comm), "\n"); c != "claude" && !version.MatchString(c) {
		return false
	}
	if a := args(pid, 2); len(a) > 1 && (a[1] == "daemon" || a[1] == "--bg-pty-host") {
		return false
	}
	return true
}

// titled: transcript lines naming the session
var titled = regexp.MustCompile(`"type":"(custom-title|agent-name|ai-title)"`)

// claudeTitle: a session's title, from its transcript: the one set, else
// its agent's name, else the one Claude gave it; cut to 90 characters:
// claude_title
func claudeTitle(transcript string) string {
	f, err := os.Open(transcript)
	if err != nil {
		return ""
	}
	defer f.Close()
	last := map[string]*string{} // (by type: the last one's)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		if !titled.Match(sc.Bytes()) {
			continue
		}
		var raw map[string]any
		if json.Unmarshal(sc.Bytes(), &raw) != nil {
			continue
		}
		kind, _ := raw["type"].(string)
		field := map[string]string{"custom-title": "customTitle", "agent-name": "agentName", "ai-title": "aiTitle"}[kind]
		if field == "" {
			continue
		}
		var v *string // (null: the next kind's)
		if s, ok := raw[field].(string); ok {
			v = &s
		}
		last[kind] = v
	}
	for _, t := range []string{"custom-title", "agent-name", "ai-title"} {
		if v := last[t]; v != nil {
			r := []rune(*v)
			return string(r[:min(90, len(r))])
		}
	}
	return ""
}

// kittyTitle: a kitty window's title ("": unknown)
func kittyTitle(socket, id string) string {
	out, err := exec.Command("kitty", "@", "--to", socket, "ls", "--match", "id:"+id).Output()
	if err != nil {
		return ""
	}
	var ls []struct {
		Tabs []struct {
			Windows []struct{ Title string }
		}
	}
	if json.Unmarshal(out, &ls) != nil || len(ls) == 0 || len(ls[0].Tabs) == 0 || len(ls[0].Tabs[0].Windows) == 0 {
		return ""
	}
	return ls[0].Tabs[0].Windows[0].Title
}

// claudeTerminals: the terminals showing background session session, a
// line each: <X window> <kitty socket> <kitty window>: Claude's agent view
// showing it, by its terminal's title (the session's, after a status
// glyph), then those attached to it (claude attach): claude_terminals
func claudeTerminals(session, transcript string) []string {
	var out []string
	files, _ := filepath.Glob(filepath.Join(source.AgentsDir(), "*"))
	sort.Strings(files)
	title, told := "", false
	for _, f := range files {
		if info, err := os.Stat(f); strings.HasPrefix(filepath.Base(f), ".") || err != nil || !info.Mode().IsRegular() {
			continue // (dot files: no session's)
		}
		v := source.ReadAgent(filepath.Base(f))
		if v.Get("harness") != "claude" {
			continue
		}
		if info, err := os.Stat(v.Get("transcript")); v.Get("state") != "view" && err == nil && info.Mode().IsRegular() {
			continue // (a session of its own: not a view)
		}
		if !claudeAlive(v.Get("pid")) || v.Get("window") == "-" || strings.Trim(v.Get("window"), "0123456789") != "" ||
			v.Get("listen_on") == "-" || v.Get("kitty_window") == "-" {
			continue
		}
		_, shown, ok := strings.Cut(kittyTitle(v.Get("listen_on"), v.Get("kitty_window")), " ")
		if !ok {
			continue
		}
		if !told {
			title, told = claudeTitle(transcript), true
		}
		if title == "" {
			break
		}
		if shown == title || len([]rune(title)) >= 90 && strings.HasPrefix(shown, title) {
			out = append(out, v.Get("window")+" "+v.Get("listen_on")+" "+v.Get("kitty_window"))
		}
	}
	short := ""
	clients, _ := exec.Command("pgrep", "-x", "claude").Output()
	for _, client := range strings.Fields(string(clients)) {
		argv, found := args(client, 0), false
		for i, a := range argv {
			if a != "attach" {
				continue
			}
			if short == "" {
				short = claudeShortID(session)
			}
			if i+1 < len(argv) && first(argv[i+1], 8) == short {
				found = true
			}
		}
		if !found {
			continue
		}
		window, socket, id := "", "-", "-"
		env, _ := os.ReadFile("/proc/" + client + "/environ")
		for _, v := range strings.Split(string(env), "\x00") {
			k, val, _ := strings.Cut(v, "=")
			switch k {
			case "WINDOWID":
				window = val
			case "KITTY_LISTEN_ON":
				socket = val
			case "KITTY_WINDOW_ID":
				id = val
			}
		}
		if window != "" && strings.Trim(window, "0123456789") == "" {
			out = append(out, window+" "+socket+" "+id)
		}
	}
	return out
}

// first: s's first n bytes (bash's ${s:0:n}, its characters: ids are ASCII)
func first(s string, n int) string { return s[:min(n, len(s))] }

// claudeShortID: the id claude's daemon knows background session session
// by (attach takes it): the one it started with, else its first 8
// characters: claude_short_id
func claudeShortID(session string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "claude", "agents", "--json").Output()
	var raw []map[string]any
	if json.Unmarshal(out, &raw) == nil {
		for _, a := range raw {
			if a["kind"] == "background" && a["sessionId"] == session {
				if id, ok := a["id"].(string); ok && id != "" {
					return id
				}
				break
			}
		}
	}
	return first(session, 8)
}

// claudeSkills: the skills a first prompt can call, a line each: their
// name, a tab, their description, from their SKILL.md's frontmatter (the
// name defaulting to their directory's): mine, then dir's (a repository's);
// a name once: claude_skills
func claudeSkills(dir string) []string {
	home, _ := os.UserHomeDir()
	roots := []string{filepath.Join(home, ".claude", "skills")}
	if dir != "" {
		roots = append(roots, filepath.Join(dir, ".claude", "skills"))
	}
	var out []string
	seen := map[string]bool{}
	for _, root := range roots {
		files, _ := filepath.Glob(filepath.Join(root, "*", "SKILL.md"))
		sort.Strings(files)
		for _, file := range files {
			if info, err := os.Stat(file); strings.HasPrefix(filepath.Base(filepath.Dir(file)), ".") || err != nil || !info.Mode().IsRegular() {
				continue // (as the shell's glob: hidden directories left out)
			}
			name, description := frontmatter(file)
			if name == "" {
				name = filepath.Base(filepath.Dir(file))
			}
			if !seen[name] {
				seen[name] = true
				out = append(out, name+"\t"+description)
			}
		}
	}
	return out
}

// frontmatter: a SKILL.md's name and description (as claude_skills' awk
// reads them: from its "---" first line to the next, the last of each,
// unquoted)
func frontmatter(file string) (name, description string) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", ""
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) == 0 || lines[0] != "---" {
		return "", ""
	}
	for _, line := range lines[1:] {
		if line == "---" {
			break
		}
		if v, ok := strings.CutPrefix(line, "name:"); ok {
			name = strings.TrimLeft(v, " \t")
		}
		if v, ok := strings.CutPrefix(line, "description:"); ok {
			description = strings.TrimLeft(v, " \t")
		}
	}
	return unquote(name), unquote(description)
}

// unquote: a value without the quotes around it ("…" or '…')
func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		return s[1 : len(s)-1]
	}
	return s
}
