package board

import (
	"cmp"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"deck/source"
	"deck/transcript"
)

// Status: how the last load went
type Status struct {
	Unwatched   string // no repositories to watch: the trackers' complaint
	// A provider's last refresh failed (its last known state shown): why,
	// as its tracker told it (see source.StaleWhy); "": it didn't
	Stale       string // GitHub's
	SentryStale string
	LinearStale string
	Agents      string // agent-list failed: how
	LinearOut   string // Linear not followed (signed out of the portal): why
	Failed      string // a source that couldn't run at all
	// The projects' view's sections (see Spaces), linear-projects'; their
	// tickets in the rows (in Projects)
	Spaces []Space
	// When each agent's current turn started (its last prompt taken, see
	// agent-state's since), by session: one queued for it taken once a new
	// one starts (see deck's tookQueued)
	Turns map[string]time.Time
}

// Sources: what Load reads, each on its own: the trackers' caches (see
// source.Trackers, by script), the agents (agent-list, their files, titles
// and worktrees), my main checkout (and the projects' short names)
var Sources = []string{"merge-queue", "review-queue", "local-work", "sentry-issues", "linear-issues",
	"linear-projects", "agents", "main"}

// Loader: the inputs as last read, each source's, and how reading it went:
// a reload reads again only the sources said to have changed
type Loader struct {
	mu    sync.Mutex
	in    Inputs
	reads map[string]read
}

// read: how reading a source went: its exit (0, 1 stale, 2 misconfigured,
// else failed, see source.Run), its complaint (2's), why it's stale (1's)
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

// Load reads the sources given again (none: all of them), side by side,
// the others as last read, then builds the rows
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

// readSource reads source name into in (its own fields, under mu)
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
		seen := map[string]bool{} // (agents sharing a checkout: git asked once)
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

// status: how the sources' last reads went. GitHub's trackers (and
// agent-list): unreachable, its last known state; no repositories to watch,
// their complaint. Sentry's: no view followed, no section (sentry-issues
// complains on its own); unreachable, said apart from GitHub. Linear's: as
// Sentry's, but signed out: said (a sign-in away); the projects' view's, as
// Linear's tickets (said there). A source that couldn't run at all: the
// first one's name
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
				if name == "agents" { // (not GitHub's: its own)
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
		case "linear-issues", "linear-projects": // (either: said, in the status line)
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

// PinnedSpaces: the Linear spaces pinned (their names: projects', teams'), as deck's
// linear.pinned setting lists them: what I focus on, first in the
// projects' view (see Spaces)
func PinnedSpaces() []string {
	data, err := os.ReadFile(source.SettingsFile())
	if err != nil {
		return nil
	}
	var settings struct{ Linear struct{ Pinned []string } }
	if json.Unmarshal(data, &settings) != nil {
		return nil
	}
	return settings.Linear.Pinned
}

// Labels: what the projects' view makes of a ticket's labels, as deck's
// linear settings tell: mine (my areas: linear.mine, Backend say), the
// others' (linear.others, Frontend), their glyphs (linear.glyphs: a
// label's, the glyph itself, its row showing it in its labels' place).
// Labels matched in any case
type Labels struct {
	Mine, Others []string
	Glyphs       map[string]string
}

// LinearLabels: deck's linear settings' Labels (none: nothing made of them)
func LinearLabels() Labels {
	data, err := os.ReadFile(source.SettingsFile())
	if err != nil {
		return Labels{}
	}
	var settings struct{ Linear Labels }
	if json.Unmarshal(data, &settings) != nil {
		return Labels{}
	}
	return settings.Linear
}

// elsewhere: whether labels make a ticket someone else's area's: one of the
// others' and none of mine (both: it touches mine too; none: no telling)
func (l Labels) elsewhere(labels []string) bool {
	has := func(set []string) bool {
		return slices.ContainsFunc(labels, func(a string) bool {
			return slices.ContainsFunc(set, func(b string) bool { return strings.EqualFold(a, b) })
		})
	}
	return has(l.Others) && !has(l.Mine)
}

// glyphs: labels' glyphs, in their order, each once (Bug and Defect
// sharing one, say); those without one left out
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

// botUsers: the logins of bots GitHub sees as users (agents' accounts),
// as deck's github.bots setting lists them
func botUsers() map[string]bool {
	bots := map[string]bool{}
	data, err := os.ReadFile(source.SettingsFile())
	if err != nil {
		return bots
	}
	var settings struct{ Github struct{ Bots []string } }
	if json.Unmarshal(data, &settings) != nil {
		return bots
	}
	for _, b := range settings.Github.Bots {
		bots[strings.ToLower(b)] = true
	}
	return bots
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

// failingAgents: the running agents failing over and over (see
// transcript.Failing), by session: Claude's, whose transcripts deck reads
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
