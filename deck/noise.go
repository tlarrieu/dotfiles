package main

import (
	"encoding/json"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/settings"
)

// Noise: a pull request's files I don't read, by repository's patterns
// (github.noise, as .gitattributes has them). Last in the Code tab, faded,
// unless a thread is on them. A repository's patterns are seeded once, from
// its linguist-generated .gitattributes entries; the setting alone after that.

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
	p := nonNil(settings.Generated(text))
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

var noiseMatcher = settings.Matcher

// prNoise: r's pull request's noise (nil: none, local work)
func (m *model) prNoise(r *board.Row) func(path string) bool {
	pr := diffPR(r)
	if pr == nil {
		return nil
	}
	return noiseMatcher(m.noise[pr.Repo])
}

func (m *model) toggleNoise(r *board.Row) {
	if !codeTab(m.shownTab()) || !m.detailShown() || m.prNoise(r) == nil {
		m.say("h hides a pull request's noise, on its Code tab (see github.noise in %s)", settings.Shown())
		return
	}
	m.noiseHidden.toggle(detailKey(r), m.now)
}
