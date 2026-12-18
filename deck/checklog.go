package main

import (
	"fmt"
	"regexp"
	"strings"
	"sync"

	tea "github.com/charmbracelet/bubbletea"

	"deck/clean"
)

// The Overview tab: why a failing check failed, under it, from its job's log
// (GitHub Actions' only: other apps' checks have none to read). Read once
// the checks show, those of the failing ones only, all at once; kept, by
// the job's page (a job's log never changes: a re-run is another job)

// jobPage: a GitHub Actions job's page: its repository, its job's id
var jobPage = regexp.MustCompile(`^https://github\.com/([^/]+/[^/]+)/actions/runs/\d+/job/(\d+)`)

// logsMsg: the logs read, excerpted (see logExcerpt), by job page; failed:
// those that couldn't be (read again with the details)
type logsMsg struct {
	logs   map[string][]logLine
	failed []string
}

// readingLog: under a failing check, while its log is read
const readingLog = "reading its log…"

// fetchLogs: reads the logs of the failing checks in key's details not
// read yet (nil: none to read)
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
		msg := logsMsg{logs: map[string][]logLine{}}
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
				msg.logs[page] = logExcerpt(out)
			}()
		}
		wg.Wait()
		return msg
	}
}

func (m *model) gotLogs(msg logsMsg) {
	for page, lines := range msg.logs {
		delete(m.readingLogs, page)
		m.jobLogs[page] = append([]logLine{}, lines...) // never nil: read
	}
	for _, page := range msg.failed {
		delete(m.readingLogs, page)
	}
	m.applyLogs()
}

// applyLogs: the logs read, under their checks, in all details (being
// read: so told)
func (m *model) applyLogs() {
	for _, d := range m.details {
		for i, c := range d.Checks {
			switch {
			case m.jobLogs[c.URL] != nil:
				d.Checks[i].Log = m.jobLogs[c.URL]
			case m.readingLogs[c.URL]:
				d.Checks[i].Log = []logLine{{Text: readingLog}}
			}
		}
	}
}

// logLine: a line of a log's excerpt; strong: what it's about (a spec
// file failing), shown as such
type logLine struct {
	Text   string
	Strong bool
}

var (
	logStamp     = regexp.MustCompile(`^\d{4}-\d\d-\d\dT[0-9:.]+Z ?`)
	ansiSeq      = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	rspecFailure = regexp.MustCompile(`^ {2}(\d+)\) (.+)$`)
	rspecCount   = regexp.MustCompile(`^\d+ examples?, \d+ failures?`)
	// A failed example, as RSpec tells how to run it again: its file, then
	// where in it (its line, or its ids)
	rspecExample = regexp.MustCompile(`^rspec '?(?:\./)?([^'\s\[:]+)(:\d+|\[[^\]]*\])?'?(?:\s+#.*)?$`)
)

// Excerpts' bounds: the spec files told, the causes under each, the lines
// of all
const (
	logFailures = 5
	logCauses   = 2
	logLines    = 16
)

// logExcerpt: why a job failed, from its log: RSpec's, its failed spec
// files (where a failure lies: a squad's? flaky?), each one's cause under
// it, its count; else, the lines before each of GitHub's errors, and them
func logExcerpt(raw string) []logLine {
	var lines []string
	for _, l := range strings.Split(raw, "\n") {
		l = ansiSeq.ReplaceAllString(logStamp.ReplaceAllString(strings.TrimRight(l, "\r"), ""), "")
		lines = append(lines, clean.String(strings.ReplaceAll(l, "\t", "  "))) // (what's left of other escapes too: the code tested prints it)
	}
	out := rspecExcerpt(lines)
	if out == nil {
		out = errorsExcerpt(lines)
	}
	if len(out) > logLines {
		out = append(out[:logLines-1], logLine{Text: "…"})
	}
	return out
}

func rspecExcerpt(lines []string) []logLine {
	type failed struct {
		file  string
		why   []string
		count int
	}
	var files []*failed // as they first fail
	byFile := map[string]*failed{}
	seen := map[string]bool{} // examples told: a retry's, a worker's, again
	var whys [][]string       // the current run's failures' causes, by number
	for i := 0; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if t == "Failures:" {
			whys = nil
		}
		if h := rspecFailure.FindStringSubmatch(lines[i]); h != nil && failureFollows(lines, i+1) {
			whys = append(whys, failureCause(lines, i+1))
			continue
		}
		if t != "Failed examples:" {
			continue
		}
		// Its failed examples, in the order of its failures: each one's
		// file, its cause
		k := 0
		for i++; i < len(lines); i++ {
			e := rspecExample.FindStringSubmatch(strings.TrimSpace(lines[i]))
			if e == nil {
				if strings.TrimSpace(lines[i]) == "" && k == 0 {
					continue
				}
				break
			}
			var why []string
			if k < len(whys) {
				why = whys[k]
			}
			k++
			if seen[e[1]+e[2]] {
				continue
			}
			seen[e[1]+e[2]] = true
			f := byFile[e[1]]
			if f == nil {
				f = &failed{file: e[1]}
				byFile[e[1]] = f
				files = append(files, f)
			}
			f.count++
			if len(why) > 0 && (len(f.why) == 0 || f.why[0] != why[0]) && len(f.why) < 2*logCauses {
				f.why = append(f.why, why...)
			}
		}
		i--
	}
	if len(files) == 0 {
		return nil
	}
	var out []logLine
	for i, f := range files {
		if i == logFailures {
			out = append(out, logLine{Text: fmt.Sprintf("… %d more spec files", len(files)-i)})
			break
		}
		name := f.file
		if f.count > 1 {
			name += fmt.Sprintf(" (%d failures)", f.count)
		}
		out = append(out, logLine{Text: name, Strong: true})
		for _, w := range f.why {
			out = append(out, logLine{Text: "  " + w})
		}
	}
	for i := len(lines) - 1; i >= 0; i-- { // the run's count: its last
		if t := strings.TrimSpace(lines[i]); rspecCount.MatchString(t) {
			out = append(out, logLine{Text: t})
			break
		}
	}
	return out
}

// failureCause: an RSpec failure's cause, from its block's lines from i: its
// error and message ("RuntimeError: Command failed…"), or what it expected
// and got, a line or two
func failureCause(lines []string, i int) []string {
	var parts []string
	for j := i; j < len(lines) && len(parts) < 3; j++ {
		l, t := lines[j], strings.TrimSpace(lines[j])
		if t != "" && !strings.HasPrefix(l, "     ") { // past its block
			break
		}
		switch {
		case t == "", strings.HasPrefix(t, "Failure/Error"), strings.HasPrefix(t, "Shared Example Group:"):
		case strings.HasPrefix(t, "# "): // its backtrace: past its cause
			j = len(lines)
		default:
			parts = append(parts, t)
		}
	}
	// "RuntimeError:" then its message: a line
	var out []string
	for k := 0; k < len(parts); k++ {
		if strings.HasSuffix(parts[k], ":") && k+1 < len(parts) && !strings.Contains(parts[k], " ") {
			out = append(out, parts[k]+" "+parts[k+1])
			k++
			continue
		}
		out = append(out, parts[k])
	}
	if len(out) > logCauses {
		out = out[:logCauses]
	}
	return out
}

// failureFollows: whether RSpec's failure (its Failure/Error) is told in
// the lines from i
func failureFollows(lines []string, i int) bool {
	for j := i; j < len(lines) && j < i+3; j++ {
		if strings.HasPrefix(strings.TrimSpace(lines[j]), "Failure/Error") {
			return true
		}
	}
	return false
}

// errorsExcerpt: each of GitHub's errors (##[error]), after the lines
// its step printed before it, a few (not its header: its script, its env)
func errorsExcerpt(lines []string) []logLine {
	const before = 4
	var out []logLine
	seen := map[string]bool{}
	add := func(l string) {
		if !seen[l] {
			seen[l] = true
			out = append(out, logLine{Text: l})
		}
	}
	for i, l := range lines {
		msg, ok := strings.CutPrefix(l, "##[error]")
		if !ok {
			continue
		}
		var context []string
		for j := i - 1; j >= 0 && len(context) < before; j-- {
			t := strings.TrimSpace(lines[j])
			if strings.HasPrefix(t, "##[group]") || strings.HasPrefix(t, "##[endgroup]") { // its step's start (its script, its env: no output)
				break
			}
			if t == "" || strings.HasPrefix(t, "##[") {
				continue
			}
			context = append([]string{t}, context...)
		}
		for _, c := range context {
			add(c)
		}
		add(msg)
	}
	return out
}
