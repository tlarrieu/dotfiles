package pullrequest

import (
	"deck/clean"
	"fmt"
	"regexp"
	"strings"
)

// LogLine: strong: what it's about, a spec file failing, shown as such.
type LogLine struct {
	Text   string
	Strong bool
}

var (
	logStamp     = regexp.MustCompile(`^\d{4}-\d\d-\d\dT[0-9:.]+Z ?`)
	ansiSeq      = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	rspecFailure = regexp.MustCompile(`^ {2}(\d+)\) (.+)$`)
	rspecCount   = regexp.MustCompile(`^\d+ examples?, \d+ failures?`)
	// A failed example, as RSpec tells to run it again: its file, then where
	// in it (line or ids).
	rspecExample = regexp.MustCompile(`^rspec '?(?:\./)?([^'\s\[:]+)(:\d+|\[[^\]]*\])?'?(?:\s+#.*)?$`)
)

const (
	logFailures = 5
	logCauses   = 2
	logLines    = 16
)

// LogExcerpt: why a job failed: RSpec's failed spec files, each with its
// cause and count; else the lines before each of GitHub's errors.
func LogExcerpt(raw string) []LogLine {
	var lines []string
	for _, l := range strings.Split(raw, "\n") {
		l = ansiSeq.ReplaceAllString(logStamp.ReplaceAllString(strings.TrimRight(l, "\r"), ""), "")
		lines = append(lines, clean.String(strings.ReplaceAll(l, "\t", "  "))) // what's left of other escapes too: the code tested prints it
	}
	out := rspecExcerpt(lines)
	if out == nil {
		out = errorsExcerpt(lines)
	}
	if len(out) > logLines {
		out = append(out[:logLines-1], LogLine{Text: "…"})
	}
	return out
}

func rspecExcerpt(lines []string) []LogLine {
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
	var out []LogLine
	for i, f := range files {
		if i == logFailures {
			out = append(out, LogLine{Text: fmt.Sprintf("… %d more spec files", len(files)-i)})
			break
		}
		name := f.file
		if f.count > 1 {
			name += fmt.Sprintf(" (%d failures)", f.count)
		}
		out = append(out, LogLine{Text: name, Strong: true})
		for _, w := range f.why {
			out = append(out, LogLine{Text: "  " + w})
		}
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(lines[i]); rspecCount.MatchString(t) {
			out = append(out, LogLine{Text: t})
			break
		}
	}
	return out
}

// failureCause: an RSpec failure's cause, a line or two: its error and
// message, or what it expected and got.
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

func failureFollows(lines []string, i int) bool {
	for j := i; j < len(lines) && j < i+3; j++ {
		if strings.HasPrefix(strings.TrimSpace(lines[j]), "Failure/Error") {
			return true
		}
	}
	return false
}

// errorsExcerpt: each ##[error] line, after a few lines its step printed,
// not its header.
func errorsExcerpt(lines []string) []LogLine {
	const before = 4
	var out []LogLine
	seen := map[string]bool{}
	add := func(l string) {
		if !seen[l] {
			seen[l] = true
			out = append(out, LogLine{Text: l})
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
			if strings.HasPrefix(t, "##[group]") || strings.HasPrefix(t, "##[endgroup]") {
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
