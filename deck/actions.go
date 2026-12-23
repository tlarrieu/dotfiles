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

// What a key does on a row, through the scripts (agent-pr, agent-spawn…).
// They run detached (deck stays open, they outlive it)
func (m *model) action(k string, r *board.Row) tea.Cmd {
	run := func(name string, args ...string) { m.run(nil, name, args...) }
	switch k {
	case "t": // (neovim where it's checked out, see nvim.go)
		return m.openNvim(r)
	case "m", "M", "E": // (see settle.go)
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
		pr := detailRow(r) // a checkout of it: it
		if r.Session == "" {
			return m.agentFor(r, pr.Repo, itoa(pr.Number), args...)
		}
		run("agent-pr", append(args, r.Task, pr.Repo, itoa(pr.Number))...)
	case "x":
		return m.stop(r)
	case "i": // what its agent asks, answered; else my notes on its work sent (see worknotes.go); else a prompt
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

// pushFor: the agent on r (a pull request of mine, a checkout of it) to
// commit its changes, push them, then resolve the review threads they
// address (agent-pr push); none on it: one spawned for it, as f. Someone
// else's, or nothing to commit nor push: warned, nothing run
func (m *model) pushFor(r *board.Row) tea.Cmd {
	if r.Task != "fix" {
		m.warn("%s: not my PR", r.Label())
		return nil
	}
	if r.Changed == 0 && !r.Unpushed { // (its checkout's, as local-work tells; none here: nothing either)
		m.warn("%s: nothing to push", r.Label())
		return nil
	}
	args := []string{}
	if r.At != "" {
		args = append(args, "--in", r.At)
	}
	pr := detailRow(r) // a checkout of it: it
	if r.Session == "" {
		return m.agentTo(r, "push", pr.Repo, itoa(pr.Number), args...)
	}
	m.run(nil, "agent-pr", append(args, "push", pr.Repo, itoa(pr.Number))...)
	return nil
}

// spawnFor: r's agent on its way (see spawning): its Agent tab shown at
// once (see agentTabShown), switched to (r selected), its transcript
// there once its session's up
func (m *model) spawnFor(r *board.Row, prompt string) {
	m.spawns[r.Key] = m.now
	delete(m.spawnsBelow, r.Key)
	m.spawnPrompts[r.Key] = strings.TrimSpace(prompt)
	if s := m.selected(); s != nil && s.Key == r.Key {
		m.setTab(tabAgent)
	}
}

// toldAs: spawn (a spawn of r's agent on prompt, one of deck's own: f on
// a ticket, an issue), its prompt told as label, as agent-pr's tasks are
// (see agent_prompt_told, taskPrompts): its card, its transcript's turn
// showing label, not its text (nil spawn: none, nothing told)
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
// agent-pr's (its mark holds it, see agents.SpawningNow), kept once read; ""
// not known (yet)
func (m *model) spawnPrompt(r *board.Row) string {
	if p := m.spawnPrompts[r.Key]; p != "" || r.Number == 0 || r.Repo == "" {
		return p
	}
	mark := filepath.Join(source.AgentsDir(), ".spawning."+strings.Replace(r.Repo, "/", ":", 1)+"#"+itoa(r.Number))
	data, err := os.ReadFile(mark)
	if err != nil {
		return ""
	}
	p := taskPrompt(strings.TrimSpace(string(data)), source.TaskPrompts()) // (what it stands for, see taskPrompts)
	if p != "" {
		m.spawnPrompts[r.Key] = p
	}
	return p
}

// agentFor: agent-pr run on repo#number for r, its agent on its way (see
// spawning) until agent-pr ends with none under way: nothing to do, one on
// it already, a failure (it tells which). Its mark tells (see
// agents.SpawningNow), else its agent, up by then: it drops the mark once
// its state's written, before its row's read again
func (m *model) agentFor(r *board.Row, repo, number string, args ...string) tea.Cmd {
	return m.agentTo(r, r.Task, repo, number, args...)
}

// agentTo: as agentFor, for that task of agent-pr's
func (m *model) agentTo(r *board.Row, task, repo, number string, args ...string) tea.Cmd {
	exited := m.run(nil, "agent-pr", append(args, task, repo, number)...)
	if exited == nil {
		return nil
	}
	prompt := "" // (--prompt: mine; else agent-pr's, its mark's: see spawnPrompt)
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

// spawnEndedMsg: agent-pr ended, for the spawn asked at at: its agent
// under way, or none coming
type spawnEndedMsg struct {
	key      string
	at       time.Time
	underWay bool
}

// spawnShown: how long a spawn shows at most (a failing one tells so)
const spawnShown = 5 * time.Minute

// spawnBelow: how long an agent up on a checkout of a row's (a child) is
// taken as still on its way to it: its worktree read before it was on its
// branch (detached, see agents.Spawn), local-work soon tells it there
const spawnBelow = 20 * time.Second

// spawning: whether r's agent is on its way, asked for here: until one's up
// on it, or on a checkout of it, there to stay (see spawnBelow)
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

// unspawnedWhy: why r's agent wasn't started, as told (see
// source.Unspawned): on its pull request's own row, no agent on it
func (m *model) unspawnedWhy(r *board.Row) string {
	if key := unspawnedKey(r); key != "" && r.Agent == "" {
		return m.unspawned[key]
	}
	return ""
}

// unspawnedKey: what r's agent not started is told by (see
// source.Unspawned): its pull request, or its Sentry issue (its key, its
// first colon a slash as in owner/repo); "": neither, or a checkout of one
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

// The egg in r's agent's place: on its way (see spawning), not started (see
// unspawnedWhy: red), or none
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

// agentOn: whether an agent's up on the row of key; on a checkout of it (a
// child)
func (m *model) agentOn(key string) (up, below bool) {
	for _, r := range m.rows {
		if r.Agent != "" {
			up = up || r.Key == key
			below = below || strings.HasPrefix(r.Key, key+":")
		}
	}
	return up, below
}

// browse: the browser window already showing page focused, else one
// opened at url (page, or a spot of it); off the loop: focusing asks
// awesome, it may take a moment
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

// yank: the row's page (as o opens it) copied, to share it
func (m *model) yank(r *board.Row) tea.Cmd {
	switch {
	case r.URL == "" && r.Unpushed:
		m.say("Not on GitHub yet: push it first")
		return nil
	case r.URL == "":
		m.say("No page to copy there")
		return nil
	}
	clip, url := m.clip, r.URL
	return func() tea.Msg {
		if err := clip(url); err != nil {
			return noteMsg{"Could not copy it: " + err.Error(), true}
		}
		return noteMsg{"Yanked " + url, false}
	}
}

// copyText: the clipboard given text (xclip stays behind, serving it)
func copyText(text string) error {
	cmd := exec.Command("xclip", "-selection", "clipboard", "-i")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

// noteMsg: a note to show (failed: told), from off the loop
type noteMsg struct {
	text   string
	failed bool
}

// spawn starts a command in a session of its own, its output nowhere; env:
// added to its environment. exited: how it ended, then closed
func spawn(env []string, name string, args ...string) (exited <-chan error, err error) {
	line := source.Command(name, args...) // (one of deck's own commands, else on $PATH)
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
	done := make(chan error, 1) // (nobody waiting: let go all the same)
	go func() { done <- cmd.Wait(); close(done) }()
	return done, nil
}

// refreshTrackers reruns trackers (each with its arguments, space
// separated): from GitHub, Sentry, Linear (local-work: from the disk). They
// rewrite their caches: the watcher reloads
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

// luaSafe: what focusPage puts in its Lua's strings: no quote, bracket,
// backslash, space nor control character (none can end a [==[ ]==] one)
var luaSafe = regexp.MustCompile(`^[A-Za-z0-9._~%:@+/-]*$`)

// focusPage jumps to a browser window already showing url (as
// awesome-client would): a pull request's, on any of its tabs, by its title; else the
// one opened on it, by its instance (chromium's --app windows)
func focusPage(url string) bool {
	lua, ok := focusLua(url)
	if !ok {
		return false
	}
	out, err := exec.Command("awesome-client", lua).Output()
	return err == nil && strings.Contains(string(out), "true")
}

// focusLua: the Lua focusPage has awesome run for url; false: none, url
// not safe to put in it (see luaSafe)
func focusLua(url string) (string, bool) {
	rest := strings.SplitN(strings.SplitN(strings.TrimPrefix(strings.TrimPrefix(url, "https://"), "http://"), "?", 2)[0], "#", 2)[0]
	host, path, _ := strings.Cut(rest, "/")
	path = "/" + path // (none: "/")
	instance := host + "_" + strings.ReplaceAll(path, "/", "_")
	pull, number := "", ""
	if m := pullPath.FindStringSubmatch(path); m != nil {
		pull, number = m[1], m[2]
	}
	// Spliced into Lua that awesome runs: a URL anyone wrote (a link in a
	// comment) could close its string and run code. Anything but these
	// characters: not focused (the page opens anew, see browse)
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

// watch calls reload with the sources whose dirs changed (dirs: by
// source; a burst of changes: once, as it settles, settleQuiet after the
// last, settleMost after the first at most: agents at work write on and on),
// and every so often all the same with those of every (agents whose
// process died, my main checkout's branch)
func watch(dirs map[string]string, every time.Duration, everySources []string, reload func(sources []string)) {
	w, err := fsnotify.NewWatcher()
	var events <-chan fsnotify.Event
	var errs <-chan error
	if err == nil {
		for dir := range dirs {
			// Made if missing (the agents' one, until an agent first starts
			// after login): else never watched, left to the clock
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

// passing: a tracker's file telling nothing of what it found: its locks,
// its calls' complaints as it runs (how it ended: .stale), a file written
// aside before it takes another's place
func passing(file string) bool {
	name := filepath.Base(file)
	return name == ".lock" || name == ".next" || name == ".error" || name == ".asked" || strings.HasSuffix(name, ".tmp")
}

// How long watch lets a burst of changes settle: since the last change,
// since the first at most
const (
	settleQuiet = 50 * time.Millisecond
	settleMost  = 250 * time.Millisecond
)

// watchSettings tells p once the settings file changed (written over, or
// renamed into place as editors do: its directory watched), as it settles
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

// watchTouched tells p what agents changed on GitHub, on Linear, as their
// hook tells it (see source.TouchedDir): a file a session, renamed into
// place (its dotted temporary left out)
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
			if err != nil { // (renamed away: its new name's event follows)
				continue
			}
			kind, ids, _ := strings.Cut(strings.TrimSpace(string(data)), "\t")
			p.Send(touchedMsg{session: name, kind: kind, tickets: strings.Fields(ids)})
		case <-w.Errors:
		}
	}
}

// touchedMsg: an agent's change (session: its), on GitHub, on Linear, a
// push (kind), the tickets it named
type touchedMsg struct {
	session, kind string
	tickets       []string
}

// gotTouched: the details of the rows an agent's change is about fetched
// again at once (its own: its agent's rows, their checkouts'; the
// tickets it named), not on their schedule; its rows' state as its
// trackers tell it, rerun by its hook (see deck agent claude-changed)
func (m *model) gotTouched(msg touchedMsg) tea.Cmd {
	for _, r := range m.rows {
		mine := r.Session == msg.session || r.Parent != nil && r.Parent.Session == msg.session
		named := r.Ticket != nil && slices.Contains(msg.tickets, r.Ticket.ID)
		if !mine && !named {
			continue
		}
		if d := m.details[detailKey(r)]; d != nil {
			d.stale()
		}
		if r.Ticket != nil && m.tickets[r.Ticket.ID] != nil {
			m.tickets[r.Ticket.ID].stale()
		}
	}
	return m.fetchDetails()
}

// watchBoard sends p new rows as they change, reading again only the
// sources that did (l: as loaded first)
func watchBoard(p *tea.Program, l *board.Loader) {
	dirs := map[string]string{source.AgentsDir(): "agents"}
	for _, t := range source.Trackers {
		dirs[source.StateDir(t.Script)] = t.Script
	}
	watch(dirs, 30*time.Second, []string{"agents", "main"}, func(sources []string) {
		rows, st := l.Load(append(sources, "main")...) // (its branch may have moved with them)
		p.Send(boardMsg{rows, st})
	})
}
