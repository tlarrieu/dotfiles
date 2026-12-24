package main

import (
	"encoding/json"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/github"
)

// Viewed: a pull request's files I'm done reading, as GitHub's Viewed
// boxes have them (github_viewed, fetched with its diff: see fetchDiff).
// w on its Code tab: the file atop the window (its head pinned, else the
// first card from there) marked viewed, a line in its place (gViewed), the
// window on to the next file; again on a viewed one: no more, in full.
// Mine at once, GitHub told behind (github_mark_viewed), a failure kept
// mine still, told again once its files are fetched again (as they are
// past diffFresh). One changed since I viewed it (GitHub's DISMISSED): in
// full again, said so. Local work: none

// prViewed: a pull request's files, viewed or not: GitHub's (id: the
// pull request's node id, to mark them by), mine not on GitHub yet (want,
// their syncs under way: syncing)
type prViewed struct {
	id      string
	github  map[string]string
	want    map[string]bool
	syncing map[string]bool
}

// viewedMsg: a pull request's files, as GitHub has them marked
type viewedMsg struct {
	key string
	v   github.Viewed
	err error
}

// viewSyncedMsg: a file's mark told GitHub (on: viewed), or failing to
type viewSyncedMsg struct {
	key, path string
	on        bool
	err       error
}

// fetchViewed: r's pull request's files, as GitHub has them marked (nil:
// not a pull request)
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

// viewedOf: key's (made when missing)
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

// gotViewed: GitHub's marks kept; mine not on GitHub yet told it again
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

// syncViewed: my mark on key's file at path told GitHub (none to tell,
// telling it already, its id not known yet: nothing)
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

// gotViewSynced: GitHub told: its mark kept as mine (mine changed
// meanwhile: told again); failing, mine kept, told again later (see
// gotViewed)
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

// viewedState: whether key's file at path is viewed (mine first, then
// GitHub's), changed since it was (dismissed)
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

// fileAtop: the file atop the pane's window, as drawn last (its head
// pinned, else the first card from there; w went on to one, nothing
// scrolled since, nor gg G: that one, the window at the end maybe; -1:
// none)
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

// toggleViewed: w, the file atop r's Code tab viewed (the window on to
// the next one), or no more (the window on it, in full)
func (m *model) toggleViewed(r *board.Row) tea.Cmd {
	pr := detailRow(r)
	if m.shownTab() != tabDiff || !m.detailShown() || workDiff(r) || pr == nil || !prRow(pr) {
		m.say("w marks a pull request's file viewed, on its Code tab")
		return nil
	}
	if m.focused() { // (a file at a time, see focus.go)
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
	m.search.openFile = "" // (the search's opened: as it's marked)
	m.fileJump = path
	if !viewed && at+1 < len(m.paneFiles) {
		m.fileJump = m.paneFiles[at+1].path
	}
	return m.syncViewed(key, path)
}

// landFile: the window on the file asked (see toggleViewed), atop, as
// the pane is drawn (not there: as it was); its hunk asked (fileHunk, see
// focusSwitch) marked, atop under its head unless in sight from its top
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
