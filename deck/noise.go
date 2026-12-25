package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/settings"
)

// Noise: a pull request's files I don't read, by repository's patterns
// (github.noise, as .gitattributes has them). Last in the Code tab, faded,
// unless a thread is on them. h hides them altogether. A repository's
// patterns are seeded once, from its linguist-generated .gitattributes
// entries; the setting alone after that. Local work: all of it, as it is.

// noiseMsg: repo's patterns, as the setting has them. err: they could not be
// told; asked again past errRetry.
type noiseMsg struct {
	repo     string
	patterns []string
	err      error
}

func (m *model) seedNoise(repo string) tea.Cmd {
	if _, ok := m.noise[repo]; ok || repo == "" {
		return nil
	}
	if at, ok := m.seeding[repo]; ok && (at.IsZero() || m.now.Sub(at) < errRetry) { // asked; failed: again past errRetry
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
	m.ownSettings = time.Now() // written, maybe: deck's own
}

// githubNoise: repo's patterns, as a JSON list. None set: seeded first, from
// its .gitattributes.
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

// globRegexp: a .gitattributes pattern as a regular expression. Without a
// slash (a trailing one aside): a name at any depth; else from the root.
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

func (m *model) toggleNoise(r *board.Row) {
	if m.shownTab() != tabDiff || !m.detailShown() || m.prNoise(r) == nil {
		m.say("h hides a pull request's noise, on its Code tab (see github.noise in %s)", settings.Shown())
		return
	}
	m.noiseHidden.toggle(detailKey(r), m.now)
}
