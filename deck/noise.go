package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/settings"
	"deck/source"
)

// Noise: the files of a pull request I don't read (github.noise, by
// repository: patterns, as .gitattributes has them), last in its Code
// tab, faded, but those with a thread on them (see diffTabStops); h:
// hidden altogether, shown again on the next press, remembered by pull
// request (see noiseHiddenFile). A repository's patterns seeded once,
// the first time one of its pull requests' diffs is fetched, from its
// .gitattributes linguist-generated ones (see github_noise): the setting
// alone after that, to edit. Local work's diffs: all of it, as it is

// noiseMsg: repo's patterns, as the setting has them (seeded meanwhile,
// maybe); err: they could not be told (GitHub failed: asked again past
// errRetry, a diff of its fetched)
type noiseMsg struct {
	repo     string
	patterns []string
	err      error
}

// seedNoise: repo's patterns asked for, unless known (or asked already)
func (m *model) seedNoise(repo string) tea.Cmd {
	if _, ok := m.noise[repo]; ok || repo == "" {
		return nil
	}
	if at, ok := m.seeding[repo]; ok && (at.IsZero() || m.now.Sub(at) < errRetry) { // (asked; failed: again past errRetry)
		return nil
	}
	if m.seeding == nil {
		m.seeding = map[string]time.Time{}
	}
	m.seeding[repo] = time.Time{}
	sh := m.sh
	return func() tea.Msg {
		out, err := sh("github_noise", repo)
		var patterns []string
		if err == nil {
			err = json.Unmarshal([]byte(out), &patterns)
		}
		return noiseMsg{repo: repo, patterns: patterns, err: err}
	}
}

func (m *model) gotNoise(msg noiseMsg) {
	if msg.err != nil {
		m.seeding[msg.repo] = m.now
		return
	}
	delete(m.seeding, msg.repo)
	if m.noise == nil {
		m.noise = map[string][]string{}
	}
	m.noise[msg.repo] = msg.patterns
	m.ownSettings = time.Now() // (written, maybe: deck's own, see settingsMsg)
}

// githubNoise: github_noise repo: repo's patterns, as a JSON list; none
// set: seeded first, from its .gitattributes (gitattributes: reads it)
func githubNoise(repo string, gitattributes func() (string, error)) (string, error) {
	if p, ok := settings.Load().GitHub.Noise[repo]; ok {
		return marshal(nonNil(p), nil)
	}
	text, err := gitattributes()
	if err != nil {
		return "", err
	}
	p := nonNil(linguistGenerated(text))
	data, _ := json.Marshal(p)
	if err := settings.SetKeys([]string{"github", "noise", repo}, data); err != nil {
		return "", err
	}
	return string(data), nil
}

func nonNil(p []string) []string {
	if p == nil {
		return []string{}
	}
	return p
}

// linguistGenerated: the patterns a .gitattributes marks
// linguist-generated (set, or true; unset, false: not)
func linguistGenerated(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		if len(f) < 2 || strings.HasPrefix(f[0], "#") || strings.HasPrefix(f[0], "\"") {
			continue
		}
		for _, a := range f[1:] {
			if a == "linguist-generated" || a == "linguist-generated=true" {
				out = append(out, f[0])
				break
			}
		}
	}
	return out
}

// noiseMatcher: whether a path is one of patterns' (see globRegexp)
func noiseMatcher(patterns []string) func(path string) bool {
	var res []*regexp.Regexp
	for _, p := range patterns {
		if re, err := regexp.Compile(globRegexp(p)); err == nil {
			res = append(res, re)
		}
	}
	if len(res) == 0 {
		return nil
	}
	return func(path string) bool {
		for _, re := range res {
			if re.MatchString(path) {
				return true
			}
		}
		return false
	}
}

// globRegexp: a .gitattributes pattern as a regular expression, whole
// paths matched: with no slash (but a trailing one), a name at any depth;
// else from the root (a leading slash dropped). * any name's part, ? a
// character of it, ** any depth (leading **/: none either; trailing /**:
// all inside), [...] as git's
func globRegexp(p string) string {
	p = strings.TrimSuffix(p, "/")
	anchored := strings.Contains(p, "/")
	p = strings.TrimPrefix(p, "/")
	var b strings.Builder
	b.WriteString("^")
	if !anchored {
		b.WriteString("(?:.*/)?")
	}
	for i := 0; i < len(p); i++ {
		switch c := p[i]; {
		case strings.HasPrefix(p[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(p[i:], "**"):
			b.WriteString(".*")
			i++
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		case c == '[':
			if end := strings.IndexByte(p[i+1:], ']'); end >= 0 {
				class := p[i+1 : i+1+end]
				if strings.HasPrefix(class, "!") {
					class = "^" + class[1:]
				}
				b.WriteString("[" + strings.ReplaceAll(class, `\`, `\\`) + "]")
				i += end + 1
				continue
			}
			b.WriteString(`\[`)
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return b.String()
}

// prNoise: r's pull request's noise (nil: none, local work)
func (m *model) prNoise(r *board.Row) func(path string) bool {
	pr := detailRow(r)
	if workDiff(r) || pr == nil || !prRow(pr) {
		return nil
	}
	return noiseMatcher(m.noise[pr.Repo])
}

// toggleNoise: h, r's pull request's noise hidden, shown again
func (m *model) toggleNoise(r *board.Row) {
	if m.shownTab() != tabDiff || !m.detailShown() || m.prNoise(r) == nil {
		m.say("h hides a pull request's noise, on its Code tab (see github.noise in %s)", settings.Shown())
		return
	}
	key := detailKey(r)
	if m.noiseHidden == nil {
		m.noiseHidden = map[string]time.Time{}
	}
	if _, ok := m.noiseHidden[key]; ok {
		delete(m.noiseHidden, key)
	} else {
		m.noiseHidden[key] = m.now
	}
	m.flushNoiseHidden()
}

// noiseHiddenKeep: how long a pull request's noise stays hidden, unseen
// (merged, closed)
const noiseHiddenKeep = 30 * 24 * time.Hour

// noiseHiddenFile: the pull requests whose noise is hidden, a line each:
// its key, when, tab apart (see readMarks)
func noiseHiddenFile() string {
	return filepath.Join(source.StateHome(), "deck", "noise-hidden")
}

func loadNoiseHidden(file string) map[string]time.Time {
	out := map[string]time.Time{}
	readMarks(file, func(key, a, _ string) {
		if at, err := strconv.ParseInt(a, 10, 64); err == nil {
			out[key] = time.Unix(at, 0)
		}
	})
	return out
}

// flushNoiseHidden: the marks written over (m.noiseHiddenFile: "" in
// tests), those noiseHiddenKeep old dropped
func (m *model) flushNoiseHidden() {
	if m.noiseHiddenFile == "" {
		return
	}
	var lines []string
	for k, at := range m.noiseHidden {
		if m.now.Sub(at) < noiseHiddenKeep {
			lines = append(lines, fmt.Sprintf("%s\t%d\t-", k, at.Unix()))
		}
	}
	writeMarks(m.noiseHiddenFile, lines)
}
