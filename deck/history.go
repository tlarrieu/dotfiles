package main

import (
	"regexp"
	"slices"
	"strings"
)

// ctrl+p, ctrl+n go back and forward through my prompts, each as I left it
// until the prompt closes. Up and down stay in its lines.

// recall: by 1 goes back a prompt, -1 forward; none further: as it is.
func (m *model) recall(a *ask, by int) {
	a.past.Begin(func() []string { return m.pastPrompts(a.session) })
	text, untouched, ok := a.past.Move(by, a.marked(a.Input.Value()))
	if !ok {
		return
	}
	a.setText(text)
	if untouched {
		a.past.Shown(a.marked(a.Input.Value()))
	}
	a.pickFirst()
}

func (a *ask) recalled() bool { return a.past.Untouched(a.marked(a.Input.Value())) }

// imageGone: an image's mark, with the space before it.
var imageGone = regexp.MustCompile(` ?\[Image #\d+\]`)

// pastPrompts: latest first, a prompt repeated in a row kept once; images'
// marks removed.
func (m *model) pastPrompts(session string) []string {
	var all []string
	if log := m.logs[session]; log != nil {
		all = slices.Clone(log.typed)
	}
	for _, p := range m.pending[session] {
		all = append(all, p.text)
	}
	slices.Reverse(all)
	out := all[:0]
	for _, text := range all {
		if text = strings.TrimSpace(imageGone.ReplaceAllString(text, "")); text != "" && text != "!" {
			out = append(out, text)
		}
	}
	return slices.Compact(out)
}
