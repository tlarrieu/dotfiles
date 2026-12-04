package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// The Checks, Threads and Files tabs: a pull request's details, fetched
// from GitHub as the pane opens on it (github_pr_details, lib/github.sh),
// again once they're detailsFresh old, or on r

// What the detail tabs show beyond the row
type detail struct {
	Checks     []check
	Threads    []thread
	Files      []file
	FilesTotal int // all its changed files (Files: 100 at most)

	at     time.Time // fetched then
	err    string    // the last fetch's failure
	static bool      // the demo's: never fetched
}

type check struct {
	Name, State string // State: SUCCESS, FAILURE, PENDING, SKIPPED
	Took        time.Duration
	Running     bool // Took: how long it's been running
	Ignored     bool // left out of the CI's state (see github_ignored_checks)
	URL         string
	Log         []logLine // why it failed (see checklog.go)
}

type thread struct {
	Path     string
	Line     int
	Author   string
	Body     string
	Replies  int
	Resolved bool
	Outdated bool
	URL      string
}

type file struct {
	Path     string
	Add, Del int
	Change   string // ADDED, DELETED, RENAMED, MODIFIED…
}

// detailsFresh: how long fetched details hold, while shown
const detailsFresh = time.Minute

type detailMsg struct {
	key string
	d   *detail
	err string
}

// detailRow: the row whose pull request's details a row shows: its own, a
// child's parent's
func detailRow(r *board.Row) *board.Row {
	if r != nil && r.Child && r.Parent != nil {
		return r.Parent
	}
	return r
}

// detailKey: the pull request a row's details are of ("": none)
func detailKey(r *board.Row) string {
	r = detailRow(r)
	if r == nil || r.Number == 0 || r.Repo == "" {
		return ""
	}
	return fmt.Sprintf("pr:%s#%d", r.Repo, r.Number)
}

// fetchDetails: fetches the selected row's pull request's details, when the
// pane shows one of their tabs and they're missing or stale (nil otherwise)
func (m *model) fetchDetails() tea.Cmd {
	r := m.selected()
	if r != nil && r.Issue != nil { // a Sentry issue's, instead
		return m.fetchIssue(r)
	}
	if r != nil && r.Ticket != nil { // a Linear ticket's
		return m.fetchTicket(r)
	}
	key := detailKey(r)
	if !m.detailOpen || m.shownTab() == tabAgent || key == "" || m.fetching[key] {
		return nil
	}
	if d := m.details[key]; d != nil && (d.static || m.now.Sub(d.at) < detailsFresh && d.err == "") {
		return nil
	}
	if d := m.details[key]; d != nil && d.err != "" && m.now.Sub(d.at) < detailsFresh/4 {
		return nil // failed lately: not at every tick
	}
	m.fetching[key] = true
	pr := detailRow(r)
	sh, repo, number, now := m.sh, pr.Repo, strconv.Itoa(pr.Number), m.now
	return func() tea.Msg {
		out, err := sh("github_pr_details", repo, number)
		if err != nil {
			return detailMsg{key: key, err: "Could not fetch it from GitHub: " + firstLine(or(out, err.Error()))}
		}
		d, err := parseDetails([]byte(out), now)
		if err != nil {
			return detailMsg{key: key, err: "GitHub's answer made no sense: " + err.Error()}
		}
		return detailMsg{key: key, d: d}
	}
}

func (m *model) gotDetails(msg detailMsg) {
	delete(m.fetching, msg.key)
	if msg.err != "" {
		d := m.details[msg.key]
		if d == nil {
			d = &detail{}
			m.details[msg.key] = d
		}
		d.err, d.at = msg.err, m.now
		return
	}
	msg.d.at = m.now
	m.details[msg.key] = msg.d
}

// staleDetails: the details fetched go stale (r): fetched again when shown
func (m *model) staleDetails() {
	for _, d := range m.details {
		if !d.static {
			d.at = time.Time{}
		}
	}
	for _, ev := range m.issues {
		if !ev.static {
			ev.at = time.Time{}
		}
	}
	for _, d := range m.tickets { // stale, still shown while fetched again
		if !d.static && !d.at.IsZero() {
			d.at = m.now.Add(-ticketFresh)
		}
	}
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return l
}

// parseDetails reads github_pr_details's JSON
func parseDetails(data []byte, now time.Time) (*detail, error) {
	var raw struct {
		Checks []struct {
			Name, URL, State string
			Started          *time.Time
			Completed        *time.Time
			Ignored          bool
		}
		Threads []struct {
			Path, Author, Body, URL string
			Line                    int
			Resolved, Outdated      bool
			Replies                 int
		}
		Files []struct {
			Path                 string
			Additions, Deletions int
			Change               string
		}
		FilesTotal int `json:"files_total"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	d := &detail{FilesTotal: raw.FilesTotal}
	for _, c := range raw.Checks {
		ch := check{Name: c.Name, State: c.State, Ignored: c.Ignored, URL: c.URL}
		switch {
		case c.Started != nil && c.Completed != nil:
			ch.Took = max(c.Completed.Sub(*c.Started), 0)
		case c.Started != nil && c.State == "PENDING":
			ch.Took, ch.Running = max(now.Sub(*c.Started), 0), true
		}
		d.Checks = append(d.Checks, ch)
	}
	for _, t := range raw.Threads {
		d.Threads = append(d.Threads, thread{Path: t.Path, Line: t.Line, Author: t.Author, Body: t.Body,
			Replies: max(t.Replies, 0), Resolved: t.Resolved, Outdated: t.Outdated, URL: t.URL})
	}
	for _, f := range raw.Files {
		d.Files = append(d.Files, file{Path: f.Path, Add: f.Additions, Del: f.Deletions, Change: f.Change})
	}
	return d, nil
}
