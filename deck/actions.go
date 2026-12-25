package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/fsnotify/fsnotify"

	"deck/board"
	"deck/source"
)

// action: what a key does on a row, through scripts that run detached: deck
// stays open, they outlive it.
func (m *model) action(k string, r *board.Row) tea.Cmd {
	run := func(name string, args ...string) { m.run(nil, name, args...) }
	switch k {
	case "t": // neovim where it's checked out
		return m.openNvim(r)
	case "m", "M", "E":
		return m.settle(r, map[string]string{"m": "model", "M": "mode", "E": "effort"}[k])
	case "T":
		return m.adopt(r)
	case "R":
		return m.restart(r)
	case "o":
		switch {
		case r.URL != "":
			return m.browse(r.URL, r.URL)
		case r.Unpushed:
			m.say("Not on GitHub yet: push it first")
		default:
			m.say("Nothing on GitHub there")
		}
	case "O":
		if r.QueueURL != "" {
			return m.browse(r.QueueURL, r.QueueURL)
		} else {
			m.say("No merge queue there")
		}
	case "f":
		// An agent to fix or review it, or the one on it gets the task (a
		// Sentry issue: to investigate it)
		if r.Issue != nil {
			return m.investigate(r)
		}
		if r.Ticket != nil {
			return m.startTicket(r)
		}
		if r.Task == "" {
			m.say("No pull request to fix or review there (i: prompt an agent)")
			return nil
		}
		args := []string{"--send"}
		if r.At != "" {
			args = append(args, "--in", r.At)
		}
		pr := detailRow(r)
		if r.Session == "" {
			return m.agentFor(r, pr.Repo, itoa(pr.Number), args...)
		}
		run("agent-pr", append(args, r.Task, pr.Repo, itoa(pr.Number))...)
	case "x":
		return m.stop(r)
	case "i": // what its agent asks, answered; else my notes on its work sent; else a prompt
		if q := m.requests[r.Session]; r.Session != "" && q != nil && m.answered[r.Session] != q.ID {
			m.openAnswer(r.Session, q)
			return nil
		}
		if m.unsentNotes(r) > 0 {
			return m.sendNotes(r)
		}
		return m.prompt(r)
	}
	return nil
}

// pushFor: the agent on r commits and pushes its changes, then resolves the
// review threads they address. None on it: one spawned for it. Someone
// else's, or nothing to commit or push: warned, nothing run.
func (m *model) pushFor(r *board.Row) tea.Cmd {
	if r.Task != "fix" {
		m.warn("%s: not my PR", r.Label())
		return nil
	}
	if r.Changed == 0 && !r.Unpushed { // its checkout's, as local-work tells; none here: nothing either
		m.warn("%s: nothing to push", r.Label())
		return nil
	}
	args := []string{}
	if r.At != "" {
		args = append(args, "--in", r.At)
	}
	pr := detailRow(r)
	if r.Session == "" {
		return m.agentTo(r, "push", pr.Repo, itoa(pr.Number), args...)
	}
	m.run(nil, "agent-pr", append(args, "push", pr.Repo, itoa(pr.Number))...)
	return nil
}

// spawnFor: r's agent on its way: its Agent tab shown at once; its
// transcript there once its session's up.
func (m *model) spawnFor(r *board.Row, prompt string) {
	m.spawns[r.Key] = m.now
	delete(m.spawnsBelow, r.Key)
	m.spawnPrompts[r.Key] = strings.TrimSpace(prompt)
	if s := m.selected(); s != nil && s.Key == r.Key {
		m.setTab(tabAgent)
	}
}

// toldAs: a spawn of r's agent on prompt, its prompt told as label, not its
// text. Its card and transcript's turn show the label. nil spawn: none,
// nothing told.
func (m *model) toldAs(r *board.Row, prompt, label string, spawn tea.Cmd) tea.Cmd {
	if spawn == nil {
		return nil
	}
	m.spawnPrompts[r.Key] = label
	sh := m.sh
	return tea.Batch(func() tea.Msg {
		_, _ = sh("agent_prompt_told", prompt, label)
		return nil
	}, spawn)
}

// spawnPrompt: the first prompt of r's agent on its way: deck's, else
// agent-pr's, kept once read. "": not known yet.
func (m *model) spawnPrompt(r *board.Row) string {
	if p := m.spawnPrompts[r.Key]; p != "" || r.Number == 0 || r.Repo == "" {
		return p
	}
	mark := filepath.Join(source.AgentsDir(), ".spawning."+strings.Replace(r.Repo, "/", ":", 1)+"#"+itoa(r.Number))
	data, err := os.ReadFile(mark)
	if err != nil {
		return ""
	}
	p := taskPrompt(strings.TrimSpace(string(data)), source.TaskPrompts())
	if p != "" {
		m.spawnPrompts[r.Key] = p
	}
	return p
}

// agentFor: agent-pr run on repo#number for r. Its mark is dropped once its
// state's written, before its row is read again.
func (m *model) agentFor(r *board.Row, repo, number string, args ...string) tea.Cmd {
	return m.agentTo(r, r.Task, repo, number, args...)
}

func (m *model) agentTo(r *board.Row, task, repo, number string, args ...string) tea.Cmd {
	exited := m.run(nil, "agent-pr", append(args, task, repo, number)...)
	if exited == nil {
		return nil
	}
	prompt := "" // --prompt: mine; else agent-pr's, its mark's
	if i := slices.Index(args, "--prompt"); i >= 0 && i+1 < len(args) {
		prompt = args[i+1]
	}
	m.spawnFor(r, prompt)
	key, at, sh := r.Key, m.now, m.sh
	return func() tea.Msg {
		<-exited
		_, err := sh("pr_spawning_now", repo+"#"+number)
		underWay := err == nil
		if !underWay {
			session, err := sh("pr_agent", repo+"#"+number)
			underWay = err == nil && strings.TrimSpace(session) != ""
		}
		return spawnEndedMsg{key: key, at: at, underWay: underWay}
	}
}

type spawnEndedMsg struct {
	key      string
	at       time.Time
	underWay bool
}

// spawnShown: a spawn shows at most this long (a failing one tells so)
const spawnShown = 5 * time.Minute

// spawnBelow: an agent up on a checkout counts as still on its way this
// long: its worktree is read before its branch is set (detached).
const spawnBelow = 20 * time.Second

func (m *model) spawning(r *board.Row) bool {
	at, ok := m.spawns[r.Key]
	if !ok {
		return false
	}
	up, below := m.agentOn(r.Key)
	if below && !up {
		since, seen := m.spawnsBelow[r.Key]
		if !seen {
			since = m.now
			m.spawnsBelow[r.Key] = since
		}
		up = m.now.Sub(since) > spawnBelow
	}
	if m.now.Sub(at) > spawnShown || up {
		delete(m.spawns, r.Key)
		delete(m.spawnsBelow, r.Key)
		delete(m.spawnPrompts, r.Key)
		return false
	}
	return true
}

func (m *model) unspawnedWhy(r *board.Row) string {
	if key := unspawnedKey(r); key != "" && r.Agent == "" {
		return m.unspawned[key]
	}
	return ""
}

// unspawnedKey: the key a not-started agent is told by: its pull request, or
// its Sentry issue. Its first colon becomes a slash, as in owner/repo. "":
// neither, or a checkout of one.
func unspawnedKey(r *board.Row) string {
	switch {
	case r.Issue != nil:
		return strings.Replace(board.IssueKey(r.Issue.ID), ":", "/", 1)
	case r.Ticket != nil:
		return strings.Replace(board.TicketKey(r.Ticket.ID), ":", "/", 1)
	case r.Number != 0:
		return r.Repo + "#" + itoa(r.Number)
	}
	return ""
}

// The egg in r's agent's place: on its way, not started (red), or none.
type egg int

const (
	noEgg egg = iota
	eggSpawning
	eggFailed
)

func (m *model) eggFor(r *board.Row) egg {
	switch {
	case m.spawning(r):
		return eggSpawning
	case m.unspawnedWhy(r) != "":
		return eggFailed
	}
	return noEgg
}

func (m *model) agentOn(key string) (up, below bool) {
	for _, r := range m.rows {
		if r.Agent != "" {
			up = up || r.Key == key
			below = below || strings.HasPrefix(r.Key, key+":")
		}
	}
	return up, below
}

// browse: focus the browser window already showing page, else open url. Off
// the loop: focusing asks awesome, which may take a moment.
func (m *model) browse(page, url string) tea.Cmd {
	focus, act := m.focus, m.act
	return func() tea.Msg {
		if focus(page) {
			return nil
		}
		if _, err := act(nil, "browser-kiosk", url); err != nil {
			return noteMsg{"browser-kiosk: " + err.Error(), true}
		}
		return nil
	}
}

func (m *model) yank(r *board.Row) tea.Cmd {
	switch {
	case r.URL == "" && r.Unpushed:
		m.say("Not on GitHub yet: push it first")
		return nil
	case r.URL == "":
		m.say("No page to copy there")
		return nil
	}
	return m.copyLink(r.URL)
}

func (m *model) copyLink(url string) tea.Cmd {
	clip := m.clip
	return func() tea.Msg {
		if err := clip(url); err != nil {
			return noteMsg{"Could not copy it: " + err.Error(), true}
		}
		return noteMsg{"Yanked " + url, false}
	}
}

// copyText: copies text to the clipboard; xclip stays behind, serving it.
func copyText(text string) error {
	cmd := exec.Command("xclip", "-selection", "clipboard", "-i")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

// noteMsg: a note to show, from off the loop.
type noteMsg struct {
	text   string
	failed bool
}

// spawn starts a command in a session of its own, its output nowhere. env is
// added to its environment. exited: how it ended, then closed.
func spawn(env []string, name string, args ...string) (exited <-chan error, err error) {
	line := source.Command(name, args...) // one of deck's own commands, else on $PATH
	if line == nil {
		line = append([]string{name}, args...)
	}
	cmd := exec.Command(line[0], line[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1) // nobody waiting: let go all the same
	go func() { done <- cmd.Wait(); close(done) }()
	return done, nil
}

// refreshTrackers reruns trackers, each with its arguments: from GitHub,
// Sentry, Linear (local work: from the disk). They rewrite their caches; the
// watcher reloads.
func refreshTrackers(trackers ...string) tea.Cmd {
	return func() tea.Msg {
		var wg sync.WaitGroup
		var mu sync.Mutex
		var failed []string
		for _, t := range trackers {
			wg.Add(1)
			args := strings.Fields(t)
			go func() {
				defer wg.Done()
				if _, code := source.Run(args[0], args[1:]...); code != 0 {
					mu.Lock()
					failed = append(failed, args[0])
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		return refreshedMsg{failed: failed}
	}
}

var pullPath = regexp.MustCompile(`^/([^/]+/[^/]+)/pull/([0-9]+)`)

// luaSafe: what goes into focusPage's Lua strings: no quote, bracket,
// backslash, space nor control character (none can end a [==[ ]==] one).
var luaSafe = regexp.MustCompile(`^[A-Za-z0-9._~%:@+/-]*$`)

// focusPage jumps to a browser window already showing url: a pull request's,
// on any tab, by its title; else the one opened on it, by its instance
// (chromium's --app windows).
func focusPage(url string) bool {
	lua, ok := focusLua(url)
	if !ok {
		return false
	}
	out, err := exec.Command("awesome-client", lua).Output()
	return err == nil && strings.Contains(string(out), "true")
}

// focusLua: the Lua focusPage has awesome run for url. false: url not safe
// to put in it.
func focusLua(url string) (string, bool) {
	rest := strings.SplitN(strings.SplitN(strings.TrimPrefix(strings.TrimPrefix(url, "https://"), "http://"), "?", 2)[0], "#", 2)[0]
	host, path, _ := strings.Cut(rest, "/")
	path = "/" + path // none: "/"
	instance := host + "_" + strings.ReplaceAll(path, "/", "_")
	pull, number := "", ""
	if m := pullPath.FindStringSubmatch(path); m != nil {
		pull, number = m[1], m[2]
	}
	// Spliced into Lua that awesome runs: a URL anyone wrote (a link in a
	// comment) could close its string and run code. Anything else: not
	// focused; the page opens anew.
	if !luaSafe.MatchString(instance) || !luaSafe.MatchString(pull) {
		return "", false
	}
	return fmt.Sprintf(`
    local instance, pull, number = ([==[%s]==]):gsub('_+$', ''), [==[%s]==], [==[%s]==]
    local title = ' · Pull Request #' .. number .. ' · ' .. pull .. ' '
    for _, c in ipairs(client.get()) do
      local shows = (c.class or ''):lower():find('chrom') and (
        (pull ~= '' and ((c.name or '') .. ' '):find(title, 1, true))
        or (c.instance or ''):gsub('_+$', '') == instance
        or (pull ~= '' and (c.instance or ''):find(instance .. '_', 1, true) == 1))
      if shows then
        if #c:tags() == 0 then require('helpers').create_tag_and_attach_to(c, false) end
        c:jump_to()
        return true
      end
    end
    return false`, instance, pull, number), true
}

// watch calls reload with the sources whose dirs changed. A burst reloads
// once, as it settles: agents at work write on and on, so at most settleMost
// after the first. Every so often, those of every too (agents whose process
// died, the main checkout's branch).
func watch(dirs map[string]string, every time.Duration, everySources []string, reload func(sources []string)) {
	w, err := fsnotify.NewWatcher()
	var events <-chan fsnotify.Event
	var errs <-chan error
	if err == nil {
		for dir := range dirs {
			// Made if missing (an agent's dir, until one first starts after
			// login). Else never watched, left to the clock.
			_ = os.MkdirAll(dir, 0o755)
			_ = w.Add(dir)
		}
		events, errs = w.Events, w.Errors
	}
	changed := map[string]bool{}
	var first time.Time
	settle := time.NewTimer(time.Hour)
	settle.Stop()
	mark := func(sources ...string) {
		if len(changed) == 0 {
			first = time.Now()
		}
		for _, s := range sources {
			changed[s] = true
		}
		settle.Reset(max(min(settleQuiet, settleMost-time.Since(first)), 0))
	}
	tick := time.NewTicker(every)
	for {
		select {
		case e := <-events:
			if passing(e.Name) {
				continue
			}
			mark(dirs[filepath.Dir(e.Name)])
		case <-errs: // overflow: a reload of all catches up
			for _, s := range dirs {
				mark(s)
			}
		case <-settle.C:
			var sources []string
			for s := range changed {
				if s != "" {
					sources = append(sources, s)
				}
			}
			sort.Strings(sources)
			clear(changed)
			reload(sources)
		case <-tick.C:
			reload(everySources)
		}
	}
}

// passing: a file that tells nothing: a tracker's locks, its complaints,
// .stale (how it ended), one written aside before taking another's place.
func passing(file string) bool {
	name := filepath.Base(file)
	return name == ".lock" || name == ".next" || name == ".error" || name == ".asked" || strings.HasSuffix(name, ".tmp")
}

// Settling of a burst: settleQuiet since its last change, settleMost since
// its first at most.
const (
	settleQuiet = 50 * time.Millisecond
	settleMost  = 250 * time.Millisecond
)

// watchSettings tells p once the settings file changed: written over, or
// renamed into place as editors do, so its directory is watched.
func watchSettings(p *tea.Program) {
	file := source.SettingsFile()
	dir := filepath.Dir(file)
	_ = os.MkdirAll(dir, 0o755)
	w, err := fsnotify.NewWatcher()
	if err != nil || w.Add(dir) != nil {
		return
	}
	settle := time.NewTimer(time.Hour)
	settle.Stop()
	for {
		select {
		case e := <-w.Events:
			if filepath.Clean(e.Name) == file && e.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename) != 0 {
				settle.Reset(500 * time.Millisecond)
			}
		case <-w.Errors:
		case <-settle.C:
			p.Send(settingsMsg{})
		}
	}
}

// watchTouched tells p what agents changed on GitHub or Linear, as their
// hook writes it. A renamed-into-place file is read; dotted temporaries are
// left out.
func watchTouched(p *tea.Program) {
	dir := source.TouchedDir()
	_ = os.MkdirAll(dir, 0o755)
	w, err := fsnotify.NewWatcher()
	if err != nil || w.Add(dir) != nil {
		return
	}
	for {
		select {
		case e := <-w.Events:
			name := filepath.Base(e.Name)
			if strings.HasPrefix(name, ".") || e.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename) == 0 {
				continue
			}
			data, err := os.ReadFile(e.Name)
			if err != nil { // renamed away: its new name's event follows
				continue
			}
			_, ids, _ := strings.Cut(strings.TrimSpace(string(data)), "\t")
			p.Send(touchedMsg{session: name, tickets: strings.Fields(ids)})
		case <-w.Errors:
		}
	}
}

type touchedMsg struct {
	session string
	tickets []string
}

// gotTouched: the rows an agent's change is about (its agent's, their
// checkouts', the tickets it named) fetched again at once.
func (m *model) gotTouched(msg touchedMsg) tea.Cmd {
	for _, r := range m.rows {
		mine := r.Session == msg.session || r.Parent != nil && r.Parent.Session == msg.session
		named := r.Ticket != nil && slices.Contains(msg.tickets, r.Ticket.ID)
		if !mine && !named {
			continue
		}
		m.staleWork(r)
	}
	return m.fetchDetails()
}

func watchBoard(p *tea.Program, l *board.Loader) {
	dirs := map[string]string{source.AgentsDir(): "agents"}
	for _, t := range source.Trackers {
		dirs[source.StateDir(t.Script)] = t.Script
	}
	watch(dirs, 30*time.Second, []string{"agents", "main"}, func(sources []string) {
		rows, st := l.Load(append(sources, "main")...) // its branch may have moved with them
		p.Send(boardMsg{rows, st})
	})
}
