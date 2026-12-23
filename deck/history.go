package main

import (
	"regexp"
	"slices"
	"strings"
)

// The inline prompt's history: ctrl+p the prompt before, of mine to its
// agent (as its transcript has them, those pending after), ctrl+n the one
// after, back to what I was typing. Each as I left it: one changed, kept so
// till the prompt closes. Up, down: its lines still; its skills listed: those

// history: where the prompt is in it
type history struct {
	texts []string // what I was typing, then my prompts, the latest first, each as I left it (nil: not gone back yet)
	sent  []string // as they were sent
	at    int      // the one shown (0: what I was typing)
}

// recall: a's prompt by back before (1), after (-1); none further: as it is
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
	if as { // (as the input has it: its tabs spaces, say)
		h.sent[to] = a.marked(a.input.Value())
	}
	a.pickFirst()
}

// recalled: whether a shows a prompt gone back to, as it was sent
func (a *ask) recalled() bool {
	h := a.past
	return h.at > 0 && a.marked(a.input.Value()) == h.sent[h.at]
}

// imageGone: an image's mark (see imageRef), the space before it with it
var imageGone = regexp.MustCompile(` ?\[Image #\d+\]`)

// pastPrompts: my prompts to session's agent, the latest first, one the
// same as the one before it once; their images' marks out (theirs gone)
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
