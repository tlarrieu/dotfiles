package main

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/source"
)

const (
	tabAgent = iota
	tabChecks
	tabDiscussion
	tabDescription // a pull request's alone
	tabDiff        // a pull request's, local work's (see difftab.go)
	tabCount
)

var tabNames = [tabCount]string{"Agent", "Checks", "Discussion", "Description", "Code"}

type model struct {
	rows     []*board.Row
	visible  []*board.Row
	status   board.Status
	details  map[string]*detail  // the detail tabs' data, by pull request (see detailKey)
	diffs    map[string]*rowDiff // the Code tab's, by row (see diffKey)
	fetching map[string]bool     // those being fetched
	// Details fetched before they're shown (see prefetch.go): whether at all
	// (not in tests, nor the demo), those being so
	prefetch    bool
	prefetching map[string]bool
	// The review queue's merge refs, fetched before r (see prefetchRefs):
	// when each was last, whether one is under way, the queue the cached
	// ones were last pruned to (nil: not yet)
	refsAt     map[string]time.Time
	refsBusy   bool
	refsPruned *string

	width, height  int
	cursor, offset int
	rowLines       []int                // the line each visible row was drawn on, in the list (see viewList)
	shownRows      []int                // the row on each of the list's lines on screen (-1: none), as last drawn
	tabSpots       []tabSpot            // the detail pane's tabs, as last drawn
	picSpots       []picSpot            // the images' lines on screen, the links', as last drawn (see notePics, noteLinks)
	todoSpot       [2]int               // "n need you" on the top line, its columns, as last drawn
	showDone       bool                 // closed tickets shown (h), else hidden
	seen           map[string]seenMark  // when I last looked at each row (see seen.go)
	seenFile       string               // where they're kept ("": not kept)
	seenDirty      bool                 // changed since they were (see flushSeen)
	levelMarks     map[string]levelMark // since when each row needing me has its level (see levels.go)
	levelsFile     string               // where they're kept ("": not kept)
	levelsDirty    bool                 // changed since they were (see flushLevels)
	looking        string               // the row I look at, its key (see look)
	lookSince      time.Time            // when I looked at it before (zero: never)
	hiddenDone     map[string]int       // the closed tickets hidden, by section (see refilter)
	wheelSeq       int                  // the wheel's notches: a fetch once the last one rests (see wheelRest)

	title       string // the window's, as last set (see Update)
	reviewing   bool   // neovim given the terminal (see review.go)
	detailOpen  bool
	detailFull  bool                       // the details across the window, the list hidden (enter, see panes); closed: the split next
	openBefore  bool                       // full: whether the details were shown before (see enterFull)
	sessionBase map[*board.Row]board.Level // the rows needing me for their ticket's agent's session done (see sessions): as the board had them
	tab         int
	scroll      int

	filter    textinput.Model
	filtering bool
	// The view shown (see modes): the stages', the agents' (a): the rows
	// an agent is on alone, in their sections, what each is on under it
	// (see refilter, related), or the projects' (p): the rows by their
	// Linear project (see sectionKey)
	mode mode
	// A key waiting for its second (g: gg, gp; z: zz, za; y: yy), else ""
	chord string
	// A list to pick from, open (a ticket's labels, its project), else nil
	picker *picker
	// The projects' view's changes saved, shown on their rows until
	// linear-projects lists them (see setRows): by row key
	edits map[string]func(*board.Row)
	// Each team's lists (states, labels, members), as Linear tells them, and when
	// (see spaces.go); kept in listsDir too ("": not kept, as in tests)
	lists    map[string]teamList
	listsDir string
	// Where the comments acknowledged are kept (see ack.go; "": nowhere,
	// as in tests)
	ackedFile string
	// When each tracker was last rerun for a row behind its details (see
	// rowBehind): once a minute at most
	caughtUp map[string]time.Time
	// The lists being read behind (see readBehind), by kind/team: one read
	// of each at a time
	listsReading map[string]bool

	spin       spinner.Model
	spinning   bool
	refreshing bool
	// The settings edited while refreshing: refreshed again once over
	refreshAgain bool
	// skillsIn: the skills an agent can call, by the folder it starts in,
	// as told last (a prompt opened there again: listed at once, asked
	// again behind)
	skillsIn map[string][]skill
	cols     colsKept // the list's columns, as wide as they were a while (see settled)
	// gen: bumped by each message but the clock's, the spinner's; the tab
	// shown, its lines as built last (see tabLines)
	gen      int
	tabCache struct {
		key   tabKey
		lines []string
	}
	// The rows being refreshed alone (see doneMsg.key), their reruns under
	// way, the loading bar over their CI and review meanwhile: by row key
	syncing map[string]int
	// The reruns of rows' edits under way, by row key: each edit held on its
	// row (see edits) until the last is over
	editing  map[string]int
	loadedAt time.Time
	now      time.Time

	note       string
	noteFailed bool
	noteUntil  time.Time

	help    bool     // the keys' page (?)
	confirm *confirm // the dialog open, if any (see flows.go)
	ask     *ask

	logs    map[string]*agentLog // agents' transcripts, by session (see agent.go)
	reading map[string]bool      // those being read
	// A check of the shown one's due (see pollMsg)
	pollArmed bool

	sigs  map[string]string    // each row's look, by key: what changed on a reload
	flash map[string]time.Time // rows changed lately, until then
	// Rows an agent was asked for from here (f, s), since then (see
	// spawning)
	spawns map[string]time.Time

	// When deck wrote the settings last (see pinSpaces): the change seen
	// then its own, nothing to refresh
	ownSettings time.Time

	// What runs outside (see actions.go): a script, detached; a shell
	// library's function; the trackers; a browser window jumped to. Tests
	// stub them
	act     func(env []string, name string, args ...string) (exited <-chan struct{}, err error)
	sh      func(fn string, args ...string) (string, error)
	refresh func(trackers ...string) tea.Cmd
	where   func(session string) (path, harness string)      // nil: no transcript read
	focus   func(url string) bool                            // see focusPage
	clip    func(text string) error                          // the clipboard given it (see copyText)
	exec    func(c *exec.Cmd, done tea.ExecCallback) tea.Cmd // a program given the terminal (see review.go)
	// why there's nothing to review in a checkout (see review.go)
	reviewable func(dir string, base bool) string
	// The failing checks' logs, excerpted, by job page; those being read
	// (see checklog.go)
	jobLogs     map[string][]logLine
	readingLogs map[string]bool
	// Sentry issues' latest events, by issue id (see issue.go)
	issues  map[string]*issueEvent
	tickets map[string]*ticketDetail // Linear tickets' details, by id

	// Why agents weren't started (see source.Unspawned), read again as the
	// board reloads and agent-pr ends; dismissed with x
	unspawned     map[string]string
	readUnspawned func() map[string]string
	dismiss       func(pr string) error
}

type (
	clockMsg time.Time
	boardMsg struct {
		rows   []*board.Row
		status board.Status
	}
	// Trackers rerun: those that failed (unreachable, signed out: their
	// last known state kept)
	refreshedMsg struct{ failed []string }
	// The settings edited (see watchSettings): the trackers rerun with them
	settingsMsg struct{}
	// A row refreshed alone (see doneMsg.key): a rerun of its over
	syncedMsg struct {
		key    string
		edit   bool     // the rerun of an edit (see editing)
		failed []string // the trackers that failed (see refreshedMsg)
	}
)

// or: s, else fallback when s is empty
func itoa(n int) string        { return strconv.Itoa(n) }
func lower(s string) string    { return strings.ToLower(s) }
func dirExists(d string) bool  { st, err := os.Stat(d); return err == nil && st.IsDir() }
func clock() tea.Cmd           { return tea.Tick(time.Second, func(t time.Time) tea.Msg { return clockMsg(t) }) }
func (m *model) Init() tea.Cmd { return tea.Batch(clock(), m.warmLists(false)) }

func newModel(rows []*board.Row, status board.Status, filter string) *model {
	f := textinput.New()
	f.Prompt = ""
	f.Placeholder = "filter"
	f.Cursor.SetMode(cursor.CursorHide) // the terminal's instead, see filterPill
	f.SetValue(filter)
	now := time.Now()
	m := &model{
		filter: f, spin: spinner.New(spinner.WithSpinner(spinner.Spinner{Frames: spinFrames, FPS: time.Second / 8}),
			spinner.WithStyle(blue)),
		now: now, details: map[string]*detail{}, sigs: map[string]string{}, flash: map[string]time.Time{}, spawns: map[string]time.Time{},
		logs: map[string]*agentLog{}, reading: map[string]bool{}, fetching: map[string]bool{},
		jobLogs: map[string][]logLine{}, readingLogs: map[string]bool{}, issues: map[string]*issueEvent{},
		tickets: map[string]*ticketDetail{}, hiddenDone: map[string]int{}, seen: map[string]seenMark{},
		act: spawn, sh: source.Shell, refresh: refreshTrackers, where: whereTranscript, focus: focusPage, clip: copyText, exec: tea.ExecProcess, reviewable: gitReviewable,
		readUnspawned: source.Unspawned, dismiss: source.DismissUnspawned,
	}
	m.setRows(rows, status, false)
	return m
}

// What a row looks like, to tell which ones a reload changed
func sig(r *board.Row) string {
	return fmt.Sprintf("%s|%v|%s|%s|%s|%d|%d|%d|%d|%d|%d|%v|%s", r.CI, r.CIRunning, r.Stack, r.Review, r.Agent, r.QueuePos, r.Threads,
		r.Comments, r.Ahead, r.Changed, r.Stage, r.NeedsMe, r.Title)
}

func (m *model) setRows(rows []*board.Row, status board.Status, flash bool) {
	seen := map[string]string{}
	for _, r := range rows {
		s := sig(r)
		if old, ok := m.sigs[r.Key]; flash && old != s {
			m.flash[r.Key] = m.now.Add(3 * time.Second)
			// Its details, fetched before it changed (its CI failing since,
			// say), fetched again: the pane agrees with its row (shown
			// meanwhile, see fetched's stale)
			if d := m.details[detailKey(r)]; ok && d != nil {
				d.stale()
			}
			if d := m.diffs[diffKey(r)]; ok && d != nil {
				d.stale()
			}
			if !ok && r.Group == board.Review {
				m.say("Review requested: %s %s", r.Label(), r.Title)
			}
		}
		seen[r.Key] = s
	}
	m.sigs, m.rows, m.status, m.loadedAt = seen, rows, status, m.now
	for _, r := range rows { // saved, not listed yet
		if edit := m.edits[syncKey(r)]; edit != nil {
			edit(r)
		}
	}
	m.forget()
	m.trackLevels()
	m.refilter()
	m.seedSeen()
	m.dropStale()
}

// forget: what's kept of rows no longer listed (merged, closed, their
// agent gone), as deck runs for days: their details, tickets', issues'
// events, agents' transcripts; the job logs no details tell of; the
// flashes over, the reruns caught up a while ago
func (m *model) forget() {
	details, tickets, issues, sessions := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, r := range m.rows {
		details[detailKey(r)] = true
		if r.Ticket != nil {
			tickets[r.Ticket.ID] = true
		}
		if r.Issue != nil {
			issues[r.Issue.ID] = true
		}
		sessions[r.Session] = true
	}
	pages := map[string]bool{}
	kept := map[string]bool{}
	for _, r := range m.rows {
		kept[diffKey(r)] = true
	}
	for key := range m.diffs { // (their rows gone)
		if !kept[key] && !m.fetching[key] {
			delete(m.diffs, key)
		}
	}
	for key, d := range m.details {
		if !details[key] && !m.fetching[key] {
			delete(m.details, key)
			continue
		}
		for _, c := range d.Checks {
			pages[c.URL] = true
		}
	}
	for page := range m.jobLogs {
		if !pages[page] {
			delete(m.jobLogs, page)
		}
	}
	forget(m.tickets, tickets)
	forget(m.issues, issues)
	forget(m.logs, sessions)
	for key, until := range m.flash {
		if m.now.After(until) {
			delete(m.flash, key)
		}
	}
	for tracker, at := range m.caughtUp {
		if m.now.Sub(at) > time.Minute {
			delete(m.caughtUp, tracker)
		}
	}
}

// forget: kept's entries not listed, gone
func forget[V any](kept map[string]V, listed map[string]bool) {
	for k := range kept {
		if !listed[k] {
			delete(kept, k)
		}
	}
}

func (m *model) selected() *board.Row {
	if m.cursor < 0 || m.cursor >= len(m.visible) {
		return nil
	}
	return m.visible[m.cursor]
}

func (m *model) refilter() {
	keep := ""
	if r := m.selected(); r != nil {
		keep = r.Key
	}
	words := strings.Fields(lower(m.filter.Value()))
	// The rows matching, and the rows they're under (a child alone: under
	// no header shown, it wouldn't be drawn). In the agents' view, those
	// an agent's on alone: each agent's on a row of its own (see
	// board.fold), a child under no header there. The projects' view's
	// rows its own (Linear's projects' tickets), in no other
	// Closed tickets: hidden but with za (counted, by section: see viewList)
	shown := map[*board.Row]bool{}
	clear(m.hiddenDone)
	for _, r := range m.rows {
		ok := (m.mode != agentsMode || r.Agent != "") && (m.mode == projectsMode) == (r.Group == board.Projects) &&
			(m.mode != nextMode || r.NeedsMe)
		for _, w := range words {
			if !strings.Contains(r.Search, w) {
				ok = false
				break
			}
		}
		if ok && !m.showDone && closedTicket(r) {
			m.hiddenDone[m.sectionKey(r)]++
			ok = false
		}
		if m.flat() {
			shown[r] = ok
			continue
		}
		for ; ok && r != nil && !shown[r]; r = r.Parent {
			shown[r] = true
		}
	}
	m.visible = m.visible[:0]
	for _, r := range m.rows {
		if shown[r] {
			m.visible = append(m.visible, r)
		}
	}
	// In the order the sections show (see viewList), each's in its own
	// (the agents' view: in each, what needs me first; the projects': as
	// board.Spaces orders them; the next view: ranked, see ranked)
	if m.mode == nextMode {
		m.ranked(m.visible)
	}
	sort.SliceStable(m.visible, func(i, j int) bool {
		if m.mode == nextMode {
			return false // (ranked)
		}
		a, b := m.visible[i], m.visible[j]
		if m.mode != agentsMode {
			return a.Group < b.Group
		}
		if sa, sb := sectionOf(a.Group), sectionOf(b.Group); sa != sb { // (Sentry's with Plan's)
			return sa < sb
		}
		return agentRank(a.Agent) < agentRank(b.Agent)
	})
	m.cursor = min(m.cursor, max(len(m.visible)-1, 0))
	for i, r := range m.visible {
		if r.Key == keep {
			m.cursor = i
		}
	}
	if r := m.selected(); r == nil || r.Key != keep { // (another row's details: from their top, as move)
		m.scroll = 0
	}
}

// sameIn: the row of view v standing for r ("": none), as space and $ switch to
// it: a ticket's own row there; from a pull request (a checkout of it: its
// own), the ticket under it, else one Linear attaches to it (a merged one's,
// on its own). Between the stages' and agents' views, keys are the same
func (m *model) sameIn(v mode, r *board.Row) string {
	if r == nil || (v == projectsMode) == (r.Group == board.Projects) {
		return ""
	}
	key := func(id string) string {
		if v == projectsMode {
			return "space:" + id
		}
		return board.TicketKey(id)
	}
	if r.Ticket != nil {
		return key(r.Ticket.ID)
	}
	if r.Child && r.Parent != nil {
		r = r.Parent
	}
	if r.Number == 0 {
		return ""
	}
	pr := r.Repo + "#" + itoa(r.Number)
	attached := ""
	for _, t := range m.rows {
		switch {
		case t.Ticket == nil || t.Group == board.Projects:
		case t.Parent == r:
			return key(t.Ticket.ID)
		case attached == "" && t.Ticket.PRs[pr] != "":
			attached = key(t.Ticket.ID)
		}
	}
	return attached
}

// parentOf: the row r shows under, nil when none (heading its unit)
func (m *model) parentOf(r *board.Row) *board.Row {
	if r.Child {
		return r.Parent
	}
	return nil
}

func (m *model) say(format string, args ...any) {
	m.note, m.noteFailed = fmt.Sprintf(format, args...), false
	m.noteUntil = time.Now().Add(4 * time.Second)
}

// warn: as say, in red, for longer
func (m *model) warn(format string, args ...any) {
	m.say(format, args...)
	m.noteFailed, m.noteUntil = true, time.Now().Add(8*time.Second)
}

// run starts a script, detached (see spawn); env: added to its
// environment. exited: closed as it ends (nil: it didn't start)
func (m *model) run(env []string, name string, args ...string) (exited <-chan struct{}) {
	exited, err := m.act(env, name, args...)
	if err != nil {
		m.warn("%s: %v", name, err)
		return nil
	}
	return exited
}

// refreshAll reruns every tracker (r; the settings edited), the details
// fetched again too; once at a time
func (m *model) refreshAll() tea.Cmd {
	if m.refreshing {
		return nil
	}
	m.refreshing = true
	m.staleDetails()
	return tea.Batch(m.startSpinner(), m.refresh("merge-queue", "review-queue", "local-work", "sentry-issues", "linear-issues", "linear-projects"), m.fetchDetails(),
		m.warmLists(true)) // (the teams' lists too: no tracker's)
}

func (m *model) startSpinner() tea.Cmd {
	if m.spinning {
		return nil
	}
	m.spinning = true
	return m.spin.Tick
}

// spinIfBusy: the spinner, turning while the Agent tab shows an agent at
// work, or details are being fetched
func (m *model) spinIfBusy() tea.Cmd {
	if m.agentBusy() || len(m.fetching) > 0 {
		return m.startSpinner()
	}
	return nil
}

func (m *model) move(to int) {
	to = max(min(to, len(m.visible)-1), 0)
	if to != m.cursor {
		m.scroll = 0
	}
	m.cursor = to
}

// detailDown, detailUp: the details scrolled a line (the Agent tab sits at
// its end: there, scroll counts up from it)
func (m *model) detailDown() {
	if m.shownTab() == tabAgent {
		m.scroll = max(m.scroll-1, 0)
	} else {
		m.scroll++
	}
}

func (m *model) detailUp() {
	if m.shownTab() == tabAgent {
		m.scroll++
	} else {
		m.scroll = max(m.scroll-1, 0)
	}
}

// detailEdge: the details scrolled to their end (else their top), as far
// as they go (see paneBody: it keeps the scroll within them, the Agent
// tab's up from its end)
func (m *model) detailEdge(end bool) {
	if end == (m.shownTab() == tabAgent) {
		m.scroll = 0
	} else {
		m.scroll = math.MaxInt32
	}
}

// wheelLines: the lines a notch of the wheel scrolls the details
const wheelLines = 3

// wheelRest: how long the wheel rests before the row it's left on is
// fetched (not each row it went by)
const wheelRest = 150 * time.Millisecond

// wheelRestMsg: the wheel's notch, wheelRest on (see wheelSeq)
type wheelRestMsg int

// wheel: the mouse's wheel, on the pane under it: over the details, them
// scrolled (wheelLines a notch), shift held (or sideways) their tabs
// stepped through; over the list, the cursor a row on, as j, k (nothing
// while a dialog or the help is up). Whether it did
func (m *model) wheel(msg tea.MouseMsg) bool {
	listW, detailW := m.panes()
	if m.help || m.confirm != nil || m.ask != nil || m.picker != nil || msg.Action != tea.MouseActionPress ||
		msg.Y < 2 || msg.Y >= 2+m.listHeight() {
		return false
	}
	dir, tabs := 0, msg.Shift // (shift held: its tabs, see below)
	switch msg.Button {
	case tea.MouseButtonWheelDown:
		dir = 1
	case tea.MouseButtonWheelUp:
		dir = -1
	case tea.MouseButtonWheelRight: // (sideways: as shift, some terminals' shift+wheel)
		dir, tabs = 1, true
	case tea.MouseButtonWheelLeft:
		dir, tabs = -1, true
	default:
		return false
	}
	if tabs { // over the details: the next tab, the previous one (as ctrl+n, ctrl+p)
		if detailW == 0 || msg.X < listW {
			return false
		}
		m.stepTab(dir)
		return true
	}
	if detailW == 0 || msg.X < listW {
		m.move(m.cursor + dir)
		return true
	}
	for range wheelLines {
		if dir > 0 {
			m.detailDown()
		} else {
			m.detailUp()
		}
	}
	return true
}

// full: whether the details are across the window, made so (enter; not as
// a narrow window shows them, see panes)
func (m *model) full() bool { return m.detailOpen && m.detailFull }

// enterFull: the details across the window, whether shown before or not
// (remembered: leaveFull goes back to it)
func (m *model) enterFull() {
	if !m.full() {
		m.openBefore = m.detailOpen
	}
	m.detailOpen, m.detailFull = true, true
}

// leaveFull: back to what was there before full screen, the details beside
// the list or hidden (not shown unless I opened them)
func (m *model) leaveFull() {
	if m.full() {
		m.detailOpen = m.openBefore
	}
	m.detailFull = false
}

// edit: a key on r's fields, the same on every row it applies to: s its
// state (a ticket's status, a Sentry issue's, a pull request a draft or
// not), a whom it's assigned to (a pull request: its reviewers); a
// ticket's p priority, l labels, P project; e a pull request's comments
// acknowledged, or not (as gmail archives)
func (m *model) edit(k string, r *board.Row) tea.Cmd {
	switch {
	case r.Ticket != nil:
		if f := map[string]func(*board.Row) tea.Cmd{"s": m.setStatus, "a": m.assign, "p": m.setPriority,
			"l": m.labels, "P": m.moveTicket}[k]; f != nil {
			return f(r)
		}
	case r.Issue != nil && k == "s":
		return m.setIssueStatus(r)
	case r.Issue != nil && k == "a":
		return m.assignIssue(r)
	case prRow(r) && k == "s": // (see draft.go)
		return m.toggleDraft(r)
	case prRow(r) && k == "a": // (see reviewers.go)
		return m.requestReviews(r)
	case prRow(r) && k == "e": // (see ack.go)
		return m.acknowledge(r)
	}
	return nil
}

// nextSection: the cursor on the next section's first row (dir 1), else
// its own section's, else the previous one's (-1), as ]] and [[ go; at the
// list's end: where it is
func (m *model) nextSection(dir int) {
	if len(m.visible) == 0 {
		return
	}
	sec := func(i int) string { return m.sectionKey(m.visible[i]) }
	at, here := m.cursor, sec(m.cursor)
	if dir > 0 {
		for at < len(m.visible) && sec(at) == here {
			at++
		}
		if at < len(m.visible) {
			m.move(at)
		}
		return
	}
	if at > 0 && sec(at-1) == here { // (inside its section: to its top)
		for at > 0 && sec(at-1) == here {
			at--
		}
	} else if at > 0 {
		for at--; at > 0 && sec(at-1) == sec(at); at-- {
		}
	}
	m.move(at)
}

// nextNeedsMe: the cursor on the next row needing me (dir: 1, else -1
// the previous one), past the end back at the start; none shown: said so
func (m *model) nextNeedsMe(dir int) {
	n := len(m.visible)
	for i := 1; i <= n; i++ {
		if at := ((m.cursor+dir*i)%n + n) % n; m.visible[at].NeedsMe {
			m.move(at)
			return
		}
	}
	m.say("Nothing needs you here")
}

// clickPic: a left click on an image, a link (see notePics, noteLinks): it
// opened (nil: none there, or a dialog up)
func (m *model) clickPic(msg tea.MouseMsg) tea.Cmd {
	if m.help || m.confirm != nil || m.ask != nil || m.picker != nil || msg.Action != tea.MouseActionPress ||
		msg.Button != tea.MouseButtonLeft {
		return nil
	}
	for _, s := range m.picSpots {
		if msg.Y == s.y && msg.X >= s.x && msg.X < s.end {
			return m.browse(s.url, s.url)
		}
	}
	return nil
}

// click: a left click, on the list: the cursor on the row there, its
// details shown (the row selected already, they're shown: full screen,
// as enter); on a
// tab of the details': that tab. A right click, anywhere: out of full
// screen (as esc), else the details closed (as tab). Nothing while a
// dialog or the help is up.
// Whether it did
func (m *model) click(msg tea.MouseMsg) bool {
	if m.help || m.confirm != nil || m.ask != nil || m.picker != nil || msg.Action != tea.MouseActionPress {
		return false
	}
	if msg.Button == tea.MouseButtonRight {
		switch {
		case m.full():
			m.leaveFull()
		case m.detailOpen:
			m.detailOpen = false
		default:
			return false
		}
		return true
	}
	if msg.Button != tea.MouseButtonLeft || msg.Y == 1 {
		return false
	}
	if msg.Y == 0 && msg.X >= m.todoSpot[0] && msg.X < m.todoSpot[1] { // "n need you": the next of those
		m.nextNeedsMe(1)
		return true
	}
	if msg.Y < 2 {
		return false
	}
	listW, detailW := m.panes()
	line := msg.Y - 2
	if detailW == 0 || msg.X < listW {
		if line < len(m.shownRows) && m.shownRows[line] == doneLine {
			m.showDone = true
			m.refilter()
			return true
		}
		if line >= len(m.shownRows) || m.shownRows[line] < 0 || m.shownRows[line] >= len(m.visible) {
			return false
		}
		if at := m.shownRows[line]; at == m.cursor && m.detailOpen {
			m.enterFull() // (selected already, its details shown: clicked again, as enter)
		} else {
			m.move(at)
			m.detailOpen = true // (its details: what it was clicked for)
		}
		return true
	}
	x := msg.X - listW - detailInset // (a cell of padding)
	for _, s := range m.tabSpots {
		if line == 0 && x >= s.x && x < s.end {
			if s.tab != m.shownTab() {
				m.setTab(s.tab)
			}
			return true
		}
	}
	return false
}

// center: the list scrolled to show the cursor's line in its middle, as
// far as its ends allow (see viewList). Not drawn yet: nothing
func (m *model) center() {
	if len(m.rowLines) != len(m.visible) || len(m.visible) == 0 {
		return
	}
	m.offset = max(m.rowLines[m.cursor]-m.listHeight()/2, 0)
}

// halfPage: the list scrolled half a page down (dir 1) or up (-1), the
// cursor moved as many lines, to the row there (past a header: the next
// one that way), as vim's ctrl+d, ctrl+u. Not drawn yet: by rows
func (m *model) halfPage(dir, half int) {
	if len(m.rowLines) != len(m.visible) || len(m.visible) == 0 {
		m.move(m.cursor + dir*half)
		return
	}
	last := m.rowLines[len(m.rowLines)-1]
	m.offset = max(min(m.offset+dir*half, last+1-m.listHeight()), 0)
	target := m.rowLines[m.cursor] + dir*half
	to := m.cursor
	if dir > 0 {
		for to < len(m.rowLines)-1 && m.rowLines[to] < target {
			to++
		}
	} else {
		for to > 0 && m.rowLines[to] > target {
			to--
		}
	}
	m.move(to)
}

func (m *model) setTab(t int) {
	m.detailOpen = true
	m.tab = (t + tabCount) % tabCount
	m.scroll = 0
}

// stepTab: the tab d after the one shown, past a hidden Agent tab (see
// shownTab)
func (m *model) stepTab(d int) {
	if r := m.selected(); noPR(r) { // (its Agent tab, its Code tab, if any)
		if m.codeShown(r) && m.agentTabShown(r) {
			if m.shownTab() == tabDiff {
				m.setTab(tabAgent)
			} else {
				m.setTab(tabDiff)
			}
		}
		return
	}
	// A Sentry issue's: its Agent tab, its Issue tab; a Linear ticket's:
	// its Ticket, Discussion tabs too; then its agent's work's Code tab
	if r := m.selected(); r != nil && (r.Issue != nil || r.Ticket != nil) {
		var tabs []int
		if m.agentTabShown(r) {
			tabs = append(tabs, tabAgent)
		}
		tabs = append(tabs, tabChecks)
		if r.Ticket != nil {
			tabs = append(tabs, tabDiscussion)
		}
		if m.codeShown(r) { // (its agent's work)
			tabs = append(tabs, tabDiff)
		}
		at := 0
		for i, t := range tabs {
			if t == m.shownTab() {
				at = i
			}
		}
		m.setTab(tabs[(at+d+len(tabs))%len(tabs)])
		return
	}
	t := m.shownTab()
	for {
		t = (t + d + tabCount) % tabCount
		if t != tabAgent || m.agentTabShown(m.selected()) {
			break
		}
	}
	m.setTab(t)
}

// noPR: r a row with no pull request (local work, its branch not pushed),
// not a Sentry issue's nor a ticket's: no Checks, no Discussion tab
func noPR(r *board.Row) bool {
	return r != nil && r.Issue == nil && r.Ticket == nil && detailKey(r) == ""
}

// agentTabShown: whether r's Agent tab has anything to show: its agent's
// transcript, or why one wasn't started
func (m *model) agentTabShown(r *board.Row) bool {
	return r != nil && (r.Session != "" || m.eggFor(r) == eggFailed)
}

// shownTab: the tab shown: the one chosen, but for an Agent tab with nothing
// to show (see agentTabShown): Checks then, the Agent tab again on a row
// with an agent; for a Sentry issue's Discussion tab, which it hasn't, an
// issue's or a ticket's Description tab (theirs: on their own tab). A
// row with no pull request (see noPR): its Agent tab
func (m *model) shownTab() int {
	if r := m.selected(); noPR(r) { // (its Code tab, its work's: chosen, or the Agent tab having nothing)
		if m.codeShown(r) && (m.tab == tabDiff || !m.agentTabShown(r)) {
			return tabDiff
		}
		return tabAgent
	}
	if r := m.selected(); m.tab == tabAgent && !m.agentTabShown(r) ||
		m.tab == tabDiscussion && r != nil && r.Issue != nil || // (an issue's: no Discussion tab)
		(m.tab == tabDescription || m.tab == tabDiff && !m.codeShown(r)) && r != nil && (r.Issue != nil || r.Ticket != nil) { // (its description: on its own tab; no diff but its agent's work)
		return tabChecks
	}
	return m.tab
}

func (m *model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	defer m.trackLevels() // (after sessions: their levels as they made them)
	defer m.sessions()    // (after look: a row looked at, its session's done seen)
	defer m.look()        // (the row looked at, seen: see seen.go)
	switch msg.(type) {
	case clockMsg, spinner.TickMsg: // (the shown tab as it was: see tabLines)
	default:
		m.gen++
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if pics.on { // (the font's size changed, maybe: the images' sizes with it)
			measureCells()
			forgetRenders()
		}
	case clockMsg:
		m.now = time.Time(msg)
		m.flushSeen()
		m.flushLevels()
		return m, tea.Batch(clock(), m.pollTranscript(), m.fetchDetails(), m.prefetchDetails(), m.prefetchRefs(), m.spinIfBusy(), fetchPics())
	case picsWantedMsg:
		return m, fetchPics()
	case codeWantedMsg:
		return m, fetchCode()
	case codeMsg:
		gotCode(msg)
	case nextMsg:
		return m, m.goNext(msg.top)
	case picMsg:
		gotPic(msg)
	case transcriptMsg:
		return m, m.gotTranscript(msg)
	case diffMsg:
		m.gotDiff(msg)
	case detailMsg:
		m.gotDetails(msg)
		return m, tea.Batch(m.fetchLogs(msg.key), m.rowBehind(msg.key))
	case logsMsg:
		m.gotLogs(msg)
	case issueMsg:
		m.gotIssue(msg)
	case ticketMsg:
		m.gotTicket(msg)
	case spawnMsg:
		m.gotSpawn(msg)
	case imageMsg:
		if m.ask != nil {
			m.ask.addImage(msg.path)
		}
	case imageErrMsg:
		m.warn("%s", msg.err)
	case pasteTextMsg: // no image: the input pastes the clipboard's text
		if m.ask != nil {
			return m, m.ask.update(tea.KeyMsg{Type: tea.KeyCtrlV})
		}
	case refsFetchedMsg:
		m.refsBusy = false
	case pollMsg:
		m.pollArmed = false
		return m, m.pollTranscript()
	case boardMsg:
		m.now = time.Now()
		m.setRows(msg.rows, msg.status, true)
		m.unspawned = m.readUnspawned()
		return m, tea.Batch(m.fetchDetails(), m.pruneAcked(), m.pruneRefs()) // the one shown, its row changed (see setRows); the others prefetched
	case palette: // the color scheme switched
		msg.apply()
		for _, log := range m.logs { // rendered in the old one
			log.lines = nil
		}
		forgetRenders()
		forgetCode()
	case settingsMsg:
		if time.Since(m.ownSettings) < 2*time.Second { // deck's own (see pinSpaces): applied already
			return m, nil
		}
		if m.refreshing { // its trackers may have read them before: run again once over
			m.refreshAgain = true
			return m, nil
		}
		return m, m.refreshAll()
	case refreshedMsg:
		m.refreshing = false
		if m.refreshAgain {
			m.refreshAgain = false
			return m, m.refreshAll()
		}
	case syncedMsg:
		if len(msg.failed) > 0 { // its last known state kept: said, as the status line does after r
			m.warn("%s: not refreshed (%s failed)", m.labelOf(msg.key), strings.Join(msg.failed, ", "))
		}
		if !msg.edit {
			m.release(msg.key) // listed now (its row reloads from the caches refreshed)
			return m, m.staleRow(msg.key)
		} else if m.editing[msg.key]--; m.editing[msg.key] <= 0 { // listed now: the edit, no longer
			delete(m.editing, msg.key)
			delete(m.edits, msg.key)
		}
	case reviewPlan:
		return m, m.reviewNow(msg)
	case reviewedMsg:
		return m, m.reviewed(msg)
	case spawnEndedMsg:
		if at, ok := m.spawns[msg.key]; ok && at.Equal(msg.at) && !msg.underWay {
			delete(m.spawns, msg.key) // none coming: why, told (see eggFor)
		}
		m.unspawned = m.readUnspawned()
	case doneMsg:
		if msg.failed {
			m.warn("%s", msg.note)
		} else if msg.note != "" {
			m.say("%s", msg.note)
		}
		if !msg.failed && msg.edit != nil { // on its row at once, until listed (see setRows)
			if m.edits == nil {
				m.edits = map[string]func(*board.Row){}
			}
			if before := m.edits[msg.key]; before != nil { // saved before, not listed yet either
				now := msg.edit
				msg.edit = func(r *board.Row) { before(r); now(r) }
			}
			m.edits[msg.key] = msg.edit
			for _, r := range m.rows {
				if syncKey(r) == msg.key {
					msg.edit(r)
				}
			}
			m.refilter()
		}
		// About a row (see workOn): it refreshed alone, still held, else
		// released. Its edit shown already (a ticket saved): done, released,
		// the trackers catching up unseen, the edit held until they have
		if msg.failed || len(msg.rerun) == 0 {
			m.release(msg.key)
			return m, nil
		}
		rerun, key := m.refresh(msg.rerun...), msg.key
		synced := func(edit bool) tea.Cmd {
			return func() tea.Msg {
				done, _ := rerun().(refreshedMsg)
				return syncedMsg{key: key, edit: edit, failed: done.failed}
			}
		}
		if msg.edit != nil { // saved: its details too, as they are now
			m.release(key)
			if m.editing == nil {
				m.editing = map[string]int{}
			}
			m.editing[key]++
			return m, tea.Batch(synced(true), m.staleRow(key))
		}
		return m, tea.Batch(m.startSpinner(), synced(false))
	case listMsg:
		return m, m.gotList(msg)
	case reviewersMsg:
		return m, m.gotReviewers(msg)
	case concernsMsg:
		m.release(syncKey(msg.row)) // the check over (queueing it holds it again)
		return m, m.concerns(msg.row, msg.concerns)
	case promptPlan:
		return m, m.gotPromptPlan(msg)
	case noteMsg:
		if msg.failed {
			m.warn("%s", msg.text)
		} else {
			m.say("%s", msg.text)
		}
	case askMsg:
		if msg.to != m.ask {
			return m, nil
		}
		return m.Update(msg.msg)
	case skillsMsg:
		if m.ask != nil && len(msg) > 0 { // (none told, its harness failing: those known kept)
			m.ask.skills = msg
			if m.skillsIn == nil {
				m.skillsIn = map[string][]skill{}
			}
			m.skillsIn[m.ask.dir] = msg
		}
	case spinner.TickMsg:
		if !m.refreshing && !m.agentBusy() && len(m.fetching) == 0 && len(m.syncing) == 0 {
			m.spinning = false
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	case tea.MouseMsg:
		if open := m.clickPic(msg); open != nil {
			return m, open
		}
		if m.wheel(msg) { // (fetched once it rests: see wheelRest)
			m.wheelSeq++
			seq := m.wheelSeq
			return m, tea.Tick(wheelRest, func(time.Time) tea.Msg { return wheelRestMsg(seq) })
		}
		if !m.click(msg) {
			return m, nil
		}
		return m, tea.Batch(m.pollTranscript(), m.fetchDetails())
	case commentedMsg:
		return m, m.gotCommented(msg)
	case wheelRestMsg:
		if int(msg) != m.wheelSeq {
			return m, nil
		}
		return m, tea.Batch(m.pollTranscript(), m.fetchDetails())
	case tea.KeyMsg:
		cmd := m.key(msg)
		// What the Agent tab now shows, read at once
		return m, tea.Batch(cmd, m.pollTranscript(), m.fetchDetails(), m.spinIfBusy())
	default:
		// The focused input's own (the clipboard ctrl+v read): back to it
		var cmd tea.Cmd
		switch {
		case m.ask != nil:
			cmd = m.ask.update(msg)
		case m.filtering:
			m.filter, cmd = m.filter.Update(msg)
			m.refilter()
		}
		return m, cmd
	}
	return m, nil
}

func (m *model) key(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()
	switch {
	case k == "ctrl+c":
		return tea.Quit
	case m.confirm != nil:
		return m.confirmKey(msg)
	case m.ask != nil:
		return m.askKey(msg)
	case m.picker != nil:
		return m.pickerKey(msg)
	case m.help:
		switch k {
		case "q": // (quits, as from the list)
			return tea.Quit
		case "?", "esc":
			m.help = false
		}
		return nil
	}
	if m.filtering {
		switch k {
		case "enter", "down", "up":
			m.filtering = false
			m.filter.Blur()
			return nil
		case "esc":
			m.filtering = false
			m.filter.Blur()
			m.filter.SetValue("")
			m.refilter()
			return nil
		}
		var cmd tea.Cmd
		m.filter, cmd = m.filter.Update(msg)
		m.refilter()
		return cmd
	}

	// g, then a second key: gg the first row, gp the projects pinned
	// (pins.go). z, then a second key: zz the cursor's line centered, za
	// closed tickets shown or hidden (as vim's, a fold toggled). y, then a
	// second key: yy the row's page copied (o opens it). d, then a second
	// key: dd, db a review of the row's work (review.go). Another: nothing
	if m.chord != "" {
		chord := m.chord
		m.chord = ""
		switch chord + k {
		case "yy":
			if r := m.selected(); r != nil {
				return m.yank(r)
			}
		case "zz":
			m.center()
		case "za":
			m.showDone = !m.showDone
			m.refilter()
		case "gg": // (the details full: their top)
			if m.full() {
				m.detailEdge(false)
			} else {
				m.move(0)
			}
		case "gp": // wherever, whatever the row
			return m.pinSpaces()
		case "dd", "db": // (see review.go)
			return m.review(m.selected(), k == "b")
		}
		return nil
	}

	half := max(m.listHeight()/2, 1) // (a window a few lines high: a line still)
	// The details full (enter): the moves move in them, as in a vim buffer;
	// the jumps from row to row, nothing
	if m.full() {
		switch k {
		case "j", "down":
			m.detailDown()
			return nil
		case "k", "up":
			m.detailUp()
			return nil
		case "G":
			m.detailEdge(true)
			return nil
		case "ctrl+d", "ctrl+u":
			for range half {
				if k == "ctrl+u" {
					m.detailUp()
				} else {
					m.detailDown()
				}
			}
			return nil
		case "þ", "ß", "Þ", "ẞ":
			return nil
		}
	}
	switch k {
	case "q", "à": // (à: my vim's; ctrl+c: whatever is open, see above)
		return tea.Quit
	case "esc":
		// Backs out of full screen (to what was there before it; tab
		// hides them), then the filter; never quits (q does)
		switch {
		case m.full():
			m.leaveFull()
		case m.filter.Value() != "":
			m.filter.SetValue("")
			m.refilter()
		}
	case "j", "down":
		m.move(m.cursor + 1)
	case "k", "up":
		m.move(m.cursor - 1)
	case "pgdown", "pgup": // the details shown, half their height (drawn: kept in them, see paneBody)
		if m.detailOpen {
			for range half {
				if k == "pgup" {
					m.detailUp()
				} else {
					m.detailDown()
				}
			}
		}
	case "g", "z", "y", "d": // (a second key, see above)
		m.chord = k
	case "home", "end": // the details shown, to their top, their end; else the list, as gg, G
		if m.detailOpen {
			m.detailEdge(k == "end")
		} else if k == "home" {
			m.move(0)
		} else {
			m.move(len(m.visible) - 1)
		}
	case "G":
		m.move(len(m.visible) - 1)
	case "c": // a reply, a new comment (see comment.go)
		if r := m.selected(); r != nil && !m.busyOn(r) {
			return m.comment(r)
		}
	case "v": // my review submitted, or discarded (see submit.go)
		if r := m.selected(); r != nil && !m.busyOn(r) {
			return m.submitReview(r)
		}
	case "s", "a", "p", "l", "P", "e": // its fields, whatever the row (see edit)
		if r := m.selected(); r != nil && !m.busyOn(r) {
			return m.edit(k, r)
		}
	case "þ", "ß": // the next row needing me, the previous one (as ]], [[ in my vim)
		m.nextNeedsMe(map[string]int{"þ": 1, "ß": -1}[k])
	case "Þ", "ẞ": // the next section, the previous one
		m.nextSection(map[string]int{"Þ": 1, "ẞ": -1}[k])
	case "ctrl+d", "ctrl+u": // as in vim: the list half a page on, the cursor where it was on screen
		if k == "ctrl+u" {
			m.halfPage(-1, half)
		} else {
			m.halfPage(1, half)
		}
	case "tab": // the details shown (beside the list), hidden; full: nothing (esc leaves it)
		if !m.full() {
			m.detailOpen = !m.detailOpen
		}
	case "enter": // the details across the window (esc: back to before)
		m.enterFull()
	case "ctrl+n": // (the details hidden: shown by tab alone)
		if m.detailOpen {
			m.stepTab(1)
		}
	case "ctrl+p":
		if m.detailOpen {
			m.stepTab(-1)
		}
	case "?":
		m.help = true
	case " ", "space", "$", "u": // a view, again: the stages'
		v := map[string]mode{" ": agentsMode, "space": agentsMode, "$": projectsMode, "u": nextMode}[k]
		if m.mode == v {
			v = stagesMode
		}
		m.leaveFull() // (another row: what was there before full screen)
		same := m.sameIn(v, m.selected())
		m.mode = v
		m.refilter() // (the projects' view: linear-projects polled behind, see config/awesome/linear_projects.lua)
		for i, r := range m.visible {
			if r.Key == same {
				m.cursor = i
			}
		}
		if v == nextMode { // (as super+u: on what needs me the most)
			m.move(0)
		}
	case "I": // whatever the row
		return m.promptProject()
	case "é": // (an azerty's key, unshifted)
		m.filtering = true
		m.filter.CursorEnd()
		return m.filter.Focus()
	case "R":
		return m.refreshAll()
	case "r": // (see review.go)
		return m.prReview(m.selected())
	default:
		if r := m.selected(); r != nil {
			return m.action(k, r)
		}
	}
	return nil
}
