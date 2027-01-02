package main

import (
	"cmp"
	"deck/board"
	"deck/files"
	"deck/glyphs"
	"deck/settings"
	"deck/theme"
	"deck/ui"
	"deck/work"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// ctrl+b: an agent in a project's own checkout, on its default branch

type startProject struct{ name, dir string }

// startProjects: those of agents.projects with a path, in order
func startProjects() []startProject {
	home, _ := os.UserHomeDir()
	var out []startProject
	for _, p := range settings.Load().Agents.Projects {
		dir := p.Path
		if rest, ok := strings.CutPrefix(dir, "~/"); ok {
			dir = filepath.Join(home, rest)
		}
		if dir != "" {
			dir = filepath.Clean(dir)
			name := p.Name
			if name == "" {
				name = filepath.Base(dir)
			}
			if real, err := filepath.EvalSymlinks(dir); err == nil { // as its agent's row has it
				dir = real
			}
			out = append(out, startProject{name, dir})
		}
	}
	return out
}

// projectReadyMsg: at: its checkout, left as it was with changes on another
// branch: to start there or not, asked
type projectReadyMsg struct {
	p            startProject
	a            *ask
	text, behind string
	at           *work.Checkout
	err          error
}

func (m *model) pickProject() tea.Cmd {
	projects := startProjects()
	if len(projects) == 0 {
		m.say("No project to start an agent in: give those in agents.projects a path (ctrl+,: settings)")
		return nil
	}
	var items []ui.PickItem
	of := map[string]startProject{}
	wide := 0 // the names', their notes in line
	for _, p := range projects {
		wide = max(wide, ui.Width(p.name))
	}
	for _, p := range projects {
		it := ui.PickItem{Label: ui.Pad(p.name, wide), Value: p.dir, Glyph: theme.Dim.Render(glyphs.Local + " "), Note: gAgentSpawning + " new"}
		if !files.DirExists(p.dir) {
			it.Off, it.Note = true, "no such directory: "+p.dir
		} else if m.agentIn(p.dir) != nil || m.coming[p.dir] != nil {
			it.Note = gAgents + " jump"
		}
		of[p.dir] = p
		items = append(items, it)
	}
	m.picker = newPicker(nil, headed("agent in ", "a project"), items, false, func(chosen []ui.PickItem) tea.Cmd {
		p := of[chosen[0].Value]
		if r := m.agentIn(p.dir); r != nil { // two would share its files
			return m.wantAgent(r.Session)
		} else if m.coming[p.dir] != nil {
			m.toComing(p.dir)
			return nil
		}
		return m.askIn(p)
	}).FixedChoices()
	return nil
}

// fetchWait: how long an agent waits for origin once its prompt is sent
const fetchWait = 10 * time.Second

// askIn: the prompt at once, its checkout looked at (a second, in a large
// repository) and origin fetched meanwhile. Its default branch is checked out
// as the prompt is sent, not before: esc leaves the checkout as it was
func (m *model) askIn(p startProject) tea.Cmd {
	type looked struct {
		at  work.Checkout
		err error
	}
	sh, checkout, fetched := m.sh, make(chan looked, 1), make(chan error, 1)
	stays := func(at work.Checkout) bool { return at.Branch != at.Default && at.Changed > 0 }
	var a *ask
	open := m.openAgentAsk("agent in ", p.name, p.dir, func(text string) tea.Cmd {
		m.comes(p, text)
		return func() tea.Msg {
			msg := projectReadyMsg{p: p, a: a, text: text}
			l := <-checkout
			switch {
			case l.err != nil:
				msg.err = l.err
				return msg
			case l.at.Default == "":
				return msg
			case stays(l.at):
				msg.at = &l.at
				return msg
			}
			var late error
			if l.at.Origin {
				select {
				case late = <-fetched:
				case <-time.After(fetchWait):
					late = errors.New("origin is slow to answer")
				}
			}
			msg.behind, msg.err = sh("work_to_default", p.dir)
			if late != nil && msg.behind == "" {
				msg.behind = firstLine(late.Error())
			}
			return msg
		}
	})
	a = m.ask
	return tea.Batch(open, func() tea.Msg {
		var l looked
		out, err := sh("work_checkout", p.dir)
		if l.err = err; err == nil {
			l.err = json.Unmarshal([]byte(out), &l.at)
		}
		checkout <- l
		if l.err != nil || l.at.Default == "" || !l.at.Origin || stays(l.at) {
			return nil
		}
		unlock := lockClone(p.dir)
		defer unlock()
		_, err = sh("git_fresh_default", p.dir)
		fetched <- err
		return nil
	})
}

func (m *model) gotProjectReady(msg projectReadyMsg) tea.Cmd {
	p := msg.p
	dropped := func() {
		m.notComing(p.dir)
		m.keepLeft(msg.a)
	}
	switch at := msg.at; {
	case msg.err != nil:
		dropped()
		m.failed("%s: agent not started: %s (ctrl+b: back to its prompt)", p.name, firstLine(msg.err.Error()))
		return nil
	case at != nil && m.dialogUp():
		dropped()
		m.failed("%s: agent not started: uncommitted changes on %s (ctrl+b: back to its prompt)", p.name, cmp.Or(at.Branch, "a detached HEAD"))
		return nil
	case at != nil:
		m.confirm = &confirm{title: headed("agent in ", p.name), yes: "Start it there",
			lines: []string{fmt.Sprintf("It's on %s, not %s, with uncommitted changes (%s): not switched.", cmp.Or(at.Branch, "a detached HEAD"), at.Default, ui.Plural(at.Changed, "file"))},
			onYes: func() tea.Cmd { return m.spawnIn(p, msg.text) }, onNo: dropped}
		return nil
	}
	if msg.behind != "" {
		m.warn("%s: not updated from origin: %s", p.name, msg.behind)
	}
	return m.spawnIn(p, msg.text)
}

func (m *model) spawnIn(p startProject, prompt string) tea.Cmd {
	exited := m.run([]string{"AGENT_DIR=" + p.dir, "AGENT_IN_PLACE=yes"}, "agent-spawn", prompt)
	if exited == nil {
		m.notComing(p.dir)
		return nil
	}
	return func() tea.Msg { return projectSpawnedMsg{p.dir, <-exited} }
}

type projectSpawnedMsg struct {
	dir string
	err error
}

// gotProjectSpawned: a failure is told by agent-spawn itself
func (m *model) gotProjectSpawned(msg projectSpawnedMsg) {
	if c := m.coming[msg.dir]; msg.err != nil {
		m.notComing(msg.dir)
	} else if c != nil {
		c.until = m.now.Add(showWait)
	}
}

// coming: an agent on its way, on a row of its own until it's listed
type coming struct {
	row   *board.Row
	until time.Time // zero: still starting
}

const comingKey = "coming:"

// comes: its row at once, selected
func (m *model) comes(p startProject, prompt string) {
	name := filepath.Base(p.dir)
	if s := m.shortNames[name]; s != "" {
		name = s
	}
	r := &board.Row{Key: comingKey + p.dir, Group: board.Mine, Stage: board.StAgent, Project: name, Title: firstLine(prompt), Since: m.now}
	board.Tag(r, ":agent", name)
	if m.coming == nil {
		m.coming = map[string]*coming{}
	}
	m.coming[p.dir] = &coming{row: r}
	m.rows = m.withComing(m.rows)
	m.toComing(p.dir)
	m.spawnFor(r, prompt)
}

func (m *model) toComing(dir string) {
	r := m.coming[dir].row
	m.mode = stagesMode
	m.refilter()
	m.unfilterFor(r)
	if at := m.visibleAt(r.Key); at >= 0 {
		m.move(at)
	}
}

func (m *model) notComing(dir string) {
	c := m.coming[dir]
	if c == nil {
		return
	}
	m.forgetComing(dir)
	m.rows = slices.DeleteFunc(slices.Clone(m.rows), func(r *board.Row) bool { return r.Key == c.row.Key })
	m.relist()
}

func (m *model) forgetComing(dir string) {
	key := comingKey + dir
	delete(m.coming, dir)
	delete(m.spawns, key)
	delete(m.spawnsBelow, key)
	delete(m.spawnPrompts, key)
}

// dropComing: each second: those started but never listed
func (m *model) dropComing() {
	for dir, c := range m.coming {
		if !c.until.IsZero() && m.now.After(c.until) {
			m.notComing(dir)
		}
	}
}

// withComing: rows, and those on their way: above the work needing nothing,
// where they'll be once listed
func (m *model) withComing(rows []*board.Row) []*board.Row {
	for dir, c := range m.coming {
		if slices.ContainsFunc(rows, func(r *board.Row) bool { return r.Dir == dir && r.Session != "" }) {
			m.forgetComing(dir)
			continue
		}
		at := slices.IndexFunc(rows, func(r *board.Row) bool {
			return r.Group > board.Mine || r.Group == board.Mine && !r.Child && !r.Pinned && !r.NeedsMe
		})
		if at < 0 {
			at = len(rows)
		}
		rows = slices.Insert(slices.Clone(rows), at, c.row)
	}
	return rows
}

// cameOf: the row r's agent, on its way, is listed on since; nil: it isn't
func (m *model) cameOf(r *board.Row) *board.Row {
	dir, ok := strings.CutPrefix(r.Key, comingKey)
	if !ok || m.coming[dir] != nil {
		return nil
	}
	return m.agentIn(dir)
}
