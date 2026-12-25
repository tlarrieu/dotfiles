// Package track: the trackers (merge-queue, review-queue, local-work,
// sentry-issues, linear-issues, linear-projects) in Go, run as deck track
// <name>: what they share (a lock, their refresh tracked, their caches,
// why they fail, notifying), and each tracker in a file of its own. Their
// caches, state files, output and exit statuses as the scripts had them: 0, 1
// stale (the cache printed), 2 not configured
package track

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"deck/files"
	"deck/github"
	"deck/settings"
	"deck/source"
)

// Trackers: each by its name, run with its arguments, printing on out,
// complaining on errs; its exit status
var Trackers = map[string]func(t *T, args []string) int{}

// Main: deck track <name> [<argument>…]
func Main(args []string, out, errs io.Writer) int {
	if len(args) > 0 && args[0] == "github-refresh" { // (deck help github-refresh)
		return Refresh(args[1:], errs)
	}
	if len(args) > 0 && args[0] == "github-refresh-detached" { // (its background part)
		return refreshDetached(args[1:])
	}
	if len(args) == 0 || Trackers[args[0]] == nil {
		var names []string
		for n := range Trackers {
			names = append(names, n)
		}
		fmt.Fprintln(errs, "usage: deck track <tracker> [<argument>…], a tracker of:", strings.Join(names, " "))
		return 2
	}
	t := &T{Name: args[0], Out: out, Errs: errs, ctx: context.Background()}
	code := Trackers[args[0]](t, args[1:])
	t.finish(code)
	return code
}

// T: a tracker's run
type T struct {
	Name      string // its script's (merge-queue, say)
	Dir       string // its state directory
	Cache     string // its records, printed
	Out, Errs io.Writer

	ctx      context.Context
	tracked  bool   // its refresh tracked (see Track)
	provider string // whose complaints .error holds (github, sentry, linear)
	staleWhy string
	lock     *os.File // (held while it runs)
	changed  bool     // what awesome shows of it: its cache, its configuration (see Emit)
}

// Ctx: the run's context
func (t *T) Ctx() context.Context { return t.ctx }

// Setup: its state directory and cache, made (the files given touched)
func (t *T) Setup(dir, cache string, touch ...string) {
	t.Dir, t.Cache = dir, cache
	_ = os.MkdirAll(dir, 0o755)
	for _, f := range append([]string{cache}, touch...) {
		if fh, err := os.OpenFile(f, os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			fh.Close()
		}
	}
}

// File: a file of its state directory
func (t *T) File(name string) string { return filepath.Join(t.Dir, name) }

// PrintCache: its cache, as it is
func (t *T) PrintCache() {
	b, _ := os.ReadFile(t.Cache)
	_, _ = t.Out.Write(b)
}

// Stale: the cache printed, the run failing (exit 1)
func (t *T) Stale() int {
	t.PrintCache()
	return 1
}

// Misconfigured: not configured (message, said on stderr, notified once
// until fixed: <state dir>/.misconfigured holds it), exit 2
func (t *T) Misconfigured(app, title, message string) int {
	fmt.Fprintln(t.Errs, t.Name+": "+message)
	if info, err := os.Stat(t.File(".misconfigured")); err != nil || info.Size() == 0 {
		_ = os.WriteFile(t.File(".misconfigured"), []byte(t.Name+": "+message+"\n"), 0o644)
		_ = exec.Command("notify-send", "--app-name="+app, "--urgency=critical", title, message).Run()
	}
	return 2
}

// Repos: the repositories watched (github.repos), as a search qualifier
// ((repo:a OR repo:b)); none: misconfigured (app, title: its notification's,
// see Misconfigured), false
func (t *T) Repos(app, title string) (string, bool) {
	var repos []string
	for _, r := range settings.Load().GitHub.Repos {
		repos = append(repos, "repo:"+r)
	}
	if len(repos) == 0 {
		t.Misconfigured(app, title, "missing repos in "+settings.Shown())
		return "", false
	}
	t.Configured()
	return "(" + strings.Join(repos, " OR ") + ")", true
}

// Configured: its configuration fine (.misconfigured gone)
func (t *T) Configured() {
	if os.Remove(t.File(".misconfigured")) == nil {
		t.changed = true
	}
}

// Cached: --cached: the cache, ending as the last refresh did: 2 not
// configured (why on stderr), 1 stale, else 0
func (t *T) Cached() int {
	if b, err := os.ReadFile(t.File(".misconfigured")); err == nil && len(b) > 0 {
		_, _ = t.Errs.Write(b)
		return 2
	}
	t.PrintCache()
	if _, err := os.Stat(t.File(".stale")); err == nil {
		return 1
	}
	return 0
}

// flock: path locked (wait: at most; 0: not waiting), its file held
func flock(path string, wait time.Duration) (*os.File, bool) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, false
	}
	deadline := time.Now().Add(wait)
	for {
		if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
			return f, true
		}
		if !time.Now().Before(deadline) {
			f.Close()
			return nil, false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Lock: one refresh at a time. One running already: queued
// behind it, to run next (it may have asked before what we're run for).
// Another queued already: it starts after us, so it's ours too: waited
// for, its cache printed. Waits bounded (90 seconds each): past them, the
// cache printed, stale. ok: go ahead; else done, its exit status
func (t *T) Lock() (code int, ok bool) {
	if f, got := flock(t.File(".lock"), 0); got {
		t.lock = f
		return 0, true
	}
	if next, got := flock(t.File(".next"), 0); got {
		// Next: once running, the next one to come queues behind us
		f, got := flock(t.File(".lock"), 90*time.Second)
		next.Close()
		if !got {
			return t.Stale(), false
		}
		t.lock = f
		return 0, true
	}
	// The queued one takes the lock once it starts, then holds it until done
	next, got := flock(t.File(".next"), 90*time.Second)
	if !got {
		return t.Stale(), false
	}
	next.Close()
	f, got := flock(t.File(".lock"), 90*time.Second)
	if !got {
		return t.Stale(), false
	}
	f.Close()
	t.PrintCache()
	return 0, false
}

// Ask: what a run is asked for alone (pull requests), left for whichever
// takes the lock next, before it's asked for: a run queued already does
// them too, as this one won't run then (see Lock)
func (t *T) Ask(what []string) {
	if f, err := os.OpenFile(t.File(".asked"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		_, _ = f.WriteString(joinLines(what))
		f.Close()
	}
}

// Asked: what was asked for so far (see Ask), each once, no more asked
// for: the lock held
func (t *T) Asked() []string {
	taken := t.File(".asked.tmp")
	if os.Rename(t.File(".asked"), taken) != nil {
		return nil
	}
	defer os.Remove(taken)
	var out []string
	for _, a := range Lines(taken) {
		if !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

// Unlock: the lock given up (merge-queue's, running itself again)
func (t *T) Unlock() {
	if t.lock != nil {
		t.lock.Close()
		t.lock = nil
	}
}

// Track: its refresh tracked, once holding the lock: its
// calls' complaints in .error (emptied now), how it ends in .stale (see
// finish). provider: whose complaints they are
func (t *T) Track(provider string) {
	t.tracked, t.provider, t.staleWhy = true, provider, ""
	_ = os.WriteFile(t.File(".error"), nil, 0o644)
}

// finish: how the refresh ended, for --cached to replay:
// failing (1), why, in .stale; else none
func (t *T) finish(code int) {
	if !t.tracked {
		return
	}
	if code == 1 {
		_ = os.WriteFile(t.File(".stale"), []byte(t.Why()+"\n"), 0o644)
	} else {
		_ = os.Remove(t.File(".stale"))
	}
}

// Complain: a call's complaint kept, in .error
func (t *T) Complain(err error) {
	if err == nil || !t.tracked {
		return
	}
	f, ferr := os.OpenFile(t.File(".error"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if ferr != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, complaint(err))
}

// Failed: a call it fails without: its complaint kept, the cache printed,
// stale
func (t *T) Failed(err error) int {
	t.Complain(err)
	return t.Stale()
}

// complaint: an error as the scripts' calls said it (gh's, curl's):
// timeouts as such
func complaint(err error) string {
	var t interface{ Timeout() bool }
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &t) && t.Timeout() {
		return "timed out: " + err.Error()
	}
	return err.Error()
}

// SetStale: the refresh failing, why (over what .error tells)
func (t *T) SetStale(why string) { t.staleWhy = why }

// Unexpected: an answer not as expected: said, its file to see
func (t *T) Unexpected(err error) int {
	t.Complain(fmt.Errorf("%s: unexpected answer: %w", t.Name, err))
	t.SetStale("unexpected answer to " + t.Name + " · see " + shown(t.File(".error")))
	return t.Stale()
}

// shown: a path, ~ for my home
func shown(path string) string {
	if home, _ := os.UserHomeDir(); home != "" && strings.HasPrefix(path, home) {
		return "~" + path[len(home):]
	}
	return path
}

// Why: why the refresh failed, said: SetStale's, else what its calls
// complained of told as what it means, what to do (but to wait:
// "retrying", the poll trying again on its own), else its first line
func (t *T) Why() string {
	if t.staleWhy != "" {
		return t.staleWhy
	}
	b, _ := os.ReadFile(t.File(".error"))
	var lines []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) != "" {
			l = strings.TrimPrefix(strings.TrimPrefix(l, "mcp-portal: "), "Error: ")
			lines = append(lines, l)
		}
	}
	text := strings.Join(lines, "\n")
	has := func(any ...string) bool {
		for _, s := range any {
			if strings.Contains(text, s) {
				return true
			}
		}
		return false
	}
	switch {
	case has("timed out"):
		return "timed out · retrying"
	case has("Dynamic worker concurrency limit"):
		return "portal busy (too many calls at once) · retrying"
	case has("rate limit", "returned error: 429", "answered 429"):
		if t.provider == "github" {
			if c, err := github.Default(); err == nil {
				if reset := c.RateLimitReset(t.ctx); !reset.IsZero() {
					return "rate limited until " + reset.Format("15:04")
				}
			}
		}
		return "rate limited · retrying"
	case has("gh auth login", "HTTP 401", "Bad credentials", "gh: not signed in"):
		return "signed out · run gh auth login"
	case has("returned error: 401", "returned error: 403", "answered 401", "answered 403"):
		return "token rejected · renew sentry.token in " + settings.Shown()
	case has("missing token in"):
		i := strings.Index(text, "missing token in ")
		line, _, _ := strings.Cut(text[i:], "\n")
		return line
	case has("error connecting to", "dial tcp", "no such host", "Could not resolve host", "Failed to connect",
		"name resolution", "Network is unreachable", "could not reach the portal"):
		return "offline · retrying"
	case text == "":
		return "failed without saying why"
	}
	first, _, _ := strings.Cut(text, "\n")
	if r := []rune(first); len(r) > 120 {
		first = string(r[:120])
	}
	return first + " · see " + shown(t.File(".error"))
}

// Initialized: whether it ran before (its first run tells nothing of the
// backlog); Initialize: it did
func (t *T) Initialized() bool {
	_, err := os.Stat(t.File(".initialized"))
	return err == nil
}

func (t *T) Initialize() {
	if f, err := os.OpenFile(t.File(".initialized"), os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		f.Close()
	}
}

// notifyScript: a notification which, clicked, opens its page; one of my
// pull requests needing a fix, a second action: Fix with an agent (see
// agent-pr). Waiting for the click detached
const notifyScript = `app=$1 urgency=$2 title=$3 body=$4 url=$5 repo=$6 number=$7 deck=$8; shift 8
    case "$(notify-send --app-name="$app" --urgency="$urgency" --action=default=Open "$@" --wait "$title" "$body")" in
      default) exec browser-kiosk "$url" ;;
      fix) exec "$deck" agent pr fix "$repo" "$number" ;;
    esac`

// Notify: a notification (app: whose, awesome colors it; urgency: normal,
// critical), clicked opening url; given repo and number, Fix with an
// agent too
func Notify(app, urgency, title, body, url, repo string, number int) {
	args := []string{"-f", "sh", "-c", notifyScript, "sh", app, urgency, title, body, url, "-", "-", source.Bin()}
	if repo != "" {
		args[9], args[10] = repo, fmt.Sprint(number)
		args = append(args, "--action=fix=Fix with an agent")
	}
	_ = exec.Command("setsid", args...).Run() // (setsid -f: forks, returns at once)
}

// Emit: awesome told (its panel follows, rereading the cache)
func Emit(signal string) {
	_ = exec.Command("awesome-client", `awesome.emit_signal("`+signal+`")`).Run()
}

// EmitAsync: the same, not waiting for awesome
func EmitAsync(signal string) {
	cmd := exec.Command("awesome-client", `awesome.emit_signal("`+signal+`")`)
	if cmd.Start() == nil {
		go func() { _ = cmd.Wait() }()
	}
}

// WriteCache: its cache written over, its lines
// ended, blank ones dropped
func (t *T) WriteCache(lines []string) error {
	var b strings.Builder
	for _, l := range lines {
		if l != "" {
			b.WriteString(l + "\n")
		}
	}
	return t.write(b.String())
}

// write: its cache written over with data (see Replace)
func (t *T) write(data string) error {
	if was, err := os.ReadFile(t.Cache); err != nil || string(was) != data {
		t.changed = true
	}
	return Replace(t.Cache, data)
}

// Emit: awesome told, its cache changed, or no longer stale (see finish);
// the same as before: nothing to reread
func (t *T) Emit(tell func(signal string), signal string) {
	if _, err := os.Stat(t.File(".stale")); err == nil || t.changed {
		tell(signal)
	}
}

// Publish: a refresh's end: the cache written over, signal told to awesome,
// the cache printed; its exit status
func (t *T) Publish(lines []string, signal string) int {
	if err := t.WriteCache(lines); err != nil {
		return t.Failed(err)
	}
	t.Emit(Emit, signal)
	t.PrintCache()
	return 0
}

// Replace: path written over with data; left as it
// is, holding it already (deck reads its directory again as it changes)
func Replace(path, data string) error {
	if was, err := os.ReadFile(path); err == nil && string(was) == data {
		return nil
	}
	return files.Write(path, []byte(data), 0o644)
}

// Lines: a file's lines (none: missing)
func Lines(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}
