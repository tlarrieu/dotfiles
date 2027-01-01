package main

import (
	"cmp"
	"deck/agentd/wire"
	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	codecheck "deck/check"
	"deck/source"
)

// My pull request's code checked on p, by the daemon (deck/check), before it goes out:
// nothing sure found, pushed; else held, for me to send to its agent (i), to
// push as it is (p), or to let go of (x). Kept by row, and on disk
// (verifykept.go): deck started again goes on from there.

type verifyState int

// Kept on disk by number: a new one goes last
const (
	verifying verifyState = iota
	verifyHeld
	verifyFailed  // not told: p pushes
	verifyChanged // for nothing, the code changed: p starts again
	verifyTold    // pushed, with something not sure to tell
)

type verify struct {
	key, sync, dir, name string // its row's
	began                time.Time
	state                verifyState
	why                  string
	file                 string
	report               *codecheck.Report
	base, purpose        string
	push                 func() tea.Cmd // nil: from before deck was started again
	path                 string         // where it's kept; "": it isn't
	resumed              bool           // not read since deck was started again
	undo                 func()         // its row's needing me, while held
	sent                 bool           // to its agent
}

type (
	verifyStartedMsg struct {
		v    *verify
		file string // "": nothing to check
		err  error
	}
	verifyReadMsg struct {
		v      *verify
		report *codecheck.Report
		err    error
	}
)

var verifyPoll = 500 * time.Millisecond

// verified: push, once r's code there is checked. base: what it merges into;
// "": the default branch. Not checked out here: pushed unchecked, told
func (m *model) verified(r *board.Row, base string, push func() tea.Cmd) tea.Cmd {
	dir := m.checkoutOf(r)
	if dir == "" {
		m.say("%s: not checked out here, pushed unverified", r.Label())
		return push()
	}
	was := m.verifies[r.Key]
	m.unhold(was)
	was.forget()
	v := &verify{key: r.Key, sync: syncKey(r), dir: dir, name: r.Label(), began: time.Now(), base: base, purpose: m.purposeOf(r), push: push}
	if was != nil && was.state == verifyHeld {
		v.file = was.file // that very code again: as it is
	}
	if m.verifies == nil {
		m.verifies = map[string]*verify{}
	}
	m.verifies[r.Key] = v
	m.keepVerify(v)
	m.say("Verifying before the push")
	return m.startVerify(v)
}

func (m *model) startVerify(v *verify) tea.Cmd {
	sh := m.sh
	return func() tea.Msg {
		file, err := sh("check_start", v.dir, v.base, v.purpose)
		return verifyStartedMsg{v, strings.TrimSpace(file), err}
	}
}

// pushAgain: p while r's code is checked, or once that failed: pushed without
func (m *model) pushAgain(r *board.Row) (tea.Cmd, bool) {
	v := m.verifies[r.Key]
	if v == nil || v.state != verifying && v.state != verifyFailed {
		return nil, false
	}
	push, _ := m.pushVerified(v, "pushed unverified")
	return tea.Batch(m.dropVerify(v), push), true
}

// dropVerify: stopped too, if it runs
func (m *model) dropVerify(v *verify) tea.Cmd {
	m.unhold(v)
	v.forget()
	delete(m.verifies, v.key)
	if v.state != verifying {
		return nil
	}
	sh := m.sh
	return func() tea.Msg {
		_, _ = sh("check_stop", v.dir)
		return nil
	}
}

func (m *model) unhold(v *verify) {
	if v != nil && v.undo != nil {
		v.undo()
		v.undo = nil
	}
}

func (m *model) holdPush(v *verify, state verifyState, why string) {
	v.state, v.why = state, why
	v.save()
	m.needMe(v)
}

func (m *model) needMe(v *verify) {
	v.undo = m.editNow(v.sync, func(r *board.Row) {
		if r.Key == v.key {
			r.SetLevel(board.Blocked)
		}
	})
}

func (m *model) verifyStarted(msg verifyStartedMsg) tea.Cmd {
	v := msg.v
	if m.verifies[v.key] != v { // let go of before it was known to run
		if msg.file == "" || m.verifies[v.key] != nil {
			return nil
		}
		return m.dropVerify(v)
	}
	switch {
	case msg.err != nil:
		m.holdPush(v, verifyFailed, firstLine(msg.err.Error()))
		m.failed("%s: not verified, not pushed: %s", v.name, v.why)
	case msg.file == "":
		push, _ := m.pushVerified(v, "")
		return push
	case msg.file == v.file:
		push, _ := m.pushVerified(v, "pushed as it was")
		return push
	default:
		v.file = msg.file
		v.save()
		return m.readVerify(v, 0)
	}
	return nil
}

func (m *model) readVerify(v *verify, wait time.Duration) tea.Cmd {
	sh, file, resumed := m.sh, v.file, v.resumed
	v.resumed = false
	return func() tea.Msg {
		time.Sleep(wait)
		msg := verifyReadMsg{v: v}
		out, err := sh("check_read", file)
		if msg.err = err; err == nil {
			msg.err = json.Unmarshal([]byte(out), &msg.report)
		}
		if resumed && msg.err == nil && msg.report.Whole() && !anySure(msg.report) { // to be pushed: is it that code still?
			if tree, err := sh("check_tree", msg.report.Dir); err != nil || strings.TrimSpace(tree) != msg.report.Tree {
				msg.report.Cut = codecheck.CutChanged
			}
		}
		return msg
	}
}

func (m *model) verifyRead(msg verifyReadMsg) tea.Cmd {
	v, r := msg.v, msg.report
	if m.verifies[v.key] != v {
		return nil
	}
	if v.gone() {
		m.unhold(v)
		delete(m.verifies, v.key)
		return nil
	}
	if msg.err != nil {
		m.holdPush(v, verifyFailed, firstLine(msg.err.Error()))
		m.failed("%s: not verified, not pushed: %s", v.name, v.why)
		return nil
	}
	v.report = r
	sure, unsure := v.found()
	switch {
	case !r.Over():
		return m.readVerify(v, verifyPoll)
	case r.Cut == codecheck.CutChanged:
		m.holdPush(v, verifyChanged, r.Cut)
		m.failed("%s: not pushed: its code changed while it was verified (p: again)", v.name)
	case sure > 0:
		m.holdPush(v, verifyHeld, "")
		m.failed("%s: not pushed: %s found", v.name, ui.Plural(sure, "problem"))
	case !r.Whole():
		m.holdPush(v, verifyFailed, r.Unanswered())
		m.failed("%s: not verified, not pushed: %s", v.name, v.why)
	default:
		took, more := lasted(r.Ended.Sub(r.Started)), ""
		push, ok := m.pushVerified(v, "pushed, nothing sure")
		if !ok {
			return nil
		}
		if unsure > 0 {
			v.state, m.verifies[v.key] = verifyTold, v
			m.keepVerify(v)
			more = ", " + ui.Plural(unsure, "doubt") + " to read in its Jobs tab"
		}
		m.told("%s: verified in %s, pushing%s", v.name, took, more)
		return push
	}
	return nil
}

func anySure(r *codecheck.Report) bool {
	return slices.ContainsFunc(r.Problems(), func(p codecheck.Problem) bool { return p.Sure })
}

func (v *verify) found() (sure, unsure int) {
	if v.report == nil {
		return 0, 0
	}
	for _, p := range v.report.Problems() {
		if p.Sure {
			sure++
		} else {
			unsure++
		}
	}
	return sure, unsure
}

// verifyX: x on the Jobs tab, ahead of the jobs
func (m *model) verifyX(v *verify) tea.Cmd {
	switch v.state {
	case verifying:
		v.log("stopped")
		m.say("Not verified, not pushed")
	case verifyTold:
	default:
		v.log("let go of")
	}
	return m.dropVerify(v)
}

// toFix: r's push held by what was found, not sent yet
func (m *model) toFix(r *board.Row) *verify {
	if v := m.verifies[r.Key]; v != nil && !v.sent && (v.state == verifyHeld || v.state == verifyTold) {
		return v
	}
	return nil
}

func (m *model) sendProblems(r *board.Row, v *verify) tea.Cmd {
	if agentAt(r) != "" && m.inTerminal(agentAt(r)) {
		return nil
	}
	if agentAt(r) == "" && m.eggFor(r) != noEgg {
		m.warn("Its agent's on its way: i again once it's up")
		return nil
	}
	cmd := m.openText(r.Label(), "what to fix", func(text string) tea.Cmd {
		m.unhold(v)
		v.sent = true
		v.save()
		v.log("sent")
		return m.notesTo(r, nil, text)
	})
	m.ask.setText(v.prompt())
	m.ask.lead = theme.Bold.Render(ui.Plural(len(v.report.Problems()), "problem")) + theme.Dim.Render(" to its agent, on ")
	m.ask.glyphPrompt(gVerify)
	return cmd
}

func (v *verify) prompt() string {
	var b strings.Builder
	b.WriteString("Others checked your code before its push, and found what follows. Check each against the code first: they may be wrong. Fix those that are right, tell me which aren't and why. Don't push.\n")
	for i, p := range v.report.Problems() {
		fmt.Fprintf(&b, "\n%d. %s\n%s:%d\n", i+1, p.Title, p.File, p.Line)
		for _, s := range p.Steps {
			b.WriteString("- " + s + "\n")
		}
		b.WriteString("Expected: " + p.Expected + "\n")
	}
	return strings.TrimSpace(b.String())
}

// purposeOf: what r's change is for, as its ticket and pull request tell, once
// read; "": from its commits
func (m *model) purposeOf(r *board.Row) string {
	var out []string
	for x := r; x != nil; x = x.Parent {
		if x.Ticket != nil {
			if d := m.tickets[x.Ticket.ID]; d != nil && d.has() {
				out = append(out, x.Title+"\n\n"+d.Issue.Description)
			}
			break
		}
	}
	if d := m.details[detailKey(r)]; d != nil && d.has() {
		out = append(out, detailRow(r).Title+"\n\n"+d.Description)
	}
	return strings.TrimSpace(strings.Join(out, "\n\n---\n\n"))
}

// log: a line each, to tell after a while whether checking is worth it
func (v *verify) log(did string) {
	if verifyLog == "" || v.report == nil {
		return
	}
	sure, unsure := v.found()
	took := time.Since(v.report.Started)
	if v.report.Over() {
		took = v.report.Ended.Sub(v.report.Started)
	}
	cost := v.report.SameCost
	for _, p := range v.report.Parts {
		cost += p.Cost
	}
	line, err := json.Marshal(map[string]any{"at": time.Now().Format(time.RFC3339), "dir": v.dir, "report": filepath.Base(v.file),
		"took": int(took.Seconds()), "cost": cost, "sure": sure, "unsure": unsure, "did": did})
	if err != nil {
		return
	}
	f, err := os.OpenFile(verifyLog, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}

// verifyLog: "": not kept, as in tests
var verifyLog string

func verifyLogFile() string { return filepath.Join(source.StateHome(), "deck", "checks.jsonl") }

// verifyMark: on r's row: how many questions are answered, then what came
func (m *model) verifyMark(r *board.Row, pulse func(lipgloss.Style) lipgloss.Style) string {
	v := m.verifies[r.Key]
	if v == nil {
		return ""
	}
	switch sure, unsure := v.found(); v.state {
	case verifying:
		return pulse(theme.Accent).Render(fmt.Sprintf("%s %d/%d ", gVerify, v.answered(), len(codecheck.Questions)))
	case verifyHeld:
		return theme.Yellow.Render(gVerify + " " + itoa(sure) + " ")
	case verifyTold:
		return theme.Dim.Render(gVerify + " " + itoa(unsure) + " ")
	}
	return theme.Red.Render(gVerify + " ")
}

func (v *verify) answered() int {
	n := 0
	if v.report != nil {
		for _, p := range v.report.Parts {
			n += b2i(p.State == codecheck.Done || p.State == codecheck.Failed)
		}
	}
	return n
}

func (m *model) verifyRuns(r *board.Row) bool {
	v := m.verifies[r.Key]
	return v != nil && v.state == verifying
}

func (m *model) verifyCard(v *verify, width int) []string {
	inner := max(width-4, 1)
	var lines []string
	title, glyph, keys := "Verifying before the push", theme.Accent, "p: push now · x: stop, no push"
	took := "check · " + lasted(m.now.Sub(v.began))
	if v.report != nil && v.report.Over() {
		took = "check · " + lasted(v.report.Ended.Sub(v.report.Started))
	}
	sure, unsure := v.found()
	switch v.state {
	case verifying:
		for i, q := range codecheck.Questions {
			p := codecheck.Part{State: codecheck.Waiting}
			if v.report != nil && i < len(v.report.Parts) {
				p = v.report.Parts[i]
			}
			mark, said := theme.Accent.Render("●"), "" // it runs, or is about to
			switch p.State {
			case codecheck.Done:
				mark, said = theme.Green.Render(glyphs.Success), "nothing found"
				if n := len(p.Problems); n > 0 {
					mark, said = theme.Yellow.Render(glyphs.Success), itoa(n)+" found"
				}
			case codecheck.Failed:
				mark, said = theme.Red.Render(glyphs.Failure), p.Why
			}
			lines = append(lines, ui.Cut(mark+" "+ui.Pad(q.About, 26)+" "+theme.Dim.Render(said), inner))
		}
	case verifyHeld:
		title, glyph, keys = "Not pushed: "+ui.Plural(sure, "problem")+" found", theme.Yellow, "i: to its agent · p: push as it is · h: how · x: let go"
		if v.sent {
			keys = "sent to its agent · p: verify again, push · x: let go"
		}
	case verifyTold:
		title, glyph, keys = "Pushed, with "+ui.Plural(unsure, "doubt"), theme.Dim, "i: to its agent · h: how · x: clear"
	case verifyFailed:
		title, glyph, keys = "Not verified, not pushed", theme.Red, "p: push unverified · x: let go"
		lines = append(lines, ui.Wrap(v.why, inner, lipgloss.NewStyle())...)
	case verifyChanged:
		title, glyph, keys = "Not pushed: the code changed meanwhile", theme.Red, "p: verify again · x: let go"
		lines = append(lines, ui.Wrap("What was found is about the code before that.", inner, theme.Dim)...)
	}
	if v.state != verifying && v.report != nil {
		for i, p := range v.report.Problems() {
			if i > 0 || len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, problemLines(p, inner, m.toolsOpen)...)
		}
	}
	card := ui.CardBox(lines, width)
	top := theme.CardLine.Render("╭─ ") + glyph.Render(gVerify+" ") + theme.Bold.Render(ui.Cut(title, max(width-8, 1))) + " "
	if keys = ui.Fitting(keys, width-ui.Width(top)-6); keys != "" && ui.Width(top)+ui.Width(keys)+6 <= width {
		top += theme.Dim.Render("· "+keys) + " "
	}
	card[0] = top + theme.CardLine.Render(strings.Repeat("─", max(width-ui.Width(top)-1, 0))+"╮")
	card[len(card)-1] = ui.CardFoot(theme.Dim.Render(ui.Fitting(took, width-5)), width)
	return card
}

// problemLines: open: with the steps that lead to it
func problemLines(p codecheck.Problem, width int, open bool) []string {
	mark, title, path, text := theme.Yellow.Render("● "), theme.Bold, theme.Blue, lipgloss.NewStyle()
	if !p.Sure {
		mark, title, path, text = theme.Dim.Render("○ "), theme.Soft, theme.Dim, theme.Soft
	}
	var out []string
	hang := func(first, text string, style lipgloss.Style) {
		for i, l := range ui.Wrap(text, max(width-2, 1), style) {
			out = append(out, cmp.Or(map[bool]string{true: first}[i == 0], "  ")+l)
		}
	}
	hang(mark, p.Title, title)
	at, more := fmt.Sprintf("%s:%d", p.File, p.Line), ""
	if !p.Sure {
		more += " · not sure"
	}
	if p.Older {
		more += " · older than the change"
	}
	if n := len(p.Steps); n > 0 && !open {
		more += " · " + ui.Plural(n, "step")
	}
	out = append(out, "  "+ui.Cut(path.Render(ui.CutLeft(at, max(width-2-ui.Width(more), min(width-2, 24))))+theme.Dim.Render(more), max(width-2, 1)))
	if open {
		for _, s := range p.Steps {
			hang(theme.Dim.Render("· "), s, theme.Soft)
		}
	}
	hang(theme.Dim.Render("→ "), p.Expected, text)
	return out
}

// checkStart: its report's file; "": nothing to check
func checkStart(dir, base, purpose string) (string, error) {
	c, err := wire.DialStarted()
	if err != nil {
		return "", err
	}
	defer c.Close()
	r, err := c.Ask(wire.Request{Do: "check", Dir: dir, Value: base, Prompt: purpose, Env: os.Environ(), Harness: os.Getenv("AGENT_HARNESS")})
	return r.Check, err
}

// verifyCards: r's, over its jobs
func (m *model) verifyCards(r *board.Row, width int) []string {
	if v := m.verifies[r.Key]; v != nil {
		return m.verifyCard(v, width)
	}
	return nil
}

// verifyingAny: a row's mark pulses in the list
func (m *model) verifyingAny() bool {
	return len(m.verifies) > 0 && slices.ContainsFunc(m.visible, func(r *board.Row) bool { return m.verifyRuns(ownRow(r)) })
}
