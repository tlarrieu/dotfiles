package ui

import (
	"slices"
)

// History: what was written before, gone back through, each as it was left
// until it's over
type History struct {
	texts []string // what was being typed first, then the past ones, latest first; nil: not gone back yet
	sent  []string // as they were sent
	at    int      // the one shown; 0: what was being typed
}

// Begin: past: latest first, asked the first time alone
func (h *History) Begin(past func() []string) {
	if h.texts == nil {
		h.sent = append([]string{""}, past()...)
		h.texts = slices.Clone(h.sent)
	}
}

// Move: by 1 goes back one, -1 forward; now: what's typed, kept. untouched:
// it's as it was sent. ok false: none further
func (h *History) Move(by int, now string) (text string, untouched, ok bool) {
	to := h.at + by
	if to < 0 || to >= len(h.texts) {
		return "", false, false
	}
	h.texts[h.at], h.at = now, to
	return h.texts[to], h.texts[to] == h.sent[to], true
}

// Shown: the one moved to, untouched, as its box gives it back
func (h *History) Shown(as string) { h.sent[h.at] = as }

// Untouched: whether now is a past one, as it was sent
func (h *History) Untouched(now string) bool { return h.at > 0 && now == h.sent[h.at] }

// Typing: what was being typed before going back
func (h *History) Typing() string { return h.texts[0] }
