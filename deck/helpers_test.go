package main

import (
	"deck/board"
	"deck/transcript"
	"deck/ui"
	"deck/work"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// The outside world, stubbed: each shell function answers from replies; "!"
// starts an error.
type stubs struct {
	kept                                []string
	ran, called, reran, focused, copied []string
	told, failed                        []string
	diffs                               []string // github_pr_diff, apart from called: as a row's shown, whatever its tab
	noise                               []string // github_noise, apart from called
	viewed                              []string // github_viewed, github_mark_viewed, apart from called
	codes                               []string
	replies                             map[string]string
	shown                               map[string]bool // pages a browser window shows
	exited                              chan error      // the scripts' end, closed as act tells it
}

// lastOf: the last call to fn, its arguments too ("": none)
func (s *stubs) lastOf(fn string) string {
	for _, c := range slices.Backward(s.called) {
		if strings.HasPrefix(c, fn+" ") {
			return c
		}
	}
	return ""
}

func (s *stubs) times(text string) int { return strings.Count(strings.Join(s.called, "\n"), text) }

func (s *stubs) last(list []string) string {
	if len(list) == 0 {
		return ""
	}
	return list[len(list)-1]
}

func demoModel(t *testing.T) (*model, *stubs) {
	t.Helper()
	m := newDemo("")
	s := &stubs{replies: map[string]string{}, shown: map[string]bool{}, exited: make(chan error)}
	close(s.exited)
	m.focus = func(url string) bool {
		s.focused = append(s.focused, url)
		return s.shown[url]
	}
	m.notify = func(failed bool, text string) {
		if failed {
			s.failed = append(s.failed, text)
		} else {
			s.told = append(s.told, text)
		}
	}
	m.clip = func(text string) error {
		s.copied = append(s.copied, text)
		return nil
	}
	m.act = func(env []string, name string, args ...string) (<-chan error, error) {
		s.ran = append(s.ran, strings.TrimSpace(strings.Join(env, " ")+" "+name+" "+strings.Join(args, " ")))
		return s.exited, nil
	}
	m.sh = func(fn string, args ...string) (string, error) {
		switch fn {
		case "github_pr_diff":
			s.diffs = append(s.diffs, fn+" "+strings.Join(args, " "))
		case "github_pr_head_oid":
		case "github_viewed", "github_mark_viewed":
			s.viewed = append(s.viewed, fn+" "+strings.Join(args, " "))
			if _, ok := s.replies[fn]; !ok && fn == "github_viewed" {
				return `{"id": "PR_1", "files": {}}`, nil
			}
		case "pr_code":
			s.codes = append(s.codes, fn+" "+strings.Join(args, " "))
			if _, ok := s.replies[fn]; !ok {
				return "{}", nil
			}
		case "github_noise":
			s.noise = append(s.noise, fn+" "+strings.Join(args, " "))
			if _, ok := s.replies[fn]; !ok {
				return "[]", nil
			}
		default:
			s.called = append(s.called, fn+" "+strings.Join(args, " "))
		}
		out := s.replies[fn]
		if strings.HasPrefix(out, "!") {
			return strings.TrimPrefix(out, "!"), errors.New(strings.TrimPrefix(out, "!"))
		}
		return out, nil
	}
	m.refresh = func(trackers ...string) tea.Cmd {
		s.reran = append(s.reran, strings.Join(trackers, " "))
		return func() tea.Msg { return refreshedMsg{} }
	}
	m.login = func() error { return errors.New("no browser in tests") }
	resize(m, 170, 36)
	return m, s
}

func putFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func demoOn(t *testing.T, key string, tab int) (*model, *stubs) {
	t.Helper()
	m, s := demoModel(t)
	pickKey(t, m, key)
	showTab(m, tab)
	return m, s
}

func resize(m *model, width, height int) { m.Update(tea.WindowSizeMsg{Width: width, Height: height}) }

func screen(m *model) string { return ansi.Strip(m.View()) }

func plainText(lines []string) string { return ansi.Strip(strings.Join(lines, "\n")) }

func wantIn(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
}

func inOrder(t *testing.T, text string, wants ...string) {
	t.Helper()
	at := 0
	for _, want := range wants {
		i := strings.Index(text[at:], want)
		if i < 0 {
			t.Fatalf("no %q after %q in:\n%s", want, text[:at], text)
		}
		at += i + len(want)
	}
}

func fitsWidth(t *testing.T, lines []string, width int) {
	t.Helper()
	for i, l := range lines {
		if ui.Width(l) > width {
			t.Errorf("line %d is %d wide, over %d: %q", i, ui.Width(l), width, ansi.Strip(l))
		}
	}
}

func entry(kind transcript.Kind, name, text string) transcript.Entry {
	return transcript.Entry{Kind: kind, Name: name, Text: text}
}

// oneHunkDiff: a line added to each of paths
func oneHunkDiff(paths ...string) string {
	var b strings.Builder
	for _, p := range paths {
		fmt.Fprintf(&b, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1,1 +1,2 @@\n x\n+y\n", p, p, p, p)
	}
	return b.String()
}

func colorsOn(t *testing.T, p termenv.Profile) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(p)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
}

func alicesTicket(t *testing.T, m *model) {
	t.Helper()
	press(m, "g", "b", "z", "a")
	pickKey(t, m, "space:INV-33")
}

// codeReply: work_code's: seen once, unless with says otherwise
func codeReply(whole, fresh string, with ...func(*work.Code)) string {
	c := work.Code{Whole: whole, Fresh: fresh, Seen: "s1", Dir: "/w", Mark: "branch:b", Tree: "t1", Base: "b1", SameBase: true}
	for _, f := range with {
		f(&c)
	}
	out, _ := json.Marshal(c)
	return string(out)
}

// localWork: the local work on web selected
func localWork(t *testing.T, m *model, s *stubs, diff, fresh string) *board.Row {
	t.Helper()
	s.replies["work_code"] = codeReply(diff, fresh)
	pick(t, m, "web")
	r := m.selected()
	r.Session, r.Dir = "1", t.TempDir()
	drain(m, m.fetchDetails())
	return r
}

func polled(m *model) string {
	m.pollArmed = false
	m.Update(m.pollTranscript()())
	return screen(m)
}

func readsLog(m *model, path string) {
	m.logs = map[string]*agentLog{}
	m.where = func(string) (string, string) { return path, "claude" }
}

func showTab(m *model, tab int) {
	m.setTab(tab)
	drain(m, tea.Batch(m.pollTranscript(), m.fetchDetails()))
}

// drain runs cmd and what follows from it, as Bubble Tea would, skipping the
// animations (and what takes longer than a moment: the cursor's blink)
func drain(m *model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-ch:
	case <-time.After(100 * time.Millisecond):
		return
	}
	switch msg := msg.(type) {
	case nil, spinner.TickMsg:
	case tea.BatchMsg:
		for _, c := range msg {
			drain(m, c)
		}
	default:
		if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice && v.Type().Elem() == reflect.TypeOf(tea.Cmd(nil)) { // tea.Sequence's, a slice of commands
			for i := range v.Len() {
				drain(m, v.Index(i).Interface().(tea.Cmd))
			}
			return
		}
		_, next := m.Update(msg)
		drain(m, next)
	}
}

// picked: the label under the cursor ("": none)
func picked(m *model) string {
	if p := m.picker; p != nil {
		if shown := p.Shown(); p.Sel < len(shown) {
			return p.Items[shown[p.Sel]].Label
		}
	}
	return ""
}

func pickable(m *model) []string {
	var out []string
	if m.picker != nil {
		for _, it := range m.picker.Items {
			out = append(out, it.Label)
		}
	}
	return out
}

func press(m *model, keys ...string) {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "alt+enter": // a line break in a prompt
			msg = tea.KeyMsg{Type: tea.KeyEnter, Alt: true}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "backspace":
			msg = tea.KeyMsg{Type: tea.KeyBackspace}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "pgdown":
			msg = tea.KeyMsg{Type: tea.KeyPgDown}
		case "pgup":
			msg = tea.KeyMsg{Type: tea.KeyPgUp}
		case "home":
			msg = tea.KeyMsg{Type: tea.KeyHome}
		case "end":
			msg = tea.KeyMsg{Type: tea.KeyEnd}
		case "left":
			msg = tea.KeyMsg{Type: tea.KeyLeft}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "ctrl+b":
			msg = tea.KeyMsg{Type: tea.KeyCtrlB}
		case "ctrl+n":
			msg = tea.KeyMsg{Type: tea.KeyCtrlN}
		case "ctrl+p":
			msg = tea.KeyMsg{Type: tea.KeyCtrlP}
		case "ctrl+tab": // as kitty sends it in deck: alt+tab
			msg = tea.KeyMsg{Type: tea.KeyTab, Alt: true}
		case "ctrl+shift+tab":
			msg = tea.KeyMsg{Type: tea.KeyShiftTab, Alt: true}
		case "ctrl+f":
			msg = tea.KeyMsg{Type: tea.KeyCtrlF}
		case "ctrl+k":
			msg = tea.KeyMsg{Type: tea.KeyCtrlK}
		case "ctrl+s":
			msg = tea.KeyMsg{Type: tea.KeyCtrlS}
		case "ctrl+t":
			msg = tea.KeyMsg{Type: tea.KeyCtrlT}
		case "ctrl+c":
			msg = tea.KeyMsg{Type: tea.KeyCtrlC}
		case "ctrl+z":
			msg = tea.KeyMsg{Type: tea.KeyCtrlZ}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		_, cmd := m.Update(msg)
		drain(m, cmd)
	}
}

func typed(m *model, text string) {
	for _, r := range text {
		press(m, string(r))
	}
}

func pick(t *testing.T, m *model, label string) {
	t.Helper()
	for i, r := range m.visible {
		if r.Label() == label {
			m.cursor = i
			return
		}
	}
	t.Fatalf("no row %s", label)
}

func pickKey(t *testing.T, m *model, key string) int {
	t.Helper()
	for i, r := range m.visible {
		if r.Key == key {
			m.cursor = i
			return i
		}
	}
	t.Fatalf("no row %s", key)
	return 0
}

func rowShown(m *model, key string) string {
	for _, r := range m.visible {
		if r.Key == key {
			return m.row(r, m.measure(), 160, false)
		}
	}
	return ""
}

func renderTranscript(entries []transcript.Entry, width int) []string {
	cards, _, last := renderTurns(entries, width, turnsView{})
	return append(cards, last...)
}

func transcriptTurns(entries []transcript.Entry, width int, open bool) [][]string {
	return turnsIn(entries, width, turnsView{open: open})
}
