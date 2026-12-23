package agents

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Claude Code's adapter (see the contract in doc.go), as the shell's
// claude_<what> had it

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
// background session's pty host)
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

// titles: the transcripts' titles as read so far, by path: deck asks for
// them each time an agent's state changes, a transcript only grows
var titles struct {
	sync.Mutex
	of map[string]*titleRead
}

// titleRead: a transcript read up to read (a line's start), its last title
// of each type
type titleRead struct {
	read int64
	last map[string]*string
}

// claudeTitle: a session's title, from its transcript: the one set, else
// its agent's name, else the one Claude gave it; cut to 90 characters. What
// was written since it was last asked, read alone (shorter: rewritten, all of it)
func claudeTitle(transcript string) string {
	f, err := os.Open(transcript)
	if err != nil {
		return ""
	}
	defer f.Close()
	titles.Lock()
	defer titles.Unlock()
	t := titles.of[transcript]
	if st, err := f.Stat(); err != nil {
		return ""
	} else if t == nil || st.Size() < t.read {
		t = &titleRead{last: map[string]*string{}}
		if titles.of == nil {
			titles.of = map[string]*titleRead{}
		}
		titles.of[transcript] = t
	}
	if _, err := f.Seek(t.read, io.SeekStart); err != nil {
		return ""
	}
	for in := bufio.NewReaderSize(f, 1<<20); ; {
		line, err := in.ReadBytes('\n')
		t.line(line)
		if err != nil { // (its last line still being written: read again next time)
			break
		}
		t.read += int64(len(line))
	}
	for _, kind := range []string{"custom-title", "agent-name", "ai-title"} {
		if v := t.last[kind]; v != nil {
			r := []rune(*v)
			return string(r[:min(90, len(r))])
		}
	}
	return ""
}

// line: a transcript's line, its title kept if it names one
func (t *titleRead) line(line []byte) {
	if !titled.Match(line) {
		return
	}
	var raw map[string]any
	if json.Unmarshal(line, &raw) != nil {
		return
	}
	kind, _ := raw["type"].(string)
	field := map[string]string{"custom-title": "customTitle", "agent-name": "agentName", "ai-title": "aiTitle"}[kind]
	if field == "" {
		return
	}
	var v *string // (null: the next kind's)
	if s, ok := raw[field].(string); ok {
		v = &s
	}
	t.last[kind] = v
}

// claudeSkills: the skills a first prompt can call, a line each: their
// name, a tab, their description, then (told) a tab, what they take, from
// their SKILL.md's frontmatter (the name defaulting to their directory's): mine, then dir's (a repository's);
// a name once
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
			name, description, hint := frontmatter(file)
			if name == "" {
				name = filepath.Base(filepath.Dir(file))
			}
			if !seen[name] {
				seen[name] = true
				line := name + "\t" + description
				if hint != "" {
					line += "\t" + hint
				}
				out = append(out, line)
			}
		}
	}
	return out
}

// frontmatter: a SKILL.md's name, description and argument-hint (from its "---" first
// line to the next, the last of each, unquoted)
func frontmatter(file string) (name, description, hint string) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", "", ""
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) == 0 || lines[0] != "---" {
		return "", "", ""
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
		if v, ok := strings.CutPrefix(line, "argument-hint:"); ok {
			hint = strings.TrimLeft(v, " \t")
		}
	}
	return unquote(name), unquote(description), unquote(hint)
}

// unquote: a value without the quotes around it ("…" or '…')
func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		return s[1 : len(s)-1]
	}
	return s
}
