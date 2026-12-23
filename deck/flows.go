package main

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

// The keys asking something first: m (the merge queue), x (close an
// agent), i (prompt an agent), I (a new agent, its project picked). Their
// dialogs live here, in the window: a confirmation (confirm), a prompt
// with the skills it can call (ask)

// A confirmation: y confirms, n (esc, q) cancels; Enter does nothing
type confirm struct {
	about string // the row it's about (its syncKey): closed once it's gone (see dropStale)
	title string // styled (see headed)
	lines []string
	said  []said // drawn in cards under them (see saidLines)
	yes   string // what y does, asked as a question ("": nothing asked, only told: any key closes it)
	onYes func() tea.Cmd
	or    []confirmOr // what else its keys do, told between y and n
}

// confirmOr: one more answer to a confirmation: its key (word's first
// letter, told so), what it does
type confirmOr struct {
	key, word string
	do        func() tea.Cmd
}

type skill struct {
	name, description string
	hint              string // what it takes ("[pr-number]"; "": not told)
}

// A prompt for an agent: what's typed, or one of the skills it can call
// (/name), picked from the list under the input
type ask struct {
	// Inline (pane): in the Agent tab of the row (its key) whose agent's
	// (session) it is, not a dialog (see inline.go); opened for it in a
	// narrow window, the details full (back: to the list once closed)
	pane         bool
	session, row string
	back         bool
	heading      string
	lead         string         // before its heading, styled (dimmed, see openAgentAsk)
	input        textarea.Model // a line, growing with what's typed (see fit)
	skills       []skill
	told         bool                      // (those its agent told: see commandsMsg)
	dir          string                    // where its agent starts (its skills: see skillsIn)
	sel          int                       // the skill picked, -1: none
	submit       func(text string) tea.Cmd // its images as "(image: <path>)" (see inline)
	images       []string                  // pasted, [Image #n] the nth (see images.go)
	fitted       string                    // what the input held when last fit (see fit)
	// To an agent at work: what to send instead, cut at its images (see
	// pieces)
	live  func(pieces []piece) tea.Cmd
	plain bool // text alone (see openText)
	bash  bool // inline, a shell command (see bashKey): ! typed first, as Claude Code's
	// Inline: the rows its box took, unfocused, as it opened (see
	// agentBox): kept, what it grows by drawn over (see paneBody)
	reserved int
	// My prompts to its agent, gone back to (ctrl+p, see history.go)
	past  history
	empty bool // Enter sending it empty too (else: nothing done)
	// ctrl+c: what it's on dropped with it (my note cleared, see annotate):
	// what's told ("Note cleared"), its undo (ctrl+z, see undoDiscard)
	dropped func() (string, func())
	// In comment mode's tab, under a comment or in its place (a reply,
	// an edit: see talkbox.go), not a dialog; nil: a dialog
	talk *talkBox
	// Where it was, before it had to be a dialog (see ask.box)
	wasIn *talkBox
	// A comment's: who it can mention, asked once needed (folks: as told),
	// the match picked, the @word it's for (see mentions), the one whose
	// list esc closed (see mentionAt)
	people      func() []person
	folks       []person
	mentionSel  int
	mentionQ    string
	mentionShut string
	// The emojis listed as a :word's typed (see emoji.go): the one picked,
	// the :word they're for, the one whose list esc closed
	emojiSel          int
	emojiQ, emojiShut string
}

type (
	// An operation on a row over (in the background, see workOn): what
	// to say, the trackers to rerun (each with its arguments, space
	// separated)
	doneMsg struct {
		note   string
		failed bool
		undo   func() // failed: what to put back (see postReview)
		rerun  []string
		// The row it was about (see syncKey): the rerun refreshes it
		// alone, at once (whatever refresh is under way: the trackers' locks
		// run it after theirs), marked until it's over (see syncing), no
		// refresh told
		key string
		// What was saved, on that row at once: until its rerun ends (see
		// setRows)
		edit func(*board.Row)
	}
	concernsMsg struct {
		row      *board.Row
		concerns []string
	}
	skillsMsg []skill
	// commandsMsg: all an agent can be told, as it says itself: its skills
	// among them, those from the disk no more
	commandsMsg []skill
)

// syncKey: what a row's work is about, whichever row shows it: a ticket
// (its stages' view's row and its projects' view's alike), else the row
func syncKey(r *board.Row) string {
	if r.Ticket != nil {
		return "ticket:" + r.Ticket.ID
	}
	return r.Key
}

// workOn runs op, about r's row, in the background: the loading bar on
// the row meanwhile (on every row showing what it's about, see syncKey),
// then through its rerun (see doneMsg.key), nothing in the status line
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

// hold marks a row being worked on (see syncing), release once that's over
func (m *model) hold(key string) {
	if m.syncing == nil {
		m.syncing = map[string]int{}
	}
	m.syncing[key]++
}

func (m *model) release(key string) {
	if m.syncing[key] == 0 { // (not held)
		return
	}
	if m.syncing[key]--; m.syncing[key] <= 0 {
		delete(m.syncing, key)
	}
}

// busyOn: r's row worked on already (see workOn): said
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

// merge: queue one of my pull requests (asking first when there's a concern),
// or dequeue it. The others: their page at the merge box, as GitHub's API
// only queues ready ones (s's picker, see prStatus)
func (m *model) merge(r *board.Row) tea.Cmd {
	switch {
	case r.Merge != nil && r.Merge.Queue != "page" && m.busyOn(r):
	case r.Merge == nil:
		m.say("The merge queue is for my open pull requests")
	case r.Merge.Queue == "page":
		return m.browse(r.URL, r.URL+"#issue-comment-box") // the one on it already, as it is
	case r.Merge.Queue == "out":
		g := r.Merge
		return m.workOn(r, func() tea.Msg {
			out, err := m.sh("queue_concerns", cmp.Or(g.CI, "-"), cmp.Or(g.Review, "-"), cmp.Or(g.State, "-"), itoa(g.Threads),
				itoa(g.Comments), r.Repo, itoa(r.Number), cmp.Or(g.Teams, "-"))
			if err != nil { // (what's in its way unknown: not queued blind)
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
	// Only it, asked for again: the others haven't moved
	rerun := []string{"merge-queue --pr " + pr}
	return m.workOn(r, func() tea.Msg {
		out, err := m.sh("toggle_queue", r.Repo, itoa(r.Number), queue)
		switch {
		case err != nil && queue == "in":
			return doneMsg{note: pr + ": not removed from the merge queue: " + err.Error(), failed: true}
		case err != nil:
			return doneMsg{note: pr + ": not added to the merge queue: " + err.Error(), failed: true}
		case queue == "in":
			return doneMsg{note: pr + " left the merge queue", rerun: rerun}
		}
		return doneMsg{note: "Merge when ready: " + pr + ". " + out, rerun: rerun}
	})
}

// The concerns are in: none, queue it; else ask
func (m *model) concerns(r *board.Row, concerns []string) tea.Cmd {
	if len(concerns) == 0 {
		return m.toggleQueue(r, "out")
	}
	if m.dialogOpen(fmt.Sprintf("#%d's check before queueing", r.Number)) {
		return nil
	}
	// The comments (see github.Excerpt): JSON lines, in cards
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

// dialogOpen: a dialog open already (a confirmation, a prompt, a picker),
// one answered late (a list read, a check) not to replace it: told (what,
// ready), dropped, its key to press again
// rowKey: r's syncKey, "" for none
func rowKey(r *board.Row) string {
	if r == nil {
		return ""
	}
	return syncKey(r)
}

// dropStale: a confirmation, a picker about a row no longer listed (merged,
// closed, gone since it opened) closed, so so: y, enter would act on what
// it was. A prompt stays (what's typed in it: not lost)
func (m *model) dropStale() {
	listed := map[string]bool{}
	for _, r := range m.rows {
		listed[syncKey(r)] = true
	}
	gone := m.confirm != nil && m.confirm.about != "" && !listed[m.confirm.about] ||
		m.picker != nil && m.picker.about != "" && !listed[m.picker.about]
	if gone {
		m.confirm, m.picker = nil, nil
		m.warn("Its row gone meanwhile (merged, closed): the dialog closed, nothing done")
	}
}

func (m *model) dialogOpen(what string) bool {
	if m.confirm == nil && m.ask == nil && m.picker == nil {
		return false
	}
	m.say("%s: ready, another dialog open meanwhile (press its key again once closed)", what)
	return true
}

// x: closes the agent on the row, once confirmed: its harness stopped (see
// agent_stop)
func (m *model) stop(r *board.Row) tea.Cmd {
	if r.Session == "" && m.eggFor(r) == eggFailed { // why one wasn't started: dismissed
		if err := m.dismiss(unspawnedKey(r)); err != nil {
			m.warn("%s: not dismissed: %v", r.Label(), err)
			return nil
		}
		m.unspawned = m.readUnspawned()
		m.say("%s: dismissed", r.Label())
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
			return doneMsg{note: "Closed the agent on " + name}
		})
	}}
	return nil
}

// adopt: T: the agent on r, one in a terminal, taken over, once confirmed:
// stopped there, its session resumed by deck's daemon (see deck agentd adopt)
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

// restart: R: the agent on r, one of the daemon's, restarted, once
// confirmed: its session resumed, on its harness as it's installed now (see
// deck agentd restart). At work: not, it'd be lost
func (m *model) restart(r *board.Row) tea.Cmd {
	switch {
	case r.Session == "":
		m.say("No agent there")
		return nil
	case !agents.InDaemon(r.Session):
		m.say("Its agent is in a terminal: restart it there (T: take it over)")
		return nil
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

// i: a prompt for the agent on the row (once its turn is over), else a new
// agent on that first prompt: on its pull request, else in its worktree,
// else in its repository. Where it goes (the agent on it, whether it's
// free, the clone): found off the loop (see promptPlan), then asked
func (m *model) prompt(r *board.Row) tea.Cmd {
	if r.Session == "" && r.Issue != nil {
		return m.promptIssue(r)
	}
	if r.Session == "" && r.Ticket != nil {
		return m.promptTicket(r)
	}
	task, repo := r.Task, detailRow(r).Repo // a checkout of it: it
	pr := repo + "#" + itoa(detailRow(r).Number)
	sh := m.sh
	return func() tea.Msg {
		p := promptPlan{row: r, session: r.Session}
		// Checked out: there; else the agent on it, wherever it works
		if p.session == "" && task != "" && r.At == "" {
			var err error
			if p.session, err = sh("pr_agent", pr); err != nil { // (the agents unknown: not one more on it blind)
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
			// One starting already: agent-pr tells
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

// promptPlan: where s's prompt goes, for row: the agent on it (session;
// busy: why it can't take one), else a new agent (spawning: one starting
// already), working in dir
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
	if !(p.session == "" && task != "" && p.spawning) && m.dialogOpen("The prompt") { // (spawning: no dialog)
		return nil
	}
	var at []string
	if r.At != "" {
		at = []string{"--in", r.At}
	}
	if session := p.session; session != "" {
		if m.inTerminal(session) {
			return nil
		}
		sel := m.selected()
		here := sel != nil && sel.Key == r.Key // (still the row shown: inline, in its Agent tab)
		if !freeEnough(p.busy) || p.busy != "" && !here {
			m.warn("The agent is %s (see its Agent tab)", p.busy)
			return nil
		}
		if here { // (at work: queued)
			return m.openInline(r, session, p.dir, p.busy != "")
		}
		on, what := "", r.Label()
		if task != "" {
			on, what = " on "+pr, pr
		}
		cmd := m.openAgentAsk("agent on ", what, p.dir, nil) // (as a new agent's: its glyph, its heading)
		m.ask.live = func(pieces []piece) tea.Cmd {
			return m.workOn(r, func() tea.Msg {
				if err := m.sendPieces(session, pieces); err != nil {
					return doneMsg{note: "Not sent to the agent: " + err.Error(), failed: true}
				}
				return doneMsg{note: "Sent to the agent" + on}
			})
		}
		return cmd
	}

	switch {
	case task != "" && p.spawning:
		return m.agentFor(r, repo, number, "--prompt", "")
	case task != "":
		return m.openAgentAsk("agent on ", pr, p.dir, func(text string) tea.Cmd {
			m.say("An agent on %s, on your prompt", pr)
			return m.agentFor(r, repo, number, append([]string{"--prompt", text}, at...)...)
		})
	case r.Dir != "" && dirExists(r.Dir):
		// Local work checked out: right there (see
		// AGENT_IN_PLACE in agent-spawn)
		return m.openAgentAsk("agent in ", filepath.Base(r.Dir), r.Dir, func(text string) tea.Cmd {
			m.run([]string{"AGENT_DIR=" + r.Dir, "AGENT_IN_PLACE=yes"}, "agent-spawn", text)
			m.say("An agent in %s", filepath.Base(r.Dir))
			m.spawnFor(r, text)
			return nil
		})
	case r.Home != "":
		home := p.dir
		return m.openAgentAsk("agent in ", filepath.Base(home), home, func(text string) tea.Cmd {
			m.run([]string{"AGENT_DIR=" + home}, "agent-spawn", text)
			m.say("An agent in %s", filepath.Base(home))
			return nil
		})
	}
	m.say("No pull request nor repository to start an agent on there")
	return nil
}

// I: a new agent in the current project (~/.project), on a first prompt,
// whatever the row: as rofi-search's ai (agent-spawn goes there by itself)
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
		m.say("An agent in %s", name)
		return nil
	})
}

// sendPieces: a prompt to an agent, at work or not: its text (each image's
// mark in it) and images at once; a shell command (its ! typed): the daemon's to run
func (m *model) sendPieces(session string, pieces []piece) error {
	args, text, fn := []string{session, ""}, "", "agent_prompt"
	for _, p := range pieces {
		switch {
		case p.typed:
			fn = "agent_shell"
		case p.image:
			args = append(args, p.text)
			text += fmt.Sprintf("[Image #%d]", len(args)-2) // (where it was, told as Claude Code does: its own number, in the order they're sent)
		default:
			text += p.text
		}
	}
	args[1] = strings.TrimSpace(text)
	_, err := m.sh(fn, args...)
	return err
}

// inTerminal: whether session's agent is in a terminal, told nothing from
// here: said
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
				skills = append(skills, skill{name, desc, hint})
			}
		}
		return askMsg{a, skillsMsg(skills)}
	})
}

// headed: a dialog's title (a picker's, a confirm's; a prompt's, see
// ask.lead): lead dimmed (what it is), subject bold (what it's on), more
// after them as styled (" · 2 drafts", dimmed): verdict on #4120
func headed(lead, subject string, more ...string) string {
	out := dim.Render(lead)
	if subject != "" {
		out += bold.Render(subject)
	}
	return out + strings.Join(more, "")
}

// openAgentAsk: a prompt for an agent, a new one's first (see openAsk),
// its heading lead dimmed before what it's for, gAgents before its first
// line in place of ❯
func (m *model) openAgentAsk(lead, heading, dir string, submit func(string) tea.Cmd) tea.Cmd {
	cmd := m.openAsk(heading, dir, submit)
	m.ask.lead = dim.Render(lead)
	m.ask.glyphPrompt(gAgents)
	return cmd
}

// glyphPrompt: glyph before a's first line in place of ❯ (gAgents: a
// prompt for an agent; gComment: a comment, as the Discussion tab's box)
func (a *ask) glyphPrompt(glyph string) {
	a.input.SetPromptFunc(3, func(line int) string { // (two cells wide, a space more: as a comment box's, see boxIn)
		if line == 0 {
			return glyph + "  "
		}
		return "   "
	})
}

// openText: the prompt for text alone (a comment: no skills, no images,
// ctrl+v pasting text), submit given it
func (m *model) openText(heading, placeholder string, submit func(string) tea.Cmd) tea.Cmd {
	m.ask = &ask{heading: heading, input: promptInput(placeholder), sel: -1, submit: submit, plain: true}
	return m.ask.input.Focus()
}

// promptInput: a prompt's input, placeholder in it while empty
func promptInput(placeholder string) textarea.Model {
	// ❯ before its first line, as Claude Code's prompt; a line break on
	// alt+enter (kitty sends it for shift+enter in deck, see keymaps.conf),
	// Enter sending it; ctrl+left/right across words, as in the filters
	// (textinput's own keys); no line highlighted, no numbers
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
	// The terminal's cursor, not a block (see cursor.go)
	in.Cursor.SetMode(cursor.CursorStatic)
	in.Cursor.Style = plain().Transform(markCursor)
	in.SetWidth(80)
	in.SetHeight(1)
	return in
}

// askMsg: msg, for the prompt to (dropped once another one, or none, is
// open: a slow answer to an earlier prompt)
type askMsg struct {
	to  *ask
	msg tea.Msg
}

// The skills the list shows: all of them while nothing is typed, those
// matching a single /word as it's typed (the one named so first, then those
// starting so: enter runs the first), none once it's a prompt
func (a *ask) shown() []skill {
	v := a.input.Value()
	if v == "" || a.bash || a.recalled() { // (once / is typed; a shell command, a prompt gone back to: none)
		return nil
	}
	if v != "" && (!strings.HasPrefix(v, "/") || strings.ContainsAny(v, " \t\n")) {
		return nil
	}
	word := strings.ToLower(strings.TrimPrefix(v, "/"))
	var out []skill
	for _, s := range a.skills {
		if strings.Contains(strings.ToLower(s.name), word) {
			out = append(out, s)
		}
	}
	rank := func(s skill) int {
		switch name := strings.ToLower(s.name); {
		case name == word:
			return 0
		case strings.HasPrefix(name, word):
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(a, b skill) int { return rank(a) - rank(b) })
	return out
}

func (m *model) askKey(msg tea.KeyMsg) tea.Cmd {
	a := m.ask
	shown := a.shown()
	if a.mentionKey(msg) || a.emojiKey(msg) { // (the people to mention listed: see mention.go; the emojis, emoji.go)
		return nil
	}
	if a.bashKey(msg) { // (! first: a shell command, see inline.go)
		return nil
	}
	switch msg.String() {
	case "shift+tab": // its agent's next mode (see settle.go), as in Claude Code
		if a.pane {
			return m.nextMode(a.session)
		}
		return nil
	case "esc":
		if a.pane { // (what's typed kept, see closeInline)
			m.closeInline()
			return nil
		}
		m.keepTalkDraft(a) // (comment mode's box: what's typed kept, see talkbox.go)
		m.closeTalkBox(a)
		m.ask = nil
		return nil
	case "pgup", "pgdown": // inline: the transcript above scrolled, half the room (a comment's box: its tab)
		if a.pane || a.talk != nil {
			for range max(m.listHeight()/2, 1) {
				if msg.String() == "pgup" {
					m.detailUp()
				} else {
					m.detailDown()
				}
			}
			return nil
		}
	case "ctrl+v": // an image, else text (see pasteImage); text alone: the input's own
		if !a.plain {
			return func() tea.Msg { return askMsg{a, pasteImage()} }
		}
	// The skills, while listed; else the prompt's lines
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
		// The skill picked: tab types it in, to add arguments; enter
		// sends it as is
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
		if what, value, ok := setting(text); ok && a.pane && agents.InDaemon(a.session) { // (picked here, or said)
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
		if a.back {
			m.detailFull = false
		}
		if a.pane { // (what it shows pending: what's sent, a skill picked too, a shell command after its !)
			a.input.SetValue(a.marked(text))
		}
		if a.live != nil {
			pieces := a.pieces(text)
			if a.bash { // (its ! typed, as a key: see sendPieces)
				pieces = append([]piece{{text: "!", typed: true}}, pieces...)
			}
			return a.live(pieces)
		}
		return a.submit(a.inline(text))
	}
	cmd := a.update(msg)
	if msg.Type == tea.KeyRunes && strings.HasSuffix(string(msg.Runes), ":") { // (a :name: typed whole: its emoji)
		a.emojiClosed()
	}
	a.pickFirst()
	return cmd
}

// pickFirst: a /word typed: its first match picked, for tab or enter to
// take; none else
func (a *ask) pickFirst() {
	a.sel = -1
	if strings.HasPrefix(a.input.Value(), "/") && len(a.shown()) > 0 {
		a.sel = 0
	}
}

// update: msg to the input, at its tallest (it scrolls to keep its cursor
// in sight, a line break at one line tall scrolled its first one out:
// growing it after keeps that), then fit to what it holds
func (a *ask) update(msg tea.Msg) tea.Cmd {
	a.input.SetHeight(promptLines)
	var cmd tea.Cmd
	a.input, cmd = a.input.Update(msg)
	a.fit()
	return cmd
}

// hint: what the skill typed whole (or picked: tab) takes, nothing after
// it yet ("": none, or not told)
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

// inputLines: the input as drawn, its skill's hint after it, dimmed as a
// placeholder is (from the cursor's cell on; a space first, none typed)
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

// promptLines: the prompt's height at most (it scrolls past)
const promptLines = 10

// fit: the input as tall as what it holds, wrapped (promptLines at most)
func (a *ask) fit() {
	room := max(a.input.Width(), 1)
	rows := 0
	for _, l := range strings.Split(a.input.Value(), "\n") {
		rows += wrappedRows(l, room)
	}
	a.input.SetHeight(min(max(rows, 1), promptLines))
	// Its text changed (a paste, say): scrolled to the cursor. The
	// textarea scrolls to it as it takes a key, but over what it last
	// drew (a line, before the paste), so it can't: past its rows, the
	// cursor out of sight till the next key. Drawn first (its content
	// what it holds now), then a no-op Update (which ends by scrolling
	// to the cursor, see textarea's repositionView)
	if v := a.input.Value(); v != a.fitted {
		a.fitted = v
		a.input.View()
		a.input, _ = a.input.Update(nil)
	}
}

// wrappedRows: the rows the textarea wraps line over at width, word by
// word, a word too long for a row broken (as its wrap, unexported, does:
// a line filling its last row exactly takes one more, for the cursor)
func wrappedRows(line string, width int) int {
	rows, row, word, spaces := 1, 0, 0, 0 // row, word: their widths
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
	// y, else n (or esc, q); nothing else answers (no Enter going through)
	switch msg.String() {
	case "y":
		m.confirm = nil
		return c.onYes()
	case "n", "esc", "q":
		m.confirm = nil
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

// confirmBodyLines: the body lines a comment's card shows at most, in a
// confirmation
const confirmBodyLines = 4

func (m *model) viewConfirm(width int) string {
	c := m.confirm
	// As wide as it needs (a comment's card: all its room), at most 70:
	// centered, no room on its right
	key := accent.Bold(true).Render
	question := bold.Render(c.yes+"?") + "  " + dim.Render("(") + key("y") + dim.Render(")es / ")
	for _, o := range c.or {
		question += dim.Render("(") + key(o.key) + dim.Render(")"+strings.TrimPrefix(o.word, o.key)+" / ")
	}
	question += dim.Render("(") + key("n") + dim.Render(")o")
	if c.yes == "" {
		question = ""
	}
	inner := min(width-8, 70)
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
		if len(said) > 1 { // (its head ruled off, as the Discussion tab's cards, see discussionStops)
			said = slices.Insert(said, 1, cardRule)
		}
		lines = append(lines, cardBox(said, inner)...)
	}
	// The question, then its keys: y, n in the accent
	if question != "" {
		lines = append(lines, "", question)
	}
	// No frame around it (as the prompt): the room it takes, padded
	return lipgloss.NewStyle().Padding(1, 3).Width(inner + 6).Render(strings.Join(lines, "\n"))
}

// skillsShown: the skills the prompt lists at once (the others: scrolled
// to, ↓/↑)
const skillsShown = 6

func (m *model) viewAsk(width, height int) string {
	a := m.ask
	inner := min(width-8, 96) // (its cards' width: the input's, 4 less, see cardBox)
	a.input.SetWidth(max(inner-4, 1))
	a.fit()
	found := a.mentions()
	// No keys told (? tells them). Its input in a card, as the Agent
	// tab's inline prompt (see promptCard); what's listed in one too:
	// the people to mention, else the emojis, else the skills (once /
	// is typed), the one picked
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
	// Its lists under the input, growing down, the room they take at most
	// kept there (they come and go as it's typed in, its skills told after
	// it opened: it stays put, centered)
	room := 0
	if !a.plain {
		room = 2 + skillsShown
	}
	if a.people != nil {
		room = max(room, 2+mentionsShown)
	}
	// The cursor on the placeholder's first letter: muted as the rest of it
	a.input.Cursor.Style = plain().Transform(markCursor)
	if a.input.Value() == "" {
		a.input.Cursor.Style = dim.Transform(markCursor)
	}
	heading := a.lead + bold.Render(a.heading)
	// One box: its heading atop, the input under it, a rule between them
	// (as a pane's head over its card); its lists under it
	head := cardBox([]string{cut(heading, max(inner-4, 1))}, inner)[:2]
	rule := cardLine.Render("├" + strings.Repeat("─", max(inner-2, 1)) + "┤")
	input := cardBox(a.inputLines(), inner)[1:]
	lines := append(append(head, rule), input...)
	under := len(lines)
	lines = append(lines, listed...)
	for len(lines) < under+room {
		lines = append(lines, "")
	}
	// The same room kept over it, as much as fits: the box centered, not
	// the box and its room
	if pad := min(room, height-2-len(lines)); pad > 0 {
		lines = append(make([]string, pad), lines...)
	}
	// No frame around it: the room it takes, padded
	return lipgloss.NewStyle().Padding(1, 3).Width(inner + 8).Render(strings.Join(lines, "\n"))
}

// skillLines: the skills listed (once / is typed, see shown), skillsShown
// at most, the one picked among them, width wide; none: nothing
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
		name := pad("/"+s.name, longest) // (no mark before it: its row shaded tells the cursor)
		if i == a.sel {
			name = accent.Render(name)
		}
		line := name + "  " + dim.Render(cut(s.description, max(width-longest-2, 1)))
		if i == a.sel { // (shaded, as the list's)
			line = shade(line, width, cursorRow)
		}
		lines = append(lines, line)
	}
	return lines
}
