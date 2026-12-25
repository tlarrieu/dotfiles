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

var version = regexp.MustCompile(`^[0-9]+(\.[0-9]+)+$`)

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

// claudeAlive: a claude session, not its daemon nor a background session's
// pty host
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

var titled = regexp.MustCompile(`"type":"(custom-title|agent-name|ai-title)"`)

// titles: the transcripts' titles, as read so far, by path. A transcript
// only grows, so the reads go on from there
var titles struct {
	sync.Mutex
	of map[string]*titleRead
}

// titleRead: a transcript read up to a line's start, with its last title of
// each type
type titleRead struct {
	read int64
	last map[string]*string
}

// claudeTitle: the one set, else its agent's name, else the one Claude gave
// it; cut to 90 characters. Read from where it was last read; a shorter
// transcript, rewritten, is read all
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
		if err != nil { // its last line still being written: read again next time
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
	var v *string // null: the next kind's
	if s, ok := raw[field].(string); ok {
		v = &s
	}
	t.last[kind] = v
}

// claudeSkills: the skills a first prompt can call, from their SKILL.md
// frontmatter (the name defaulting to their directory's): mine, then dir's
// (a repository's); a name once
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
				continue // hidden directories left out, as a shell glob does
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

// frontmatter: the last name, description and argument-hint between its
// "---" lines, unquoted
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
		key, value, _ := strings.Cut(line, ":")
		value = unquote(strings.TrimLeft(value, " \t"))
		switch key {
		case "name":
			name = value
		case "description":
			description = value
		case "argument-hint":
			hint = value
		}
	}
	return name, description, hint
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		return s[1 : len(s)-1]
	}
	return s
}
