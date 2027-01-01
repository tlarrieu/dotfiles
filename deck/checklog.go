package main

import (
	"deck/pullrequest"
	"regexp"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
)

// The Overview tab: why a failing check failed, from its job's log (GitHub
// Actions only). Kept by job page: a job's log never changes, a re-run is
// another job.

// jobPage: its groups: repository, job id.
var jobPage = regexp.MustCompile(`^https://github\.com/([^/]+/[^/]+)/actions/runs/\d+/job/(\d+)`)

// logsMsg: failed: those not read, read again with the details.
type logsMsg struct {
	logs   map[string][]pullrequest.LogLine
	failed []string
}

const readingLog = "reading its log…"

// fetchLogs: nil when no failing check's log is left to read.
func (m *model) fetchLogs(key string) tea.Cmd {
	d := m.details[key]
	if d == nil || d.static {
		return nil
	}
	todo := map[string][2]string{} // page: repository, job
	for _, c := range d.Checks {
		p := jobPage.FindStringSubmatch(c.URL)
		if c.State != "FAILURE" || p == nil || m.jobLogs[c.URL] != nil || m.readingLogs[c.URL] {
			continue
		}
		todo[c.URL] = [2]string{p[1], p[2]}
		m.readingLogs[c.URL] = true
	}
	m.applyLogs()
	if len(todo) == 0 {
		return nil
	}
	sh := m.sh
	return func() tea.Msg {
		msg := logsMsg{logs: map[string][]pullrequest.LogLine{}}
		var mu sync.Mutex
		var wg sync.WaitGroup
		for page, job := range todo {
			wg.Add(1)
			go func() {
				defer wg.Done()
				out, err := sh("github_job_log", job[0], job[1])
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					msg.failed = append(msg.failed, page)
					return
				}
				msg.logs[page] = pullrequest.LogExcerpt(out)
			}()
		}
		wg.Wait()
		return msg
	}
}

func (m *model) gotLogs(msg logsMsg) {
	for page, lines := range msg.logs {
		delete(m.readingLogs, page)
		m.jobLogs[page] = append([]pullrequest.LogLine{}, lines...) // never nil: read
	}
	for _, page := range msg.failed {
		delete(m.readingLogs, page)
	}
	m.applyLogs()
}

// applyLogs: under their checks in all details; one being read says so.
func (m *model) applyLogs() {
	for _, d := range m.details {
		for i, c := range d.Checks {
			switch {
			case m.jobLogs[c.URL] != nil:
				d.Checks[i].Log = m.jobLogs[c.URL]
			case m.readingLogs[c.URL]:
				d.Checks[i].Log = []pullrequest.LogLine{{Text: readingLog}}
			}
		}
	}
}
