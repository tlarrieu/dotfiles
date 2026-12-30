package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/settings"
	"deck/work"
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
			out = append(out, startProject{name, dir})
		}
	}
	return out
}

type (
	projectAtMsg struct {
		p  startProject
		at work.Checkout
	}
	projectReadyMsg struct {
		p            startProject
		a            *ask
		text, behind string
		err          error
	}
)

func (m *model) pickProject() tea.Cmd {
	projects := startProjects()
	if len(projects) == 0 {
		m.say("No project to start an agent in: give those in agents.projects a path (ctrl+,: settings)")
		return nil
	}
	var items []pickItem
	of := map[string]startProject{}
	wide := 0 // the names', their notes in line
	for _, p := range projects {
		wide = max(wide, w(p.name))
	}
	for _, p := range projects {
		it := pickItem{label: pad(p.name, wide), value: p.dir, glyph: dim.Render(gLocal + " "), note: gAgentSpawning + " new"}
		if !dirExists(p.dir) {
			it.off, it.note = true, "no such directory: "+p.dir
		} else if m.agentIn(p.dir) != nil {
			it.note = gAgents + " jump"
		}
		of[p.dir] = p
		items = append(items, it)
	}
	m.picker = newPicker(nil, headed("agent in ", "a project"), items, false, func(chosen []pickItem) tea.Cmd {
		p, sh := of[chosen[0].value], m.sh
		if r := m.agentIn(p.dir); r != nil { // two would share its files
			return m.wantAgent(r.Session)
		}
		return func() tea.Msg {
			msg := projectAtMsg{p: p}
			out, err := sh("work_checkout", p.dir)
			if err == nil {
				err = json.Unmarshal([]byte(out), &msg.at)
			}
			if err != nil {
				return noteMsg{p.name + ": " + err.Error(), true}
			}
			return msg
		}
	}).fixedChoices()
	return nil
}

func (m *model) gotProjectAt(msg projectAtMsg) tea.Cmd {
	if m.dialogOpen("The prompt") {
		return nil
	}
	p, at := msg.p, msg.at
	if at.Default == "" || at.Branch == at.Default || at.Changed == 0 {
		return m.askIn(p, at.Default != "", at.Origin)
	}
	on := at.Branch
	if on == "" {
		on = "a detached HEAD"
	}
	m.confirm = &confirm{title: headed("agent in ", p.name), yes: "Start it there",
		lines: []string{fmt.Sprintf("It's on %s, not %s, with uncommitted changes (%s): not switched.", on, at.Default, plural(at.Changed, "file"))},
		onYes: func() tea.Cmd { return m.askIn(p, false, false) }}
	return nil
}

// fetchWait: how long an agent waits for origin once its prompt is sent
const fetchWait = 10 * time.Second

// askIn: toDefault: its default branch checked out as the prompt is sent, not
// before: esc leaves the checkout as it was. fetch: origin's fetched meanwhile
func (m *model) askIn(p startProject, toDefault, fetch bool) tea.Cmd {
	sh, fetched := m.sh, make(chan error, 1)
	var a *ask
	open := m.openAgentAsk("agent in ", p.name, p.dir, func(text string) tea.Cmd {
		return func() tea.Msg {
			msg := projectReadyMsg{p: p, a: a, text: text}
			if !toDefault {
				return msg
			}
			var late error
			if fetch {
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
	if !toDefault || !fetch {
		return open
	}
	return tea.Batch(open, func() tea.Msg {
		unlock := lockClone(p.dir)
		defer unlock()
		_, err := sh("git_fresh_default", p.dir)
		fetched <- err
		return nil
	})
}

func (m *model) gotProjectReady(msg projectReadyMsg) {
	if msg.err != nil {
		m.keepLeft(msg.a)
		m.failed("%s: agent not started: %s (ctrl+b: back to its prompt)", msg.p.name, firstLine(msg.err.Error()))
		return
	}
	if msg.behind != "" {
		m.warn("%s: not updated from origin: %s", msg.p.name, msg.behind)
	}
	m.run([]string{"AGENT_DIR=" + msg.p.dir, "AGENT_IN_PLACE=yes"}, "agent-spawn", msg.text)
}
