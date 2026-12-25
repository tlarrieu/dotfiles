package main

import (
	"regexp"
	"slices"
	"strings"
)

// ctrl+p, ctrl+n go back and forward through my prompts, each as I left it
// until the prompt closes. Up and down stay in its lines.

type history struct {
	texts []string // what I was typing first, then my prompts, latest first; nil: not gone back yet.
	sent  []string // as they were sent
	at    int      // the one shown; 0: what I was typing.
}

// recall: by 1 goes back a prompt, -1 forward; none further: as it is.
func (m *model) recall(a *ask, by int) {
	h := &a.past
	if h.texts == nil {
		h.sent = append([]string{""}, m.pastPrompts(a.session)...)
		h.texts = slices.Clone(h.sent)
	}
	to := h.at + by
	if to < 0 || to >= len(h.texts) {
		return
	}
	h.texts[h.at] = a.marked(a.input.Value())
	h.at = to
	as := h.texts[to] == h.sent[to]
	a.setText(h.texts[to])
	if as {
		h.sent[to] = a.marked(a.input.Value())
	}
	a.pickFirst()
}

func (a *ask) recalled() bool {
	h := a.past
	return h.at > 0 && a.marked(a.input.Value()) == h.sent[h.at]
}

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
