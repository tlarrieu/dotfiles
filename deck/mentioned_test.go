package main

import (
	"strings"
	"testing"
)

// A mention: marked, on the Discussion tab; e acknowledges it, its row staying
func TestMentioned(t *testing.T) {
	for key, c := range map[string]struct{ called, rerun string }{
		"pr:acme/api#4120": {"github_acknowledge_mention c9", "review-queue"},
		"linear:INV-31":    {"linear_acknowledge INV-31 c9", "linear-issues"},
	} {
		m, s := demoModel(t)
		resize(m, 160, 50)
		pickKey(t, m, key)
		r := m.selected()
		r.Mention = "c9"
		if m.landTab(r) != tabDiscussion {
			t.Errorf("%s: lands on %d", key, m.landTab(r))
		}
		if !strings.Contains(indicators(r, false, noEgg, false, false, false, nil, 0), gMention) {
			t.Errorf("%s: not marked", key)
		}
		press(m, "e")
		if s.last(s.called) != c.called || s.last(s.reran) != c.rerun {
			t.Errorf("%s: called %q, reran %q", key, s.called, s.reran)
		}
		if r := m.selected(); r.Key != key || r.Asks() || r.Mention == "" {
			t.Errorf("%s: gone, or asking still: %+v", key, r)
		}
	}
}
