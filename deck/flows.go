package main

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"deck/agents"
	"deck/board"
	"deck/clean"
	"deck/source"
)

// confirm: y confirms; n, esc or q cancels. Enter does nothing.
type confirm struct {
	about string // its row's syncKey: closed once the row is gone
	title string
	lines []string
	said  []said
	most  int    // columns; 0: 70
	yes   string // asked as a question; "": nothing asked, any key closes it
	onYes func() tea.Cmd
	onNo  func() // nil: nothing to undo
	or    []confirmOr
}

// confirmOr: another answer; its key is the word's first letter.
type confirmOr struct {
	key, word string
	do        func() tea.Cmd
}

type skill struct {
	name, description string
	hint              string // "[pr-number]"; "": not told
	aliases           []string
}

type ask struct {
	// Inline, in its row's Agent tab, not a dialog.
	pane         bool
	session, row string
	back         bool
	heading      string
	lead         string
	input        textarea.Model
	skills       []skill
	told         bool
	dir          string
	sel          int                       // -1: none
	submit       func(text string) tea.Cmd // its images as "(image: <path>)"
	images       []string                  // pasted, as [Image #n]
	fitted       string
	// To an agent at work: the text to send instead, cut at its images.
	live  func(pieces []piece) tea.Cmd
	plain bool
	bash  bool // a shell command: ! typed first, as in Claude Code
	// Inline: the rows its box took as it opened, kept: it grows over them.
	reserved int
	// My prompts to its agent, gone back to with ctrl+p.
	past  history
	empty bool // Enter sends it empty too, else nothing
	// ctrl+c drops it: told "Note cleared", undone by ctrl+z.
	dropped func() (string, func())
	// Comment mode's tab, under or in place of a comment. nil: a dialog.
	talk  *talkBox
	wasIn *talkBox
	// A dialog's: what its text is kept by, left (esc); "": not kept.
	leftKey, was string
	// A comment's: the people it can mention, asked once needed.
	people      func() []person
	folks       []person
	mentionSel  int
	mentionQ    string
	mentionShut string
	// The :word's emojis listed; emojiShut: the word its esc closed.
	emojiSel          int
	emojiQ, emojiShut string
}

type (
	// doneMsg: an operation over; what it came to ("": seen on the board
	// already), trackers to rerun.
	doneMsg struct {
		note    string
		failed  bool
		nothing bool // nothing to do, said, not told
		undo    func()
		back    func() tea.Cmd // failed: after undo, what's built in taken back
		saved   func()         // once it didn't fail
		rerun   []string
		// The row it was about: refreshed alone at once, marked until its
		// rerun ends.
		key  string
		edit func(*board.Row)
		// edit: on the row already (see editNow)
		shown bool
		// held: its row, till its trackers are over: what it can do next, theirs
		// to tell
		held bool
		// The details key it's shown on already (see touch)
		touched string
		// The pull request reviewed, its row's key
		reviewed string
		seen     codeSeen // its code, read
	}
	concernsMsg struct {
		row      *board.Row
		concerns []string
	}
	skillsMsg   []skill
	commandsMsg []skill
)

func syncKey(r *board.Row) string {
	if r.Ticket != nil {
		return "ticket:" + r.Ticket.ID
	}
	return r.Key
}

// workOn: op runs in the background, its hexagon on every row of the key.
// Nothing in the status line.
func (m *model) workOn(r *board.Row, op func() tea.Msg) tea.Cmd {
	key := syncKey(r)
	m.hold(key)
	return tea.Batch(m.startSpinner(), func() tea.Msg {
		msg := op()
		if d, ok := msg.(doneMsg); ok {
			d.key = key
			return d
		}
		return msg
	})
}

// editNow: key's rows edited before it's saved: undo should it fail. Its
// trackers awaited from now on: another edit's catching up first doesn't drop it
func (m *model) editNow(key string, edit func(*board.Row)) (undo func()) {
	m.awaitTrackers(key)
	mine := m.editRows(key, edit)
	return func() {
		sec := m.selectedIn()
		// the others' stay, those made since too
		if m.edits[key] = slices.DeleteFunc(m.edits[key], func(e *rowEdit) bool { return e == mine }); len(m.edits[key]) == 0 {
			delete(m.edits, key)
		}
		for _, r := range m.everyRow() {
			if was, ok := m.unedited[r]; ok && syncKey(r) == key {
				*r = was
				delete(m.unedited, r)
				m.editAgain(r)
			}
		}
		m.editListed(key)
		m.listFrom(true, sec)
	}
}

func (m *model) awaitTrackers(key string) {
	if m.editing == nil {
		m.editing = map[string]int{}
	}
	m.editing[key]++
}

// editListed: one edit's trackers have caught up; the last one's: as they tell
func (m *model) editListed(key string) {
	if m.editing[key]--; m.editing[key] > 0 {
		return
	}
	delete(m.editing, key)
	delete(m.edits, key)
	for r := range m.unedited {
		if syncKey(r) == key {
			delete(m.unedited, r)
		}
	}
}

type rowEdit struct{ edit func(*board.Row) }

// editAgain: r, as its trackers tell it, with its edits not listed yet
func (m *model) editAgain(r *board.Row) {
	for _, e := range m.edits[syncKey(r)] {
		m.editRow(r, e.edit)
	}
}

// editRow: what it was kept, what it points at its own from then on
func (m *model) editRow(r *board.Row, edit func(*board.Row)) {
	if m.unedited == nil {
		m.unedited = map[*board.Row]board.Row{}
	}
	if _, ok := m.unedited[r]; !ok {
		m.unedited[r] = *r
	}
	if r.Ticket != nil {
		t := *r.Ticket
		r.Ticket = &t
	}
	if r.Head != nil {
		h := *r.Head
		r.Head = &h
	}
	if r.Issue != nil {
		i := *r.Issue
		r.Issue = &i
	}
	edit(r)
}

// touch: the details key shown changed before it's saved: what was asked for
// before that, landing later, would take it back. untouch once told
func (m *model) touch(key string) string {
	if m.touched == nil {
		m.touched, m.overtaken = map[string]int{}, map[string]bool{}
	}
	m.touched[key]++
	if d := m.details[key]; d != nil {
		d.kept = false
	}
	return key
}

func (m *model) untouch(key string) {
	if key == "" {
		return
	}
	if m.touched[key]--; m.touched[key] <= 0 {
		delete(m.touched, key)
	}
	if m.fetching[key] {
		m.overtaken[key] = true
	}
}

// outrun: what was fetched for key is from before what's shown: asked again
func (m *model) outrun(key string, f *fetched) bool {
	if m.touched[key] == 0 && !m.overtaken[key] {
		return false
	}
	delete(m.overtaken, key)
	if f != nil {
		f.stale()
	}
	return true
}

// editRows: on key's rows at once, and as they reload, until its trackers have
// caught up
func (m *model) editRows(key string, edit func(*board.Row)) *rowEdit {
	sec := m.selectedIn()
	if m.edits == nil {
		m.edits = map[string][]*rowEdit{}
	}
	e := &rowEdit{edit}
	m.edits[key] = append(m.edits[key], e)
	for _, r := range m.everyRow() {
		if syncKey(r) == key {
			m.editRow(r, edit)
		}
	}
	m.listFrom(true, sec)
	return e
}

func (m *model) hold(key string) {
	if m.syncing == nil {
		m.syncing = map[string]int{}
	}
	m.syncing[key]++
}

func (m *model) release(key string) {
	if m.syncing[key] == 0 {
		return
	}
	if m.syncing[key]--; m.syncing[key] <= 0 {
		delete(m.syncing, key)
	}
}

func (m *model) busyOn(r *board.Row) bool {
	if m.syncing[syncKey(r)] == 0 {
		return false
	}
	m.say("%s: still under way", r.Label())
	return true
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// merge: queues one of my pull requests, or dequeues it, asking first on a
// concern. Others go to their page: GitHub's API queues only ready ones.
func (m *model) merge(r *board.Row) tea.Cmd {
	switch {
	case r.Merge != nil && r.Merge.Queue != "page" && m.busyOn(r):
	case r.Merge == nil:
		m.say("The merge queue is for my open pull requests")
	case r.Merge.Queue == "page":
		return m.browse(r.URL, r.URL+"#issue-comment-box")
	case r.Merge.Queue == "out":
		g := r.Merge
		return m.workOn(r, func() tea.Msg {
			out, err := m.sh("queue_concerns", cmp.Or(g.CI, "-"), cmp.Or(g.Review, "-"), cmp.Or(g.State, "-"), itoa(g.Threads),
				itoa(g.Comments), r.Repo, itoa(r.Number), cmp.Or(g.Teams, "-"))
			if err != nil { // unknown what's in the way: not queued blind
				return doneMsg{note: fmt.Sprintf("%s#%d: not added to the merge queue, its checks before it failed: %v", r.Repo, r.Number, err), failed: true}
			}
			var concerns []string
			for _, l := range strings.Split(out, "\n") {
				if strings.TrimSpace(l) != "" {
					concerns = append(concerns, l)
				}
			}
			return concernsMsg{r, concerns}
		})
	case r.Merge.Queue == "in":
		return m.toggleQueue(r, "in")
	}
	return nil
}

func (m *model) toggleQueue(r *board.Row, queue string) tea.Cmd {
	pr := fmt.Sprintf("%s#%d", r.Repo, r.Number)
	// Only this one asked again: the others haven't moved.
	rerun := []string{"merge-queue --pr " + pr}
	edit := queuedNow
	if queue == "in" {
		ci := ""
		if d := m.details[detailKey(r)]; d != nil && len(d.Checks) > 0 {
			ci, _ = checksCI(d.Checks)
		}
		edit = func(r *board.Row) { leftQueue(r, ci) }
	}
	undo := m.editNow(syncKey(r), edit)
	return m.workOn(r, func() tea.Msg {
		out, err := m.sh("toggle_queue", r.Repo, itoa(r.Number), queue)
		switch {
		case err != nil && queue == "in":
			return doneMsg{note: pr + ": not removed from the merge queue: " + err.Error(), failed: true, undo: undo}
		case err != nil:
			return doneMsg{note: pr + ": not added to the merge queue: " + err.Error(), failed: true, undo: undo}
		case queue == "in":
			return doneMsg{note: pr + " left the merge queue", rerun: rerun, edit: edit, shown: true, held: true}
		}
		return doneMsg{note: "Merge when ready: " + pr + ". " + out, rerun: rerun, edit: edit, shown: true, held: true}
	})
}

// queuedNow: as its tracker will tell it, but its position, GitHub's to give
func queuedNow(r *board.Row) {
	r.Group, r.Stage, r.Merge = board.Shipping, board.StQueued, &board.Merge{Queue: "in"}
	r.Review, r.CI, r.CIRunning = "QUEUED", "PENDING", false
	r.PlainSize, r.Since, r.Reasons = true, time.Time{}, nil
	if r.Agent == "" { // else its agent's
		r.SetLevel(board.None)
	}
	r.Faded = !r.NeedsMe
}

// leftQueue: approved, or it couldn't have been in. ci: "", not known
func leftQueue(r *board.Row, ci string) {
	r.Group, r.Stage, r.Merge = board.Iterate, board.StOpen, &board.Merge{Queue: "out", CI: ci, Review: "APPROVED"}
	r.Review, r.CI, r.CIRunning = "APPROVED", ci, false
	r.PlainSize, r.QueuePos, r.QueueCommit, r.ETA, r.Reasons = false, 0, "", 0, nil
}

// concerns: queued when none, else asked.
func (m *model) concerns(r *board.Row, concerns []string) tea.Cmd {
	if len(concerns) == 0 {
		return m.toggleQueue(r, "out")
	}
	if m.dialogOpen(fmt.Sprintf("#%d's check before queueing", r.Number)) {
		return nil
	}
	// Comments come as JSON lines, among plain ones
	var lines []string
	var comments []said
	for _, l := range concerns {
		var c said
		if strings.HasPrefix(l, "{") && clean.Unmarshal([]byte(l), &c) == nil {
			comments = append(comments, c)
			continue
		}
		lines = append(lines, clean.String(l))
	}
	m.confirm = &confirm{about: syncKey(r), title: headed("merge queue for ", rowRef(r)), lines: lines, said: comments,
		yes: "Add to the merge queue anyway", onYes: func() tea.Cmd { return m.toggleQueue(r, "out") }}
	return nil
}

func rowKey(r *board.Row) string {
	if r == nil {
		return ""
	}
	return syncKey(r)
}

// dropStale: closes a confirmation or picker about a row gone; a prompt
// stays, with what's typed.
func (m *model) dropStale() {
	listed := map[string]bool{}
	for _, r := range m.everyRow() {
		listed[syncKey(r)] = true
	}
	gone := m.confirm != nil && m.confirm.about != "" && !listed[m.confirm.about] ||
		m.picker != nil && m.picker.about != "" && !listed[m.picker.about]
	if gone {
		m.confirm, m.picker = nil, nil
		m.warn("Its row gone meanwhile (merged, closed): the dialog closed, nothing done")
	}
}

// dialogOpen: a late answer doesn't replace an open dialog: said, dropped
func (m *model) dialogOpen(what string) bool {
	if m.confirm == nil && m.ask == nil && m.picker == nil {
		return false
	}
	m.say("%s: ready, another dialog open meanwhile (press its key again once closed)", what)
	return true
}

func (m *model) stop(r *board.Row) tea.Cmd {
	if r.Session == "" && m.eggFor(r) == eggFailed { // a failed start, dismissed: no agent to stop
		if err := m.dismiss(unspawnedKey(r)); err != nil {
			m.failed("%s: not dismissed: %v", r.Label(), err)
			return nil
		}
		m.unspawned = m.readUnspawned()
		return nil
	}
	if r.Session == "" {
		m.say("No agent there")
		return nil
	}
	session, name := r.Session, r.Label()
	lines := []string{"Its conversation is kept: deck agentd spawn --resume brings it back."}
	switch r.Agent {
	case "running", "monitoring":
		lines = append([]string{"It's at work: that gets cut short."}, lines...)
	case "attention":
		lines = append([]string{"It's waiting on you."}, lines...)
	}
	m.confirm = &confirm{about: syncKey(r), title: headed("close agent on ", rowRef(r)), lines: lines, yes: "Close it", onYes: func() tea.Cmd {
		return m.workOn(r, func() tea.Msg {
			if _, err := m.sh("agent_stop", session); err != nil {
				return doneMsg{note: "The agent on " + name + " is gone already", failed: true}
			}
			return doneMsg{}
		})
	}}
	return nil
}

// adopt: stopped in its terminal, then resumed by the daemon.
func (m *model) adopt(r *board.Row) tea.Cmd {
	switch {
	case r.Session == "":
		m.say("No agent there")
		return nil
	case agents.InDaemon(r.Session):
		m.say("Its agent is deck's already")
		return nil
	}
	session, name := r.Session, r.Label()
	lines := []string{"It stops in its terminal, and goes on here, its conversation with it."}
	switch r.Agent {
	case "running", "attention":
		lines = append([]string{"It's in the middle of a turn: that gets cut short."}, lines...)
	case "monitoring":
		lines = append([]string{"What it runs in the background gets stopped."}, lines...)
	}
	m.confirm = &confirm{about: syncKey(r), title: headed("take over the agent on ", rowRef(r)), lines: lines, yes: "Take it over", onYes: func() tea.Cmd {
		m.setTab(tabAgent)
		return m.workOn(r, func() tea.Msg {
			if _, err := m.sh("agent_adopt", session); err != nil {
				return doneMsg{note: "The agent on " + name + " not taken over: " + err.Error(), failed: true}
			}
			return doneMsg{note: "The agent on " + name + " is deck's now"}
		})
	}}
	return nil
}

// restart: on its harness as installed now. Not at work: it'd be lost.
func (m *model) restart(r *board.Row) tea.Cmd {
	if !m.ours(r, "restart it") {
		return nil
	}
	switch {
	case r.Agent == "running" || r.Agent == "attention":
		m.say("Its agent is in the middle of a turn: restart it after")
		return nil
	case r.Agent == "monitoring":
		m.say("Its agent runs something in the background: restart it after")
		return nil
	}
	session, name := r.Session, r.Label()
	lines := []string{"Its conversation goes on, on the same model, mode and effort. What you allowed for the session alone gets asked again."}
	if on := m.running[session]; on.Installed != "" {
		lines = append([]string{"From " + on.Version + " to " + on.Installed + "."}, lines...)
	}
	m.confirm = &confirm{about: syncKey(r), title: headed("restart the agent on ", rowRef(r)), lines: lines, yes: "Restart it", onYes: func() tea.Cmd {
		return m.workOn(r, func() tea.Msg {
			if _, err := m.sh("agent_restart", session); err != nil {
				return doneMsg{note: "The agent on " + name + " not restarted: " + err.Error(), failed: true}
			}
			return doneMsg{note: "Restarted the agent on " + name}
		})
	}}
	return nil
}

func harness() string {
	if h := os.Getenv("AGENT_HARNESS"); h != "" {
		return h
	}
	return "claude"
}

// prompt: the lookup runs off the loop.
func (m *model) prompt(r *board.Row) tea.Cmd {
	if r.Session == "" && r.Issue != nil {
		return m.promptIssue(r)
	}
	if r.Session == "" && r.Ticket != nil {
		return m.promptTicket(r)
	}
	if r.Session == "" && r.Head != nil {
		return m.promptOnProject(r)
	}
	task, repo := r.Task, detailRow(r).Repo
	pr := repo + "#" + itoa(detailRow(r).Number)
	sh := m.sh
	return func() tea.Msg {
		p := promptPlan{row: r, session: r.Session}
		if p.session == "" && task != "" && (r.At == "" || r.Lead != nil) {
			var err error
			if p.session, err = sh("pr_agent", pr); err != nil { // agents unknown: not one more, blind
				return doneMsg{note: pr + ": its agent unknown, the agents not listed: " + err.Error(), failed: true}
			}
		}
		switch {
		case p.session != "":
			if busy, err := sh("agent_free", p.session); err != nil {
				p.busy = cmp.Or(busy, "gone")
			}
			if p.dir = source.ReadAgent(p.session).Get("root"); !dirExists(p.dir) {
				p.dir = ""
			}
		case task != "":
			_, err := sh("pr_spawning_now", pr)
			p.spawning = err == nil
			if p.dir = r.Dir; p.dir == "" && !p.spawning {
				p.dir, _ = sh("github_clone", repo)
			}
		case r.Dir != "" && dirExists(r.Dir):
		case r.Home != "":
			p.dir = mainCloneOf(r.Home)
		}
		return p
	}
}

type promptPlan struct {
	row           *board.Row
	session, busy string
	dir           string
	spawning      bool
}

func (m *model) gotPromptPlan(p promptPlan) tea.Cmd {
	r := p.row
	task, repo, number := r.Task, detailRow(r).Repo, itoa(detailRow(r).Number)
	pr := repo + "#" + number
	if !(p.session == "" && task != "" && p.spawning) && m.dialogOpen("The prompt") {
		return nil
	}
	var at []string
	if r.At != "" && r.Lead == nil { // its ticket's agent is there: apart from it
		at = []string{"--in", r.At}
	}
	if session := p.session; session != "" {
		if m.inTerminal(session) {
			return nil
		}
		sel := m.selected()
		here := sel != nil && sel.Key == r.Key
		if !freeEnough(p.busy) || p.busy != "" && !here {
			m.warn("The agent is %s (see its Agent tab)", p.busy)
			return nil
		}
		if here {
			return m.openInline(r, session, p.dir, p.busy != "")
		}
		what := r.Label()
		if task != "" {
			what = pr
		}
		cmd := m.openAgentAsk("agent on ", what, p.dir, nil)
		a := m.ask
		a.glyphPrompt(gAgents) // up already
		a.live = func(pieces []piece) tea.Cmd {
			return m.workOn(r, func() tea.Msg {
				if err := m.sendPieces(session, pieces); err != nil {
					return doneMsg{note: "Not sent to the agent: " + err.Error() + " (i: back to it)", failed: true, undo: func() { m.keepLeft(a) }}
				}
				return doneMsg{}
			})
		}
		return cmd
	}

	switch {
	case task != "" && p.spawning:
		return m.agentTo(r, task, repo, number, "--prompt", "")
	case task != "":
		return m.openAgentAsk("agent on ", pr, p.dir, func(text string) tea.Cmd {
			return m.agentTo(r, task, repo, number, append([]string{"--prompt", text}, at...)...)
		})
	case r.Dir != "" && dirExists(r.Dir):
		// Local work checked out: started right there, in place.
		return m.openAgentAsk("agent in ", filepath.Base(r.Dir), r.Dir, func(text string) tea.Cmd {
			m.run([]string{"AGENT_DIR=" + r.Dir, "AGENT_IN_PLACE=yes"}, "agent-spawn", text)
			m.spawnFor(r, text)
			return nil
		})
	case r.Home != "":
		home := p.dir
		return m.openAgentAsk("agent in ", filepath.Base(home), home, func(text string) tea.Cmd {
			m.run([]string{"AGENT_DIR=" + home}, "agent-spawn", text)
			return nil
		})
	}
	m.say("No pull request nor repository to start an agent on there")
	return nil
}

// promptProject: I starts a new agent in the current project (~/.project),
// whatever the row. agent-spawn goes there by itself.
func (m *model) promptProject() tea.Cmd {
	home, _ := os.UserHomeDir()
	data, err := os.ReadFile(filepath.Join(home, ".project"))
	dir := strings.TrimSpace(string(data))
	if strings.HasPrefix(dir, "~/") {
		dir = filepath.Join(home, dir[2:])
	}
	if err != nil || !dirExists(dir) {
		m.warn("No current project (see ~/.project)")
		return nil
	}
	name := filepath.Base(dir)
	return m.openAgentAsk("agent in ", name, dir, func(text string) tea.Cmd {
		m.run(nil, "agent-spawn", text)
		return nil
	})
}

// sendPieces: a shell command (its ! typed) is the daemon's to run.
func (m *model) sendPieces(session string, pieces []piece) error {
	args, text, fn := []string{session, ""}, "", "agent_prompt"
	for _, p := range pieces {
		switch {
		case p.typed:
			fn = "agent_shell"
		case p.image:
			args = append(args, p.text)
			text += fmt.Sprintf("[Image #%d]", len(args)-2) // numbered as Claude Code does, in the order sent
		default:
			text += p.text
		}
	}
	args[1] = strings.TrimSpace(text)
	_, err := m.sh(fn, args...)
	return err
}

func (m *model) inTerminal(session string) bool {
	if !agents.InTerminal(session) {
		return false
	}
	m.warn("Its agent is in a terminal (T: take it over)")
	return true
}

func (m *model) openAsk(heading, dir string, submit func(string) tea.Cmd) tea.Cmd {
	m.ask = &ask{heading: heading, input: promptInput("a prompt, or /skill"), sel: -1, submit: submit,
		dir: dir, skills: m.skillsIn[dir]}
	a, sh := m.ask, m.sh
	return tea.Batch(m.ask.input.Focus(), func() tea.Msg {
		out, err := sh("harness_do", harness(), "skills", dir)
		if err != nil {
			return askMsg{a, doneMsg{note: "Skills: not listed: " + err.Error(), failed: true}}
		}
		var skills []skill
		for _, l := range strings.Split(out, "\n") {
			if name, desc, ok := strings.Cut(l, "\t"); ok && name != "" {
				desc, hint, _ := strings.Cut(desc, "\t")
				skills = append(skills, skill{name: name, description: desc, hint: hint})
			}
		}
		return askMsg{a, skillsMsg(skills)}
	})
}

func headed(lead, subject string, more ...string) string {
	out := dim.Render(lead)
	if subject != "" {
		out += bold.Render(subject)
	}
	return out + strings.Join(more, "")
}

// openAgentAsk: a new agent's first prompt
func (m *model) openAgentAsk(lead, heading, dir string, submit func(string) tea.Cmd) tea.Cmd {
	cmd := m.openAsk(heading, dir, submit)
	m.ask.lead = dim.Render(lead)
	m.ask.glyphPrompt(gAgentSpawning)
	on := lead + heading
	if lead == "agent in " { // a folder's name alone: another's too, maybe
		on = dir
	}
	m.backTo("agent\x00" + on)
	return cmd
}

func (a *ask) styleCursor() { styleCursor(&a.input) }

// styleCursor: the cursor muted, as the placeholder's first letter.
func styleCursor(in *textarea.Model) {
	in.Cursor.Style = plain().Transform(markCursor)
	if in.Value() == "" {
		in.Cursor.Style = dim.Transform(markCursor)
	}
}

func (a *ask) glyphPrompt(glyph string) {
	a.input.SetPromptFunc(3, func(line int) string { // the glyph spans two cells, plus a space
		if line == 0 {
			return glyph + "  "
		}
		return "   "
	})
}

// openText: text alone: no skills, no images.
func (m *model) openText(heading, placeholder string, submit func(string) tea.Cmd) tea.Cmd {
	m.ask = &ask{heading: heading, input: promptInput(placeholder), sel: -1, submit: submit, plain: true}
	return m.ask.input.Focus()
}

func promptInput(placeholder string) textarea.Model {
	// alt+enter breaks a line: kitty sends it for shift+enter in deck.
	in := textarea.New()
	in.SetPromptFunc(2, func(line int) string {
		if line == 0 {
			return "❯ "
		}
		return "  "
	})
	in.ShowLineNumbers = false
	in.Placeholder = placeholder
	in.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("alt+enter", "shift+enter"))
	in.KeyMap.WordForward = key.NewBinding(key.WithKeys("alt+right", "ctrl+right", "alt+f"))
	in.KeyMap.WordBackward = key.NewBinding(key.WithKeys("alt+left", "ctrl+left", "alt+b"))
	in.FocusedStyle.CursorLine = lipgloss.NewStyle()
	in.FocusedStyle.Prompt = plain()
	in.FocusedStyle.Placeholder, in.BlurredStyle.Placeholder = dim, dim
	in.Cursor.SetMode(cursor.CursorStatic)
	in.Cursor.Style = plain().Transform(markCursor)
	in.SetWidth(80)
	in.SetHeight(1)
	return in
}

// askMsg: an answer for the prompt. Dropped once another prompt, or none, is
// open: a slow answer to an earlier one.
type askMsg struct {
	to  *ask
	msg tea.Msg
}

// shown: the skills matching a /word, the named one first. None for a prompt.
func (a *ask) shown() []skill {
	v := a.input.Value()
	if v == "" || a.bash || a.recalled() {
		return nil
	}
	if !strings.HasPrefix(v, "/") || strings.ContainsAny(v, " \t\n") {
		return nil
	}
	word := strings.ToLower(strings.TrimPrefix(v, "/"))
	var out []skill
	for _, s := range a.skills {
		if strings.Contains(strings.ToLower(s.name), word) || slices.ContainsFunc(s.aliases, func(n string) bool { return strings.HasPrefix(n, word) }) {
			out = append(out, s)
		}
	}
	rank := func(s skill) int {
		switch name := strings.ToLower(s.name); {
		case name == word:
			return 0
		case slices.Contains(s.aliases, word):
			return 1
		case strings.HasPrefix(name, word):
			return 2
		}
		return 3
	}
	slices.SortStableFunc(out, func(a, b skill) int { return rank(a) - rank(b) })
	return out
}

// unaliased: text, its command by its own name (/new: /clear), as its
// transcript will have it.
func (a *ask) unaliased(text string) string {
	word, args, spaced := strings.Cut(text, " ")
	name, ok := strings.CutPrefix(word, "/")
	if !ok || slices.ContainsFunc(a.skills, func(s skill) bool { return s.name == name }) {
		return text
	}
	i := slices.IndexFunc(a.skills, func(s skill) bool { return slices.Contains(s.aliases, name) })
	if i < 0 {
		return text
	}
	if spaced {
		args = " " + args
	}
	return "/" + a.skills[i].name + args
}

func (m *model) askKey(msg tea.KeyMsg) tea.Cmd {
	a := m.ask
	shown := a.shown()
	if a.mentionKey(msg) || a.emojiKey(msg) {
		return nil
	}
	if a.bashKey(msg) {
		return nil
	}
	switch msg.String() {
	case "shift+tab": // its agent's next mode, as in Claude Code
		if a.pane {
			return m.nextMode(a.session)
		}
		return nil
	case "esc":
		if a.pane {
			m.closeInline()
			return nil
		}
		m.keepTalkDraft(a)
		m.keepLeft(a)
		m.closeTalkBox(a)
		m.ask = nil
		return nil
	case "pgup", "pgdown": // inline: the transcript above scrolled, half the room
		if a.pane || a.talk != nil {
			m.detailScroll(msg.String() == "pgup", max(m.listHeight()/2, 1))
			return nil
		}
	case "ctrl+v": // an image, else text. Text alone: the input's own.
		if !a.plain {
			return func() tea.Msg { return askMsg{a, pasteImage()} }
		}
	case "down", "ctrl+n":
		if len(shown) > 0 {
			a.sel = min(a.sel+1, len(shown)-1)
			return nil
		}
		if a.pane && msg.String() == "ctrl+n" {
			m.recall(a, -1)
			return nil
		}
	case "up", "ctrl+p":
		if len(shown) > 0 {
			a.sel = max(a.sel-1, -1)
			return nil
		}
		if a.pane && msg.String() == "ctrl+p" {
			m.recall(a, 1)
			return nil
		}
	case "tab", "enter":
		// The skill picked: tab types it in, to add arguments; enter sends
		// it as is.
		picked := ""
		if a.sel >= 0 && a.sel < len(shown) {
			picked = "/" + shown[a.sel].name
		}
		if msg.String() == "tab" {
			if picked != "" {
				a.input.SetValue(picked + " ")
				a.input.CursorEnd()
				a.sel = -1
			}
			return nil
		}
		text := cmp.Or(picked, strings.TrimSpace(a.input.Value()))
		if text == "" && !a.empty {
			return nil
		}
		if what, value, ok := setting(text); ok && a.pane && agents.InDaemon(a.session) {
			a.input.SetValue("")
			m.closeInline()
			switch what {
			case "mcp":
				return m.mcpSaid(m.selected(), value)
			case "cost", "usage":
				return m.askCost(m.selected())
			}
			if value != "" {
				return m.setAgent(a.session, what, value, value)
			}
			return m.settle(m.selected(), what)
		}
		m.ask = nil
		m.dropTalkDraft(a)
		delete(m.leftTexts, a.leftKey)
		if a.back {
			m.detailFull = false
		}
		if a.pane {
			a.input.SetValue(a.marked(text))
		}
		if a.live != nil {
			pieces := a.pieces(text)
			if a.bash {
				pieces = append([]piece{{text: "!", typed: true}}, pieces...)
			}
			return a.live(pieces)
		}
		return a.submit(a.inline(text))
	}
	cmd := a.update(msg)
	if msg.Type == tea.KeyRunes && strings.HasSuffix(string(msg.Runes), ":") {
		a.emojiClosed()
	}
	a.pickFirst()
	return cmd
}

// pickFirst: a typed /word's first match, for tab or enter.
func (a *ask) pickFirst() {
	a.sel = -1
	if strings.HasPrefix(a.input.Value(), "/") && len(a.shown()) > 0 {
		a.sel = 0
	}
}

// update: msg to the input, at its tallest: a line break at one line tall
// scrolled its first line out. Then fit.
func (a *ask) update(msg tea.Msg) tea.Cmd {
	a.input.SetHeight(promptLines)
	var cmd tea.Cmd
	a.input, cmd = a.input.Update(msg)
	a.fit()
	return cmd
}

func (a *ask) hint() string {
	name, ok := strings.CutPrefix(strings.TrimSuffix(a.input.Value(), " "), "/")
	if !ok || a.bash {
		return ""
	}
	for _, s := range a.skills {
		if s.name == name {
			return s.hint
		}
	}
	return ""
}

// inputLines: the skill's hint after the input, dimmed.
func (a *ask) inputLines() []string {
	lines := strings.Split(a.input.View(), "\n")
	hint := a.hint()
	if hint == "" {
		return lines
	}
	wide, typed := w(lines[0]), strings.TrimSuffix(a.input.Value(), " ")+" "
	at := wide - a.input.Width() + w(typed)
	if at < wide {
		lines[0] = pad(ansi.Truncate(lines[0], at, "")+dim.Render(cut(hint, wide-at)), wide)
	}
	return lines
}

const promptLines = 10

func (a *ask) fit() { fit(&a.input, &a.fitted) }

// fit: as tall as its text; fitted: the text last fitted
func fit(in *textarea.Model, fitted *string) {
	room := max(in.Width(), 1)
	rows := 0
	for _, l := range strings.Split(in.Value(), "\n") {
		rows += wrappedRows(l, room)
	}
	in.SetHeight(min(max(rows, 1), promptLines))
	// A paste: the textarea scrolls over what it last drew, so the cursor
	// may stay out of sight. Draw first, then a no-op Update scrolls to it.
	if v := in.Value(); v != *fitted {
		*fitted = v
		in.View()
		*in, _ = in.Update(nil)
	}
}

// wrappedRows: as the textarea wraps it. A line filling its last row takes one
// more, for the cursor.
func wrappedRows(line string, width int) int {
	rows, row, word, spaces := 1, 0, 0, 0
	for _, r := range line {
		if unicode.IsSpace(r) {
			spaces++
		} else {
			word += w(string(r))
		}
		switch {
		case spaces > 0:
			if row+word+spaces > width {
				rows++
				row = 0
			}
			row, word, spaces = row+word+spaces, 0, 0
		case word > 0 && word+w(string(r)) > width:
			if row > 0 {
				rows++
			}
			row, word = word, 0
		}
	}
	if row+word+spaces >= width {
		rows++
	}
	return rows
}

func (m *model) confirmKey(msg tea.KeyMsg) tea.Cmd {
	c := m.confirm
	if c.yes == "" {
		m.confirm = nil
		return nil
	}
	switch msg.String() {
	case "y":
		m.confirm = nil
		return c.onYes()
	case "n", "esc", "q":
		m.confirm = nil
		if c.onNo != nil {
			c.onNo()
		}
	default:
		for _, o := range c.or {
			if msg.String() == o.key {
				m.confirm = nil
				return o.do()
			}
		}
	}
	return nil
}

const confirmBodyLines = 4

func (m *model) viewConfirm(width int) string {
	c := m.confirm
	key := accent.Bold(true).Render
	question := bold.Render(c.yes+"?") + "  " + dim.Render("(") + key("y") + dim.Render(")es / ")
	for _, o := range c.or {
		question += dim.Render("(") + key(o.key) + dim.Render(")"+strings.TrimPrefix(o.word, o.key)+" / ")
	}
	question += dim.Render("(") + key("n") + dim.Render(")o")
	if c.yes == "" {
		question = ""
	}
	inner := min(width-8, cmp.Or(c.most, 70))
	if len(c.said) == 0 {
		need := max(w(c.title), w(question))
		for _, l := range c.lines {
			need = max(need, w(l))
		}
		inner = min(inner, need)
	}
	lines := []string{c.title, ""}
	for _, l := range c.lines {
		lines = append(lines, wrap(l, inner, plain())...)
	}
	for _, s := range c.said {
		said := saidLines(s, inner-4, m.now, confirmBodyLines)
		if len(said) > 1 {
			said = slices.Insert(said, 1, cardRule)
		}
		lines = append(lines, cardBox(said, inner)...)
	}
	if question != "" {
		lines = append(lines, "", question)
	}
	return lipgloss.NewStyle().Padding(1, 3).Width(inner + 6).Render(strings.Join(lines, "\n"))
}

// skillsShown: the skills listed at once; ↓/↑ scroll to the rest.
const skillsShown = 6

func (m *model) viewAsk(width, height int) string {
	a := m.ask
	inner := min(width-8, 96)
	a.input.SetWidth(max(inner-4, 1))
	a.fit()
	found := a.mentions()
	var listed []string
	switch picks := a.emojiPicks(); {
	case len(found) > 0:
		listed = a.mentionLines(found, inner-4)[1:]
	case len(picks) > 0:
		listed = a.emojiLines(picks, inner-4)[1:]
	default:
		listed = a.skillLines(inner - 4)
	}
	if len(listed) > 0 {
		listed = cardBox(listed, inner)
	}
	// Lists under the input: their room is kept, so the box stays centered.
	room := 0
	if !a.plain {
		room = 2 + skillsShown
	}
	if a.people != nil {
		room = max(room, 2+mentionsShown)
	}
	a.styleCursor()
	heading := a.lead + bold.Render(a.heading)
	head := cardBox([]string{cut(heading, max(inner-4, 1))}, inner)[:2]
	rule := cardLine.Render("├" + strings.Repeat("─", max(inner-2, 1)) + "┤")
	input := cardBox(a.inputLines(), inner)[1:]
	lines := append(append(head, rule), input...)
	under := len(lines)
	lines = append(lines, listed...)
	for len(lines) < under+room {
		lines = append(lines, "")
	}
	if pad := min(room, height-2-len(lines)); pad > 0 {
		lines = append(make([]string, pad), lines...)
	}
	return lipgloss.NewStyle().Padding(1, 3).Width(inner + 8).Render(strings.Join(lines, "\n"))
}

func (a *ask) skillLines(width int) []string {
	shown := a.shown()
	if len(shown) == 0 {
		return nil
	}
	longest := 0
	for _, s := range shown {
		longest = max(longest, w(s.name)+1)
	}
	var lines []string
	from := max(0, a.sel-(skillsShown-1))
	for i := from; i < min(len(shown), from+skillsShown); i++ {
		s := shown[i]
		name := pad("/"+s.name, longest) // no mark before it: the shaded row shows the cursor
		if i == a.sel {
			name = accent.Render(name)
		}
		line := name + "  " + dim.Render(cut(s.description, max(width-longest-2, 1)))
		if i == a.sel {
			line = shade(line, width, cursorRow)
		}
		lines = append(lines, line)
	}
	return lines
}
