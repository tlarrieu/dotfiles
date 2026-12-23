package main

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	lifecycle "deck/agents"
	"deck/settings"
	"deck/work"
)

// The worktrees' view (ç): an overlay over deck, a row a slot of the
// agents' worktrees (see deck help agent-worktree), the watched
// repositories' pools and their overflow: its state, its agent, its
// branch or commit, its size (du, measured behind: most of a second
// each). Esc (ç, q) closing it; j k (ctrl+n p) from row to row; enter: a
// shell there (its agent, if one runs there); r recreate, x remove (asked
// first), w the pool warmed up (its missing slots made, set up), m
// its idle ones moved to the default branch's last commit (see Freshen)
type poolView struct {
	rows    []poolRow
	sel     int
	loaded  bool
	sizes   map[string]int64 // by worktree (see poolSizeMsg)
	measure bool             // sizes asked once loaded
}

type poolRow struct {
	repo, root string
	lifecycle.SlotView
}

type (
	poolMsg     []poolRow // the slots as they are (see loadPool)
	poolSizeMsg struct {
		dir  string
		size int64
	}
	poolDoneMsg struct{ note, err string } // an action over: told, the slots read again (the view open)
)

// openPool: ç, the view opened, its slots read behind
func (m *model) openPool() tea.Cmd {
	m.pool = &poolView{sizes: map[string]int64{}, measure: true}
	return loadPool
}

// loadPool: the slots of every watched repository's clone (see Slots: a
// tenth of a second each)
func loadPool() tea.Msg {
	var rows poolMsg
	lifecycle.Sweep(0) // (a kept worktree since cleaned up: freed, idle)
	for _, repo := range settings.Load().GitHub.Repos {
		clone, err := work.Clone(context.Background(), repo)
		if err != nil {
			continue
		}
		for _, s := range lifecycle.Slots(clone) {
			rows = append(rows, poolRow{repo: repo, root: clone, SlotView: s})
		}
	}
	return rows
}

// poolSize: dir's size on disk, behind
func poolSize(dir string) tea.Cmd {
	return func() tea.Msg {
		// (the blocks taken: -b, the files' lengths, tells a third less on
		// 132k small files)
		out, err := exec.Command("du", "-s", "--block-size=1", dir).Output()
		if err != nil {
			return poolSizeMsg{dir, -1}
		}
		f := strings.Fields(string(out))
		n, _ := strconv.ParseInt(f[0], 10, 64)
		return poolSizeMsg{dir, n}
	}
}

// poolUpdate: the view's messages; an action over, told the view closed
// too (see poolDoing)
func (m *model) poolUpdate(msg tea.Msg) tea.Cmd {
	if msg, ok := msg.(poolDoneMsg); ok {
		m.poolDoing = ""
		if msg.err != "" {
			m.failed("%s", msg.err)
		} else {
			m.told("%s", msg.note)
		}
	}
	p := m.pool
	if p == nil {
		return nil
	}
	switch msg := msg.(type) {
	case poolMsg:
		p.rows, p.loaded = msg, true
		p.sel = min(p.sel, max(len(p.rows)-1, 0))
		if !p.measure {
			return nil
		}
		p.measure = false
		var cmds []tea.Cmd
		for _, r := range p.rows {
			if r.State != "missing" {
				cmds = append(cmds, poolSize(r.Worktree))
			}
		}
		return tea.Batch(cmds...)
	case poolSizeMsg:
		p.sizes[msg.dir] = msg.size
	case poolDoneMsg:
		p.measure = true
		return loadPool
	}
	return nil
}

// poolKey: a key on the view
func (m *model) poolKey(k string) tea.Cmd {
	p := m.pool
	switch k {
	case "esc", "ç", "q": // (an action running: carrying on, see poolDoing)
		m.pool = nil
		return nil
	case "j", "down", "ctrl+n":
		p.sel = min(p.sel+1, max(len(p.rows)-1, 0))
		return nil
	case "k", "up", "ctrl+p":
		p.sel = max(p.sel-1, 0)
		return nil
	}
	if p.sel >= len(p.rows) || m.poolDoing != "" {
		if m.poolDoing != "" && k != "enter" {
			m.say("%s: wait for it", m.poolDoing)
		}
		return nil
	}
	r := p.rows[p.sel]
	name := fmt.Sprintf("%s's slot %d", filepath.Base(r.root), r.N)
	free := r.State != "busy" && r.State != "stopped" // (kept: its agent gone)
	switch k {
	case "enter":
		if s := m.sessionIn(r.Worktree); s != "" {
			m.wanted, m.wantedAt = s, time.Now()
			return m.showWanted()
		} else if r.State != "missing" && dirExists(r.Worktree) {
			return m.neovim("kitty_at", r.Worktree)
		} else {
			m.say("No worktree there (r: make it)")
		}
	case "r":
		if !free {
			m.say("%s is an agent's: not recreated", name)
			return nil
		}
		do := func() tea.Cmd {
			m.poolDoing = "Recreating " + name
			return func() tea.Msg {
				if err := lifecycle.Recreate(r.root, r.N); err != nil {
					return poolDoneMsg{err: "Not recreated: " + err.Error()}
				}
				return poolDoneMsg{note: "Recreated " + name}
			}
		}
		if r.State == "missing" || r.State == "idle" {
			return do()
		}
		m.confirm = &confirm{title: headed("recreate worktree ", name), lines: []string{"Its worktree, " + r.State + ", removed and made again: what it holds is lost."},
			yes: "Recreate it", onYes: do}
	case "x":
		if !free || r.State == "missing" {
			m.say("%s%s", name, map[bool]string{true: ": nothing to remove", false: " is an agent's: not removed"}[r.State == "missing"])
			return nil
		}
		lines := []string{"Its worktree removed (" + r.State + "): the next spawn needing it, or w, makes it again."}
		if r.State != "idle" && r.State != "warming" {
			lines = append(lines, "What it holds is lost.")
		}
		m.confirm = &confirm{title: headed("remove worktree ", name), lines: lines,
			yes: "Remove it", onYes: func() tea.Cmd {
				m.poolDoing = "Removing " + name
				return func() tea.Msg {
					if err := lifecycle.Remove(r.root, r.N); err != nil {
						return poolDoneMsg{err: "Not removed: " + err.Error()}
					}
					return poolDoneMsg{note: "Removed " + name}
				}
			}}
	case "w":
		m.poolDoing = "Warming up " + filepath.Base(r.root) + "'s pool"
		return func() tea.Msg {
			var out strings.Builder
			if err := lifecycle.Warm(r.root, &out); err != nil {
				return poolDoneMsg{err: "Not warmed up: " + err.Error()}
			}
			made := strings.Count(out.String(), ": made")
			if failed := strings.Count(out.String(), "failed"); failed > 0 {
				return poolDoneMsg{err: fmt.Sprintf("%s's pool: %d made, %d of them not set up (see agent-setup.log in their git dir)", filepath.Base(r.root), made, failed)}
			}
			return poolDoneMsg{note: fmt.Sprintf("%s's pool warmed up: %s made", filepath.Base(r.root), plural(made, "worktree"))}
		}
	case "m":
		m.poolDoing = "Moving " + filepath.Base(r.root) + "'s idle worktrees to master"
		return func() tea.Msg {
			var out strings.Builder
			if err := lifecycle.Freshen(r.root, &out); err != nil {
				return poolDoneMsg{err: "Not moved: " + err.Error()}
			}
			if strings.Contains(out.String(), "under way") {
				return poolDoneMsg{note: filepath.Base(r.root) + "'s idle worktrees: being moved already"}
			}
			moved := strings.Count(out.String(), ": moved")
			if failed := strings.Count(out.String(), "failed"); failed > 0 {
				return poolDoneMsg{err: fmt.Sprintf("%s's pool: %s moved, %d not (finished by the next spawn)", filepath.Base(r.root), plural(moved, "worktree"), failed)}
			}
			return poolDoneMsg{note: fmt.Sprintf("%s's pool: %s moved to master", filepath.Base(r.root), plural(moved, "worktree"))}
		}
	}
	return nil
}

// sessionIn: the session of the agent working in dir ("": none)
func (m *model) sessionIn(dir string) string {
	for _, r := range m.rows {
		if r.Dir == dir && r.Session != "" {
			return r.Session
		}
	}
	return ""
}

// titleIn: what the agent working in dir is about (its row's title)
func (m *model) titleIn(dir string) string {
	for _, r := range m.rows {
		if r.Dir == dir && r.Session != "" {
			return r.Title
		}
	}
	return ""
}

// poolStates: each state's color (busy: accent; free: green; to look at:
// yellow; wrong: red)
var poolStates = map[string]lipgloss.Style{"busy": accent, "stopped": dim, "kept": yellow, "idle": green, "changed": yellow, "missing": red, "broken": red, "warming": blue, "interrupted": yellow}

// viewPool: the view's box, on the panel's background: its title, a
// header a repository, its rows, what runs or the keys
func (m *model) viewPool(width int) []string {
	p := m.pool
	inner := max(min(width-8, 110), 20)
	title := "Agent worktrees"
	lines := []string{"", strings.Repeat(" ", (inner-w(title))/2) + bold.Render(title), ""}
	if !p.loaded {
		lines = append(lines, dim.Render("  Reading the slots…"))
	}
	repo := ""
	for i, r := range p.rows {
		if r.repo != repo {
			if repo != "" {
				lines = append(lines, "")
			}
			repo = r.repo
			lines = append(lines, dim.Bold(true).Render(r.repo))
		}
		head := dim.Render(gHexagon + " ")
		if i == p.sel {
			head = accent.Render(gHexagonOn + " ")
		}
		where := r.Branch
		if where == "" {
			where = dim.Render(r.Commit)
		}
		size := ""
		if n, ok := p.sizes[r.Worktree]; ok && n >= 0 {
			size = fmt.Sprintf("%.1fG", float64(n)/(1<<30)) // (GiB, as du -h)
		}
		state := poolStates[r.State].Render(fmt.Sprintf("%-8s", r.State))
		line := head + fmt.Sprintf("%2d  ", r.N) + state + "  " + fmt.Sprintf("%5s", size) + "  " + cut(where, 40)
		if t := m.titleIn(r.Worktree); t != "" && t != r.Branch { // (a checkout's row: titled by its branch)
			line += "  " + dim.Render(cut(t, max(inner-w(line)-2, 1)))
		}
		line = cut(line, inner)
		if i == p.sel {
			line = shade(line, inner, cursorRow)
		}
		lines = append(lines, line)
	}
	foot := keyHints([][2]string{{"enter", "shell"}, {"r", "recreate"}, {"x", "remove"},
		{"w", "warm up the pool"}, {"m", "idle ones to master"}, {"esc", "close"}}, inner)
	if m.poolDoing != "" {
		foot = accent.Render(m.poolDoing + "…")
	}
	lines = append(lines, "", strings.Repeat(" ", max((inner-w(foot))/2, 0))+foot, "")
	for i, l := range lines {
		lines[i] = shade(pad(" "+l, inner+2), inner+2, prompt)
	}
	return lines
}

// overPool: the view drawn over frame, centered
func (m *model) overPool(frame string) string {
	box := m.viewPool(m.width)
	wide := lipgloss.Width(box[0])
	top := max((strings.Count(frame, "\n")+1-len(box))/2, 0)
	return overlay(frame, box, max((m.width-wide)/2, 0), top)
}
