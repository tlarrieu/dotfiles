package board

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"deck/source"
)

// Status: how the last load went
type Status struct {
	Unwatched   string // no repositories to watch: the trackers' complaint
	Stale       bool   // GitHub unreachable: the last known state
	SentryStale bool   // Sentry unreachable: its last known issues
	LinearStale bool   // Linear unreachable: its last known tickets
	LinearOut   string // Linear not followed (signed out of the portal): why
	Failed      string // a source that couldn't run at all
	// The projects' view's sections (see Spaces), linear-projects'; their
	// tickets in the rows (in Projects)
	Spaces      []Space
	SpacesStale bool // Linear unreachable: the last known
}

// Load reads every input, side by side (the trackers' caches, agent-list,
// the agents' files and worktrees, my main checkout), then builds the rows
func Load() ([]*Row, Status) {
	in, st := Gather()
	spaces, rows := Spaces(in.Projects)
	st.Spaces = spaces
	return append(Build(in), rows...), st
}

func Gather() (Inputs, Status) {
	in := Inputs{Now: time.Now()}
	var st Status
	var mu sync.Mutex
	var wg sync.WaitGroup
	tracker := func(script string, into *[]source.Record, args ...string) {
		out, code := source.Run(script, args...)
		mu.Lock()
		defer mu.Unlock()
		switch code {
		case 0:
		case 1:
			st.Stale = true
		case 2:
			st.Unwatched = strings.TrimPrefix(strings.TrimSpace(string(out)), script+": ")
		default:
			st.Failed = script
		}
		*into = source.Parse(out)
	}
	run := func(script string, into *[]source.Record, args ...string) {
		defer wg.Done()
		tracker(script, into, args...)
	}
	wg.Add(8)
	// The projects' view's: as Linear's tickets, unreachable or signed out
	// said there (see linear-issues)
	go func() {
		defer wg.Done()
		out, code := source.Run("linear-projects", "--cached")
		mu.Lock()
		defer mu.Unlock()
		switch code {
		case 0, 1:
			in.Projects, st.SpacesStale = source.Parse(out), code == 1
		case 2:
		default:
			st.Failed = "linear-projects"
		}
	}()
	go run("merge-queue", &in.Mine, "--cached")
	go run("review-queue", &in.Reviews, "--cached")
	go run("local-work", &in.Work, "--cached")
	// The agents, then at once (not waiting for the trackers) their files,
	// titles and worktrees
	go func() {
		defer wg.Done()
		tracker("agent-list", &in.Agents)
		in.AgentFiles = map[string]source.Record{}
		var sessions, roots []string
		for _, a := range in.Agents {
			s := a.Get("session")
			f := source.ReadAgent(s)
			in.AgentFiles[s] = f
			sessions = append(sessions, s)
			if root := f.Get("root"); root != "-" {
				roots = append(roots, root)
			}
		}
		var both sync.WaitGroup
		both.Add(2)
		go func() { defer both.Done(); in.Titles = titles(sessions) }()
		go func() { defer both.Done(); in.Worktrees = worktrees(roots) }()
		both.Wait()
	}()
	// Sentry's: no view followed, no section (sentry-issues complains on
	// its own); unreachable, said apart from GitHub
	// Linear's: as Sentry's, but signed out: said (a sign-in away)
	go func() {
		defer wg.Done()
		out, code := source.Run("linear-issues", "--cached")
		mu.Lock()
		defer mu.Unlock()
		switch code {
		case 0:
			in.Tickets = source.Parse(out)
		case 1:
			in.Tickets, st.LinearStale = source.Parse(out), true
		case 2:
			st.LinearOut = strings.TrimPrefix(strings.TrimSpace(string(out)), "linear-issues: ")
		default:
			st.Failed = "linear-issues"
		}
	}()
	go func() {
		defer wg.Done()
		out, code := source.Run("sentry-issues", "--cached")
		mu.Lock()
		defer mu.Unlock()
		switch code {
		case 0:
			in.Issues = source.Parse(out)
		case 1:
			in.Issues, st.SentryStale = source.Parse(out), true
		case 2:
		default:
			st.Failed = "sentry-issues"
		}
	}()
	go func() {
		defer wg.Done()
		main, branch, repo := mainCheckout()
		mu.Lock()
		in.MainCheckout, in.MainBranch, in.MainRepo = main, branch, repo
		mu.Unlock()
	}()
	in.ShortNames = shortNames()
	wg.Wait()
	return in, st
}

func git(dir string, args ...string) string {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

var githubRepo = regexp.MustCompile(`github\.com[:/](.+?)(?:\.git)?/?$`)

// My main checkout (~/.project: where super+x's dev window works), the
// branch it's on now and its repository
func mainCheckout() (dir, branch, repo string) {
	home, _ := os.UserHomeDir()
	data, err := os.ReadFile(filepath.Join(home, ".project"))
	if err != nil {
		return "", "", ""
	}
	dir = strings.TrimSpace(string(data))
	if strings.HasPrefix(dir, "~") {
		dir = home + dir[1:]
	}
	if dir = git(dir, "rev-parse", "--show-toplevel"); dir == "" {
		return "", "", ""
	}
	branch = git(dir, "branch", "--show-current")
	if m := githubRepo.FindStringSubmatch(git(dir, "remote", "get-url", "origin")); m != nil {
		repo = m[1]
	}
	return dir, branch, repo
}

// Projects' short names: those deck's agents.projects setting gives (in
// ~/.config/deck/settings.json, see scripts/lib/settings.sh)
func shortNames() map[string]string {
	names := map[string]string{}
	data, err := os.ReadFile(source.SettingsFile())
	if err != nil {
		return names
	}
	var settings struct {
		Agents struct {
			Projects []struct{ Name, Short string }
		}
	}
	if json.Unmarshal(data, &settings) != nil {
		return names
	}
	for _, p := range settings.Agents.Projects {
		if p.Name != "" && p.Short != "" {
			names[p.Name] = p.Short
		}
	}
	return names
}

// The agents' session titles, through their harness's adapter (see
// agent_title in scripts/lib/agents.sh), in one go
func titles(sessions []string) map[string]string {
	out := map[string]string{}
	if len(sessions) == 0 {
		return out
	}
	script := `. "$0/lib/agents.sh"
for s; do
  read_agent "$agents_dir/$s" a_
  printf '%s\t%s\n' "$s" "$(agent_title "$a_harness" "$a_transcript" | head -n1)"
done`
	data, err := exec.Command("bash", append([]string{"-c", script, source.Scripts()}, sessions...)...).Output()
	if err != nil && len(data) == 0 {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		if s, title, ok := strings.Cut(line, "\t"); ok {
			out[s] = title
		}
	}
	return out
}

// The agents' worktrees: their repository's common directory, the branch
// checked out
func worktrees(roots []string) map[string]Worktree {
	out := map[string]Worktree{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, root := range roots {
		if _, err := os.Stat(root); err != nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			common := git(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
			if common == "" {
				return
			}
			wt := Worktree{common, git(root, "branch", "--show-current")}
			mu.Lock()
			out[root] = wt
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}
