package main

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// The selected row's uncommitted files, beside its branch in the bottom
// line: counted once due, gone once committed; another row's at once; none
// behind neovim, anew once it's over
func TestDirty(t *testing.T) {
	m, s := linesModel(t, 150)
	dir := checkedOut(t, m)
	bottom := func() string { return ansi.Strip(m.viewBottom()) }
	count := func(files string) {
		t.Helper()
		s.replies["work_uncommitted"] = files
		m.dirty.next = time.Time{}
		cmd := m.countDirty()
		if cmd == nil || m.countDirty() != nil {
			t.Fatal("not counted, or twice at once")
		}
		m.Update(cmd())
	}
	count("3")
	if s.lastOf("work_uncommitted") != "work_uncommitted "+dir || !strings.Contains(bottom(), gChangesLocal+" 3 ") {
		t.Errorf("ran %q: %s", s.lastOf("work_uncommitted"), bottom())
	}
	if m.countDirty() != nil {
		t.Error("counted again at once")
	}
	count("!not a git repository")
	if strings.Contains(bottom(), gChangesLocal) {
		t.Errorf("no repository: %s", bottom())
	}
	count("2")
	m.nvimUp, m.dirty.next = true, time.Time{}
	if m.countDirty() != nil {
		t.Error("counted behind neovim")
	}
	s.replies["work_uncommitted"] = "0"
	_, cmd := m.Update(nvimOver{})
	drain(m, cmd)
	if strings.Contains(bottom(), gChangesLocal) {
		t.Errorf("committed in neovim: %s", bottom())
	}

	count("2")
	r := m.selected()
	m.dirty.key = "another"
	if strings.Contains(bottom(), gChangesLocal) {
		t.Errorf("another row's: %s", bottom())
	}
	if m.countDirty() == nil || m.dirty.key != r.Key {
		t.Error("just selected: not counted")
	}
}
