package board

import (
	"cmp"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"deck/agents"
	"deck/settings"
	"deck/source"
	"deck/transcript"
)

type Status struct {
	Unwatched string // no repositories to watch: the trackers' complaint
	// A provider's last refresh failed (its last known state shown): why, as
	// its tracker told it. "": it didn't.
	Stale       string
	SentryStale string
	LinearStale string
	Agents      string
	LinearOut   string // Linear not followed (signed out of the portal): why
	Failed      string // a source that couldn't run at all
	// The projects' view's sections, linear-projects'; their tickets in the
	// rows (in Projects)
	Spaces []Space
	// By session: when its last prompt was taken; one queued, once its turn
	// starts
	Turns map[string]time.Time
}

var Sources = []string{"merge-queue", "review-queue", "local-work", "sentry-issues", "linear-issues",
	"linear-projects", "agents", "main"}

// Loader: a reload reads again only the sources said to have changed; the
// others' inputs stay as last read.
type Loader struct {
	mu    sync.Mutex
	in    Inputs
	reads map[string]read
}

// read: its exit (0, 1 stale, 2 misconfigured, else failed), its complaint
// (2's), why it's stale (1's).
type read struct {
	code      int
	complaint string
	why       string
}

// staleWhy: why a tracker's last refresh failed, as it told (none told,
// a .stale of before: that it did)
func staleWhy(script string) string {
	return cmp.Or(source.StaleWhy(script), "last refresh failed")
}

func (l *Loader) Load(sources ...string) ([]*Row, Status) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.reads == nil {
		l.reads, sources = map[string]read{}, nil
	}
	if len(sources) == 0 {
		sources = Sources
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, name := range sources {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := readSource(name, &l.in, &mu)
			mu.Lock()
			l.reads[name] = r
			mu.Unlock()
		}()
	}
	wg.Wait()
	l.in.Now = time.Now()
	st := l.status()
	spaces, rows := Spaces(l.in.Projects, l.in.Tickets, PinnedSpaces(), LinearLabels(), l.in.MainCheckout)
	st.Spaces = spaces
	st.Turns = map[string]time.Time{}
	for _, a := range l.in.Agents {
		if since := epoch(a.Get("since")); !since.IsZero() {
			st.Turns[a.Get("session")] = since
		}
	}
	return append(Build(l.in), rows...), st
}

// readSource: fills its own fields of in, under mu.
func readSource(name string, in *Inputs, mu *sync.Mutex) read {
	set := func(f func()) {
		mu.Lock()
		defer mu.Unlock()
		f()
	}
	switch name {
	case "agents": // agent-list, then at once its agents' files, titles and worktrees
		out, code := source.Run("agent-list")
		r := read{code: code}
		if code == 2 {
			r.complaint, out = string(out), nil
		}
		agents := source.Parse(out)
		files := map[string]source.Record{}
		var sessions, roots []string
		seen := map[string]bool{} // agents sharing a checkout: git asked once
		for _, a := range agents {
			s := a.Get("session")
			f := source.ReadAgent(s)
			files[s] = f
			sessions = append(sessions, s)
			if root := f.Get("root"); root != "-" && !seen[root] {
				seen[root] = true
				roots = append(roots, root)
			}
		}
		var all sync.WaitGroup
		var names map[string]string
		var trees map[string]Worktree
		var failing map[string]bool
		all.Add(3)
		go func() { defer all.Done(); names = titles(sessions) }()
		go func() { defer all.Done(); trees = worktrees(roots) }()
		go func() { defer all.Done(); failing = failingAgents(agents, files) }()
		all.Wait()
		set(func() {
			in.Agents, in.AgentFiles, in.Titles, in.Worktrees, in.Failing = agents, files, names, trees, failing
		})
		return r
	case "main":
		main, branch, repo := mainCheckout()
		names, bots := shortNames(), botUsers()
		set(func() {
			in.MainCheckout, in.MainBranch, in.MainRepo, in.ShortNames, in.Bots = main, branch, repo, names, bots
		})
		return read{}
	}
	out, code := source.Cached(name)
	r := read{code: code}
	switch code {
	case 1:
		r.why = staleWhy(name)
	case 2:
		r.complaint, out = string(out), nil
	}
	recs := source.Parse(out)
	set(func() {
		switch name {
		case "merge-queue":
			in.Mine = recs
		case "review-queue":
			in.Reviews = recs
		case "local-work":
			in.Work = recs
		case "sentry-issues":
			in.Issues = recs
		case "linear-issues":
			in.Tickets = recs
		case "linear-projects":
			in.Projects = recs
		}
	})
	return r
}

// status: GitHub's trackers and agent-list share a line; Sentry's and
// Linear's are said apart: signing in to Linear is up to me
func (l *Loader) status() Status {
	var st Status
	for _, name := range Sources {
		r := l.reads[name]
		switch name {
		case "merge-queue", "review-queue", "local-work", "agents":
			script := map[string]string{"agents": "agent-list"}[name]
			if script == "" {
				script = name
			}
			switch r.code {
			case 0:
			case 1:
				if name == "agents" { // not GitHub's: its own
					st.Agents = "agent-list failed (exit 1)"
					continue
				}
				st.Stale = cmp.Or(st.Stale, r.why)
			case 2:
				st.Unwatched = strings.TrimPrefix(strings.TrimSpace(r.complaint), script+": ")
			default:
				st.Failed = cmp.Or(st.Failed, script)
			}
			continue
		case "sentry-issues":
			st.SentryStale = r.why
		case "linear-issues", "linear-projects": // either: said, in the status line
			st.LinearStale = cmp.Or(st.LinearStale, r.why)
			if r.code == 2 {
				st.LinearOut = cmp.Or(st.LinearOut, strings.TrimPrefix(strings.TrimSpace(r.complaint), name+": "))
			}
		}
		if r.code > 2 || r.code < 0 {
			st.Failed = cmp.Or(st.Failed, name)
		}
	}
	return st
}

func git(dir string, args ...string) string {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

var githubRepo = regexp.MustCompile(`github\.com[:/](.+?)(?:\.git)?/?$`)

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

func PinnedSpaces() []string { return settings.Load().Linear.Pinned }

// Labels: mine: my areas' (Backend, say); the others' (Frontend); glyphs: a
// label's, shown in its place. Labels match in any case
type Labels struct {
	Mine, Others []string
	Glyphs       map[string]string
}

func LinearLabels() Labels {
	l := settings.Load().Linear
	return Labels{Mine: l.Mine, Others: l.Others, Glyphs: l.Glyphs}
}

// elsewhere: one of the others' labels and none of mine (both: it touches
// mine too; none: no telling)
func (l Labels) elsewhere(labels []string) bool {
	has := func(set []string) bool {
		return slices.ContainsFunc(labels, func(a string) bool {
			return slices.ContainsFunc(set, func(b string) bool { return strings.EqualFold(a, b) })
		})
	}
	return has(l.Others) && !has(l.Mine)
}

// glyphs: each once: Bug and Defect may share one
func (l Labels) glyphs(labels []string) []string {
	var out []string
	for _, a := range labels {
		for name, g := range l.Glyphs {
			if strings.EqualFold(name, a) && g != "" && !slices.Contains(out, g) {
				out = append(out, g)
			}
		}
	}
	return out
}

func shortNames() map[string]string { return settings.Load().ShortNames() }

// botUsers: the bots GitHub sees as users (agents' accounts)
func botUsers() map[string]bool {
	bots := map[string]bool{}
	for _, b := range settings.Load().GitHub.Bots {
		bots[strings.ToLower(b)] = true
	}
	return bots
}

func titles(sessions []string) map[string]string {
	out := map[string]string{}
	for _, s := range sessions {
		out[s] = agents.Title(s)
	}
	return out
}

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

// failingAgents: Claude's alone, whose transcripts deck reads
func failingAgents(agents []source.Record, files map[string]source.Record) map[string]bool {
	out := map[string]bool{}
	for _, a := range agents {
		s := a.Get("session")
		f := files[s]
		if a.Get("state") != "running" || cmp.Or(f.Get("harness"), "claude") != "claude" {
			continue
		}
		if path := f.Get("transcript"); path != "" && path != "-" && transcript.Failing(path) {
			out[s] = true
		}
	}
	return out
}
