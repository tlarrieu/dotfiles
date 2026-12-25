package main

import (
	"encoding/json"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/github"
)

// Viewed: a pull request's files I'm done reading, as GitHub's Viewed boxes
// have them. w on the Code tab marks the file atop viewed, a line in its
// place, and moves on; on a viewed one: no more, in full. Mine at once,
// GitHub told behind: a failure is kept, and told again once its files are
// fetched again. One changed since I viewed it (DISMISSED) is shown in full
// again. Local work: none.

// prViewed: a pull request's files, viewed or not: GitHub's, and mine not
// yet on GitHub. id: the node id to mark them by.
type prViewed struct {
	id      string
	github  map[string]string
	want    map[string]bool
	syncing map[string]bool
}

type viewedMsg struct {
	key string
	v   github.Viewed
	err error
}

type viewSyncedMsg struct {
	key, path string
	on        bool
	err       error
}

// fetchViewed: GitHub's marks for r's files; nil: not a pull request.
func (m *model) fetchViewed(r *board.Row) tea.Cmd {
	pr := detailRow(r)
	if workDiff(r) || pr == nil || !prRow(pr) {
		return nil
	}
	sh, key := m.sh, detailKey(r)
	return func() tea.Msg {
		out, err := sh("github_viewed", pr.Repo, itoa(pr.Number))
		var v github.Viewed
		if err == nil {
			err = json.Unmarshal([]byte(out), &v)
		}
		return viewedMsg{key: key, v: v, err: err}
	}
}

func (m *model) viewedOf(key string) *prViewed {
	if m.viewed == nil {
		m.viewed = map[string]*prViewed{}
	}
	v := m.viewed[key]
	if v == nil {
		v = &prViewed{github: map[string]string{}, want: map[string]bool{}, syncing: map[string]bool{}}
		m.viewed[key] = v
	}
	return v
}

// gotViewed: GitHub's marks kept; mine not yet on GitHub told again.
func (m *model) gotViewed(msg viewedMsg) tea.Cmd {
	if msg.err != nil {
		return nil
	}
	v := m.viewedOf(msg.key)
	v.id, v.github = msg.v.ID, msg.v.Files
	if v.github == nil {
		v.github = map[string]string{}
	}
	var cmds []tea.Cmd
	for path := range v.want {
		cmds = append(cmds, m.syncViewed(msg.key, path))
	}
	return tea.Batch(cmds...)
}

// syncViewed: my mark on key's file at path told GitHub. Nothing while it's
// telling already, or its id isn't known yet.
func (m *model) syncViewed(key, path string) tea.Cmd {
	v := m.viewedOf(key)
	on, ok := v.want[path]
	if !ok || v.syncing[path] || v.id == "" {
		return nil
	}
	v.syncing[path] = true
	sh, id := m.sh, v.id
	return func() tea.Msg {
		state := "on"
		if !on {
			state = "off"
		}
		_, err := sh("github_mark_viewed", id, path, state)
		return viewSyncedMsg{key: key, path: path, on: on, err: err}
	}
}

// gotViewSynced: GitHub told: its mark kept, unless mine changed meanwhile
// (told again). Failing: mine kept, told again later.
func (m *model) gotViewSynced(msg viewSyncedMsg) tea.Cmd {
	v := m.viewedOf(msg.key)
	delete(v.syncing, msg.path)
	if msg.err != nil {
		return nil
	}
	v.github[msg.path] = map[bool]string{true: "VIEWED", false: "UNVIEWED"}[msg.on]
	if v.want[msg.path] == msg.on {
		delete(v.want, msg.path)
		return nil
	}
	return m.syncViewed(msg.key, msg.path)
}

// viewedState: whether key's file at path is viewed, mine first, then
// GitHub's; dismissed: changed since.
func (m *model) viewedState(key string) func(path string) (viewed, dismissed bool) {
	v := m.viewed[key]
	if v == nil {
		return nil
	}
	return func(path string) (bool, bool) {
		if on, ok := v.want[path]; ok {
			return on, false
		}
		s := v.github[path]
		return s == "VIEWED", s == "DISMISSED"
	}
}

// fileAtop: the file atop the pane's window as drawn last (its head pinned,
// else the first card from there). -1: none.
func (m *model) fileAtop() int {
	for i, f := range m.paneFiles {
		if m.fileOn != "" && m.fileOn == m.hunkTab() && m.scroll == m.fileScroll && f.path == m.fileWas {
			return i
		}
	}
	for i, f := range m.paneFiles {
		if f.bottom > m.scroll {
			return i
		}
	}
	return -1
}

func (m *model) toggleViewed(r *board.Row) tea.Cmd {
	pr := detailRow(r)
	if m.shownTab() != tabDiff || !m.detailShown() || workDiff(r) || pr == nil || !prRow(pr) {
		m.say("w marks a pull request's file viewed, on its Code tab")
		return nil
	}
	if m.focused() { // a file at a time, see focus.go
		return m.focusViewed(detailKey(r), r)
	}
	at := m.fileAtop()
	if at < 0 {
		return nil
	}
	key, path := detailKey(r), m.paneFiles[at].path
	v := m.viewedOf(key)
	viewed, _ := m.viewedState(key)(path)
	v.want[path] = !viewed
	m.search.openFile = "" // the search's opened: as it's marked
	m.fileJump = path
	if !viewed && at+1 < len(m.paneFiles) {
		m.fileJump = m.paneFiles[at+1].path
	}
	return m.syncViewed(key, path)
}

// landFile: the window on the file asked, atop, as the pane is drawn (not
// there: as it was). Its hunk asked is marked, atop under its head unless in
// sight from its top.
func (m *model) landFile(n, room int) bool {
	path, k := m.fileJump, m.fileHunk-1
	m.fileJump, m.fileHunk = "", 0
	for _, f := range m.paneFiles {
		if f.path != path {
			continue
		}
		m.scroll = max(min(f.top, n-room), 0)
		m.fileScroll, m.fileWas, m.fileOn = m.scroll, path, m.hunkTab()
		var in []int
		for _, h := range m.paneHunks {
			if h > f.top && h < f.bottom {
				in = append(in, h)
			}
		}
		if k >= 0 && k < len(in) {
			if in[k]-m.scroll >= room-1 {
				m.scroll = max(min(in[k]-hunkTop, n-room), 0)
				m.fileOn = ""
			}
			m.hunkScroll, m.hunkWas, m.hunkOn = m.scroll, in[k], m.hunkTab()
		}
		return true
	}
	return false
}
