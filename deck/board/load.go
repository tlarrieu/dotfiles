package board

import (
	"cmp"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"deck/agents"
	"deck/notes"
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
	// Since when, by provider (GitHub, Sentry, Linear), those failing
	Failing   map[string]time.Time
	Agents    string
	LinearOut string // Linear not followed (signed out of the portal): why
	Failed    string // a source that couldn't run at all
	// the projects view's sections; their tickets are in the rows
	Spaces []Space
	Duty   settings.Duty
	// GitHub's, Linear's, the gravest first
	Incidents []Incident
	// when its last prompt was taken, by session
	Turns map[string]time.Time
	// Linear's tickets: as they were then, or later. Zero: not known
	TicketsAt time.Time
}

// Incident: open on a service's status page. Parts: "": none named
type Incident struct {
	Service, Parts, Title, URL string
	Serious                    bool
	Since                      time.Time
}

var Sources = []string{"merge-queue", "review-queue", "local-work", "sentry-issues", "linear-issues",
	"linear-projects", "service-status", "agents", "main"}

// Loader: the others' inputs stay as last read.
type Loader struct {
	mu    sync.Mutex
	in    Inputs
	reads map[string]read

	keepMu   sync.Mutex // mu is held as long as a load runs
	last     Inputs     // the last load's
	kept     map[string]kept
	claimed  map[string]claim
	released map[string]time.Time
}

// read: its exit (0, 1 stale, 2 misconfigured, else failed), its complaint
// (2's), why it's stale (1's).
type read struct {
	code      int
	complaint string
	why       string
	since     time.Time // failing: since when
	at        time.Time // what it tells: from then on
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
	return l.build()
}

// Rebuild: built again as last read, no source asked: those claimed since in
func (l *Loader) Rebuild() ([]*Row, Status) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.reads == nil {
		l.reads = map[string]read{}
	}
	return l.build()
}

func (l *Loader) build() ([]*Row, Status) {
	l.in.Now = time.Now()
	st := l.status()
	st.Duty = settings.Load().OnDuty(l.in.Now)
	l.in.Duty = st.Duty
	st.Incidents = l.in.Incidents
	l.in.Flags = notes.AllPending(notes.Dir())
	spaces, rows := Spaces(l.in.Projects, l.in.Tickets, st.Duty.Projects, PinnedSpaces(), LinearLabels(), l.in.MainCheckout)
	Heard(rows, l.in.Said)
	st.Spaces = spaces
	st.Turns = map[string]time.Time{}
	for _, a := range l.in.Agents {
		if since := epoch(a.Get("since")); !since.IsZero() {
			st.Turns[a.Get("session")] = since
		}
	}
	built := Build(l.withKept())
	staff(spaces, built, l.in.Agents)
	lendAgents(rows, built)
	return append(built, rows...), st
}

// readSource: fills its own fields of in, under mu.
func readSource(name string, in *Inputs, mu *sync.Mutex) read {
	set := func(f func()) {
		mu.Lock()
		defer mu.Unlock()
		f()
	}
	switch name {
	case "agents":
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
		var trees, known map[string]Worktree
		set(func() { known = in.Worktrees })
		var failing map[string]bool
		var active map[string]time.Time
		all.Add(3)
		go func() { defer all.Done(); names = titles(sessions) }()
		go func() { defer all.Done(); trees = worktrees(roots, known) }()
		go func() { defer all.Done(); failing, active = agentsAtWork(agents, files) }()
		all.Wait()
		set(func() {
			in.Agents, in.AgentFiles, in.Titles, in.Worktrees, in.Failing, in.Active = agents, files, names, trees, failing, active
		})
		return r
	case "main":
		main, branch, repo, stuck := mainCheckout()
		names, bots := settings.Load().ShortNames(), botUsers()
		set(func() {
			in.ShortNames, in.Bots = names, bots
			if !stuck { // else as last known
				in.MainCheckout, in.MainBranch, in.MainRepo = main, branch, repo
			}
		})
		return read{}
	}
	at := source.WrittenAt(name) // before it's read: never later than what it tells
	out, code := source.Cached(name)
	r := read{code: code, at: at}
	switch code {
	case 1:
		r.why = cmp.Or(source.StaleWhy(name), "last refresh failed")
		r.since = source.StaleSince(filepath.Join(source.StateDir(name), ".stale"))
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
			in.Tickets, in.Links, in.Said = recs, source.Links(), source.Said()
		case "linear-projects":
			in.Projects = recs
		case "service-status":
			in.Incidents = nil
			for _, r := range recs {
				impact := r.Get("impact")
				in.Incidents = append(in.Incidents, Incident{Service: r.Get("service"), Parts: dash(r.Get("parts")), Title: r.Get("title"),
					URL: r.Get("url"), Serious: impact == "major" || impact == "critical", Since: epoch(r.Get("since"))})
			}
		}
	})
	return r
}

var services = map[string]string{"merge-queue": "GitHub", "review-queue": "GitHub", "sentry-issues": "Sentry",
	"linear-issues": "Linear", "linear-projects": "Linear"}

// status: Sentry's and Linear's are said apart: signing in to Linear is up
// to me.
func (l *Loader) status() Status {
	st := Status{Failing: map[string]time.Time{}, TicketsAt: l.reads["linear-issues"].at}
	for _, name := range Sources {
		r := l.reads[name]
		if service := services[name]; service != "" && !r.since.IsZero() {
			if since, ok := st.Failing[service]; !ok || r.since.Before(since) {
				st.Failing[service] = r.since
			}
		}
		switch name {
		case "merge-queue", "review-queue", "local-work", "agents":
			script := name
			if name == "agents" {
				script = "agent-list"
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

// gitLimit: how long a git runs at most: a stuck one would hold the board as
// it is for ever
var gitLimit = 10 * time.Second

// git: "": failed; stuck: stopped at gitLimit, nothing told
func git(dir string, args ...string) (out string, stuck bool) {
	ctx, cancel := context.WithTimeout(context.Background(), gitLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.WaitDelay = time.Second // its output's pipe, held by a child: given up on
	b, err := cmd.Output()
	if err != nil {
		return "", ctx.Err() != nil
	}
	return strings.TrimSpace(string(b)), false
}

var githubRepo = regexp.MustCompile(`github\.com[:/](.+?)(?:\.git)?/?$`)

// mainCheckout: stuck: git was, nothing told
func mainCheckout() (dir, branch, repo string, stuck bool) {
	home, _ := os.UserHomeDir()
	data, err := os.ReadFile(filepath.Join(home, ".project"))
	if err != nil {
		return "", "", "", false
	}
	dir = strings.TrimSpace(string(data))
	if strings.HasPrefix(dir, "~") {
		dir = home + dir[1:]
	}
	if dir, stuck = git(dir, "rev-parse", "--show-toplevel"); dir == "" {
		return "", "", "", stuck
	}
	if branch, stuck = git(dir, "branch", "--show-current"); stuck {
		return "", "", "", true
	}
	origin, stuck := git(dir, "remote", "get-url", "origin")
	if m := githubRepo.FindStringSubmatch(origin); m != nil {
		repo = m[1]
	}
	return dir, branch, repo, stuck
}

func PinnedSpaces() []string { return settings.Load().Linear.Pinned }

// Labels match in any case.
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

// worktrees: known: as last read, kept for those git is stuck in
func worktrees(roots []string, known map[string]Worktree) map[string]Worktree {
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
			var branch string
			common, stuck := git(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
			if common != "" {
				branch, stuck = git(root, "branch", "--show-current")
			}
			wt, ok := Worktree{common, branch}, common != ""
			if stuck {
				wt, ok = known[root]
			}
			if ok {
				mu.Lock()
				out[root] = wt
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out
}

// agentsAtWork: those failing over and over, when each last wrote. Claude's
// alone, whose transcripts deck reads
func agentsAtWork(agents []source.Record, files map[string]source.Record) (failing map[string]bool, active map[string]time.Time) {
	failing, active = map[string]bool{}, map[string]time.Time{}
	for _, a := range agents {
		s := a.Get("session")
		f := files[s]
		if a.Get("state") != "running" || cmp.Or(f.Get("harness"), "claude") != "claude" {
			continue
		}
		path := f.Get("transcript")
		if path == "" || path == "-" {
			continue
		}
		if transcript.Failing(path) {
			failing[s] = true
		}
		active[s] = transcript.LastWritten(path)
	}
	return failing, active
}
