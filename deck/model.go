package main

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"deck/agentd/wire"
	"deck/board"
	"deck/clean"
	"deck/settings"
	"deck/source"
	"deck/transcript"
)

const (
	tabAgent = iota
	tabJobs  // what its agent runs in the background (see jobs.go)
	tabMain  // what the row is: a pull request's checks and description, a ticket's, an issue's
	tabDiscussion
	tabDiff    // a pull request's, the work checked out (local, a ticket's, an issue's: see difftab.go)
	tabPending // its checkout's work not on origin yet (see pending.go)
	tabCount
)

var tabNames = [tabCount]string{"Agent", "Jobs", "Overview", "Discussion", "Code", "Pending"}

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
	// The review queue's heads, fetched before t (see prefetchRefs):
	// when each was last, whether one is under way, the queue the cached
	// ones were last pruned to (nil: not yet)
	refsAt     map[string]time.Time
	refsBusy   bool
	refsPruned *string

	width, height  int
	cursor, offset int
	// held: the row selected as the data changed under it, kept where it
	// was (see keepHeld) till I move off it; pin: the selected row's line on
	// screen, kept as rows come and go around it (see viewList)
	held *heldRow
	pin  struct {
		key  string
		line int
	}
	rowLines    []int                // the line each visible row was drawn on, in the list (see viewList)
	shownRows   []int                // the row on each of the list's lines on screen (-1: none), as last drawn
	frame       string               // as last drawn (see reused)
	drawn       bool                 // nothing but quiet messages since
	reuse       bool                 // a quiet one just now
	pulse       pulse                // its Thinking label
	tails       map[string]tail      // the Agent tabs as last drawn, by session (see holdScroll)
	tabSpots    []tabSpot            // the detail pane's tabs, as last drawn
	peeks       []*peek              // the links peeked at, over deck, the last on top (see peek.go)
	peekOn      *board.Row           // the peek's row, as the one selected, while it's drawn or keyed (see inPeek)
	picSpots    []picSpot            // the images' lines on screen, the links', as last drawn (see notePics, noteLinks)
	showDone    bool                 // closed tickets shown (za), else hidden
	seen        map[string]seenMark  // when I last looked at each row (see seen.go)
	seenFile    string               // where they're kept ("": not kept)
	noise       map[string][]string  // the files I don't read, by repository (github.noise, see noise.go)
	specs       []string             // what a spec is (github.specs, see specs.go)
	shortNames  map[string]string    // projects' short names (agents.projects, see barRow)
	seeding     map[string]time.Time // the repositories whose noise is asked for (zero), or failed (when)
	noiseHidden prMarks              // the pull requests whose noise is hidden (h, see noise.go)
	notes       map[string]string    // my notes on rows, by noteKey (see notes.go)
	notesDir    string               // where they're kept ("": not kept)
	keptDir     string               // where fetched details are kept ("": not kept, see kept.go)
	seenDirty   bool                 // changed since they were (see flushSeen)
	levelMarks  map[string]levelMark // since when each row needing me has its level (see levels.go)
	levelsFile  string               // where they're kept ("": not kept)
	levelsDirty bool                 // changed since they were (see flushLevels)
	looking     string               // the row I look at, its key (see look)
	lookSince   time.Time            // when I looked at it before (zero: never)
	hiddenDone  map[string]int       // the closed tickets hidden, by section (see refilter)
	hiddenTaken map[string]int       // the projects' view's tickets someone else has, hidden, by section (see list)
	wheelSeq    int                  // the wheel's notches: a fetch once the last one rests (see wheelRest)

	title        string               // the window's, as last set (see Update)
	running      map[string]wire.Info // what the daemon's agents run on, by session, as last told; asked now (see askRunning)
	runningAsked bool
	dirty        dirty               // the selected row's uncommitted files (see dirty.go)
	counts       map[string]dirCount // the agents' checkouts' changes, by directory; one counted now (see countAgents)
	counting     bool
	nvimSince    time.Time                  // (since when)
	nvims        []*nvimJob                 // the neovims suspended, the last one last (see nvimjob.go)
	quitBy       time.Time                  // q, told of those, quits until then (see quit)
	nvimUp       bool                       // neovim given the terminal (t, c, ctrl+,: see nvim.go, describe.go, editsettings.go)
	detailFull   bool                       // the details across the window, the list hidden (tab, see panes)
	sessionBase  map[*board.Row]board.Level // the rows needing me for their ticket's agent's session done (see sessions): as the board had them
	tab          int                        // the tab chosen (see shownTab)…
	tabRow       string                     // …on this row (another: its own, see landTab)
	scroll       int
	drawnScroll  int // the scroll as last drawn: which way it went since (see snapSticky)

	filter    textinput.Model
	filtering bool
	search    search // in the details (see search.go)
	// The view shown (see mode): the stages', the projects' ($): the rows
	// by their Linear project (see sectionKey), or the focus view (u)
	mode mode
	// A key waiting for its second (g: gg, gp, g?; z: zz, za; y: yy), else ""
	chord string
	// A list to pick from, open (a ticket's labels, its project), else nil
	picker *picker
	pool   *poolView // the agents' worktrees' view open (ç, see worktrees.go)
	// poolDoing: what a worktrees' action does while it runs (a recreate,
	// a warm-up), told under the view's rows, in the bar the view closed;
	// carrying on closed, told once over (see poolUpdate)
	poolDoing string
	// The projects' view's changes saved, shown on their rows until
	// linear-projects lists them (see setRows): by row key
	edits map[string]func(*board.Row)
	// Each team's lists (states, labels, members), as Linear tells them, and when
	// (see spaces.go); kept in listsDir too ("": not kept, as in tests)
	lists    map[string]teamList
	listsDir string
	// The agents' prompts inline: kept (esc'd), by session, in draftsDir
	// too ("": not kept, as in tests); sent, not yet in their transcript
	// (see inline.go)
	drafts    map[string]promptDraft
	draftsDir string
	pending   map[string][]pendingPrompt
	sends     int // prompts sent so far (each pending one's id)
	// What agents ask (see answer.go): pending, by session; the card I'm
	// in; the requests I answered, not yet gone (by session, their id)
	requests map[string]*agentRequest
	answer   *answering
	answered map[string]string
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
	// signing in to Linear (L, see signin.go): its browser's answer awaited
	signingIn bool
	// skillsIn: the skills an agent can call, by the folder it starts in,
	// as told last (a prompt opened there again: listed at once, asked
	// again behind)
	skillsIn map[string][]skill
	cols     colsKept // the list's columns, as wide as they were a while (see settled)
	// gen: bumped by each message but the clock's, the spinner's; the tab
	// shown, its lines as built last (see tabLines)
	gen      int
	paints   int // the colors, the images changed so many times (see diffBuilt)
	tabCache struct {
		key   tabKey
		lines []string
		stops []stop    // its comments', as built (see tabStops)
		marks diffMarks // a diff's hunks, files (see diffTabHunks)
	}
	// Hunk jumps (þ, ß, full screen: see hunks.go): the hunks of the diff
	// drawn last (none: another tab); the jump asked, for the pane's next
	// drawing (1 on, -1 back; 2, -2: to the last, the first, gg G); the last one, where it scrolled to, the
	// hunk it went to (another scroll since: from where it's at)
	paneHunks           []int
	paneFiles           []fileSpan // its files' cards (see viewed.go)
	fileJump            string     // the file the window goes to, as the pane's drawn next (see landFile)
	fileScroll          int        // where it went last, the file, its tab (see fileAtop)
	fileWas, fileOn     string
	viewed              map[string]*prViewed // pull requests' files viewed, by key (see viewed.go)
	hunkJump            int
	promptJump          int // a jump asked in the Agent tab: 1 the next prompt, -1 the previous one, made as it is drawn (see landPrompt)
	hunkScroll, hunkWas int
	hunkOn              string // the tab it was on (see hunkTab)
	fileHunk            int    // fileJump's: its hunk to show too (1: its first; 0: none)
	// A file at a time (full screen, a diff's tab: see focus.go): the
	// file shown, kept by pull request; the files of the diff drawn last,
	// the one shown (-1: none left to read), its row's and tab's (see
	// hunkTab), its noise hidden; the diff drawn last (see hunkTab), full
	// screen or not, its files and hunks (beside the list: all of them)
	focusFiles             focusMarks
	focusSpans, focusNoise []fileSpan
	focusHunks             []int
	focusCodes, paneCodes  []codeRow // its code's rows; the file shown's, as the pane has them (see lines.go)
	paneDrop               int       // the tab's first line dropped as drawn (its top border, see paneBody)
	paneFoot               []string  // the tab drawn's foot, pinned at the pane's bottom (see focusOn)
	focusAt                int
	focusTab               string
	drawnTab               string
	drawnFull              bool
	drawnSpans             []fileSpan
	drawnHunks             []int
	drawnNoise             []fileSpan             // beside the list: the noise hidden of the diff drawn (see pickFile)
	filePick               string                 // ctrl+t off a diff: the Code tab whose files to pick from once drawn (see hunkTab)
	unsentReviews          map[string]string      // reviews' summaries not taken, by pull request row (see postReview)
	talkDrafts             map[string]talkDraft   // comments' boxes, closed unsent: what's typed in each (see talkbox.go)
	discard                *discarded             // the box last discarded (ctrl+c), to bring back (ctrl+z, see discard.go)
	workNotes              map[string][]*workNote // notes on agents' work, by its diff's key (see worknotes.go)
	noteIDs                int                    // the last note's id
	// Comment mode (c on the Discussion tab, see talk.go): its cursor (nil: off); the stops
	// of the tab drawn last, the lines of it shown (from, to)
	talk             *talkCursor
	lines            *lineCursor // line mode's (see lines.go)
	paneStops        []stop
	paneFrom, paneTo int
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
	failUntil  time.Time // a refresh's failure told until then (see barStatus)

	help    bool     // the keys' page (g?)
	helpTop int      // its first line shown, higher than the window (see helpWindow)
	confirm *confirm // the dialog open, if any (see flows.go)
	ask     *ask

	logs    map[string]*agentLog         // agents' transcripts, by session (see agent.go)
	reading map[string]bool              // those being read
	crews   map[string]transcript.Crew   // their subagents (see subagents.go)
	crewsOf map[string]*transcript.Crews // what reads them
	// A check of the shown one's due (see pollMsg)
	wanted    string // an agent to show, asked from outside (see show.go), when
	wantedAt  time.Time
	startedIn string // a project's checkout an agent was started in, to show as it comes (see project.go), when
	startedAt time.Time
	project   *projectMsg // one asked for behind neovim, for once it's over
	live      *liveAgent  // the daemon's agent watched (see live.go)
	toolsOpen bool        // the Agent tabs' tools unfolded (see tools.go)
	liveAsked string      // (the last one to be, when)
	liveAt    time.Time
	pollArmed bool
	// The Thinking label's glow (see glow.go): its frame due, its time
	glowArmed bool
	glowAt    time.Time

	sigs  map[string]string    // each row's look, by key: what changed on a reload
	flash map[string]time.Time // rows changed lately, until then
	// Rows an agent was asked for from here (f, s), since then (see
	// spawning)
	spawns      map[string]time.Time
	spawnsBelow map[string]time.Time // those with an agent on a checkout of theirs, since when (see spawnBelow)
	// The first prompts of agents on their way, by row key, as deck sent
	// them (agent-pr's own: its mark's, see spawnPrompt)
	spawnPrompts map[string]string
	// How far past its end the Agent tab scrolls: as much as its inline
	// prompt hides, open (see paneBody)
	pastEnd int
	// The rows the Agent tab's input box took, last drawn unfocused (see
	// agentBox): kept as it's focused (see openInline)
	boxRows int
	boxRow  string // (whose: the row's key)

	// When deck wrote the settings last (see pinSpaces): the change seen
	// then its own, nothing to refresh
	ownSettings time.Time

	// What runs outside (see actions.go): a script, detached; a shell
	// library's function; the trackers; a browser window jumped to. Tests
	// stub them
	act     func(env []string, name string, args ...string) (exited <-chan error, err error)
	sh      func(fn string, args ...string) (string, error)
	refresh func(trackers ...string) tea.Cmd
	login   func() error                                                         // Linear's portal signed in to, in the browser (see signin.go)
	where   func(session string) (path, harness string)                          // nil: no transcript read
	focus   func(url string) bool                                                // see focusPage
	clip    func(text string) error                                              // the clipboard given it (see copyText)
	exec    func(c *exec.Cmd, done tea.ExecCallback) tea.Cmd                     // a program given the terminal (see describe.go)
	job     func(j *nvimJob, done func(stopped bool, err error) tea.Msg) tea.Cmd // a neovim, that ctrl+z suspends (see nvimjob.go)
	notify  func(failed bool, text string)                                       // a notification (see told); nil: the bottom line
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
	f.Cursor.SetMode(cursor.CursorHide) // the terminal's instead, see typedBox
	f.SetValue(filter)
	now := time.Now()
	m := &model{
		filter: f, search: newSearch(), spin: spinner.New(spinner.WithSpinner(spinner.Spinner{Frames: spinFrames, FPS: time.Second / 8}),
			spinner.WithStyle(blue)),
		now: now, details: map[string]*detail{}, sigs: map[string]string{}, flash: map[string]time.Time{}, spawns: map[string]time.Time{}, spawnsBelow: map[string]time.Time{}, spawnPrompts: map[string]string{},
		logs: map[string]*agentLog{}, reading: map[string]bool{}, crews: map[string]transcript.Crew{}, crewsOf: map[string]*transcript.Crews{}, fetching: map[string]bool{},
		drafts: map[string]promptDraft{}, pending: map[string][]pendingPrompt{},
		requests: map[string]*agentRequest{}, answered: map[string]string{},
		jobLogs: map[string][]logLine{}, readingLogs: map[string]bool{}, issues: map[string]*issueEvent{},
		tickets: map[string]*ticketDetail{}, hiddenDone: map[string]int{}, hiddenTaken: map[string]int{}, seen: map[string]seenMark{}, notes: map[string]string{},
		act: spawn, sh: helper, refresh: refreshTrackers, login: portalLogin, where: whereTranscript, focus: focusPage, clip: copyText, exec: tea.ExecProcess,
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
			if d := m.diffs[pendingKey(r.Dir)]; ok && d != nil { // (a pull request's, its checkout's row changing too)
				d.stale()
			}
		}
		seen[r.Key] = s
	}
	m.tookQueued(m.status.Turns, status.Turns)
	if f := failure(status); f != "" && f != failure(m.status) { // (told a while, as it comes: see barStatus)
		m.failUntil = m.now.Add(failShown)
	}
	m.sigs, m.rows, m.status, m.loadedAt = seen, rows, status, m.now
	for _, r := range rows { // saved, not listed yet
		if edit := m.edits[syncKey(r)]; edit != nil {
			edit(r)
		}
	}
	m.tellCounts() // (after their sigs: the board's own compared)
	m.forget()
	m.trackLevels()
	m.relist()
	m.seedSeen()
	m.dropStale()
}

// forget: what's kept of rows no longer listed (merged, closed, their
// agent gone), as deck runs for days: their details, tickets', issues'
// events, agents' transcripts; the job logs no details tell of; the
// flashes over, the reruns caught up a while ago
func (m *model) forget() {
	details, tickets, issues, sessions := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	rows := m.rows
	for _, p := range m.peeks { // (their own rows: kept while peeked at)
		rows = append(slices.Clip(rows), m.peekRow(p))
	}
	for _, r := range rows {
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
	for _, r := range rows {
		kept[diffKey(r)] = true
		kept[pendingKey(r.Dir)] = true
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
	forget(m.crews, sessions)
	forget(m.crewsOf, sessions)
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
	if m.peekOn != nil { // (a peek's: see inPeek)
		return m.peekOn
	}
	if m.cursor < 0 || m.cursor >= len(m.visible) {
		return nil
	}
	return m.visible[m.cursor]
}

// refilter: the rows listed again, as I changed what shows (a filter, a
// view, the closed tickets): the row held, released (see relist)
func (m *model) refilter() {
	m.held = nil
	m.list(false)
}

// relist: the rows listed again, as the data changed: the selected row
// held where it was (see keepHeld)
func (m *model) relist() { m.list(true) }

func (m *model) list(hold bool) {
	keep, at, sec := "", m.cursor, ""
	if r := m.selected(); r != nil {
		keep, sec = r.Key, m.sectionKey(r)
	}
	words := strings.Fields(lower(m.filter.Value()))
	// The rows matching, and the rows they're under (a child alone: under
	// no header shown, it wouldn't be drawn). The projects' view's
	// rows its own (Linear's projects' tickets), in no other: what's up for
	// grabs there, mine left out (in the stages' view already).
	// Closed tickets, and there others' too: hidden but with za (counted,
	// by section, those not shown over a row they're under: see viewList)
	shown := map[*board.Row]bool{}
	var folded []*board.Row
	clear(m.hiddenDone)
	clear(m.hiddenTaken)
	for _, r := range m.rows {
		ok := (m.mode == projectsMode) == (r.Group == board.Projects) &&
			(m.mode != nextMode || r.NeedsMe) && (m.mode != projectsMode || !ticketOf(r, "me"))
		for _, w := range words {
			if !strings.Contains(r.Search, w) {
				ok = false
				break
			}
		}
		if ok && !m.showDone && (closedTicket(r) || m.mode == projectsMode && takenTicket(r)) {
			folded = append(folded, r)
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
	for _, r := range folded {
		switch {
		case shown[r]:
		case closedTicket(r):
			m.hiddenDone[m.sectionKey(r)]++
		default:
			m.hiddenTaken[m.sectionKey(r)]++
		}
	}
	m.visible = m.visible[:0]
	for _, r := range m.rows {
		if shown[r] {
			m.visible = append(m.visible, r)
		}
	}
	// In the order the sections show (see viewList), each's in its own
	// (the projects': as board.Spaces orders them; the next view: ranked,
	// see ranked)
	if m.mode == nextMode {
		m.ranked(m.visible)
	}
	sort.SliceStable(m.visible, func(i, j int) bool {
		if m.mode == nextMode {
			return false // (ranked)
		}
		ra, rb := listRank(m.visible[i]), listRank(m.visible[j])
		return ra[0] < rb[0] || ra[0] == rb[0] && ra[1] < rb[1]
	})
	if hold && m.shipped(keep, sec) { // (off to the Outbox: let go, the cursor where it was, on the row after)
		hold, keep, m.cursor = false, "", at
		m.held = nil
	}
	if hold {
		m.keepHeld(keep, at, sec)
	}
	m.cursor = min(m.cursor, max(len(m.visible)-1, 0))
	for i, r := range m.visible {
		if r.Key == keep {
			m.cursor = i
		}
	}
	if r := m.selected(); r == nil || r.Key != keep { // (another row's details: from their top, as move)
		m.scroll = 0
	}
	// Its row gone (no longer listed at all): the prompt inline closed
	// (kept as a draft), the request's card left
	r := m.selected()
	if a := m.ask; a != nil && a.pane && m.inlineOn(r) == nil {
		m.closeInline()
	}
	if m.answer != nil && (r == nil || r.Session != m.answer.session) {
		m.leaveAnswer()
	}
}

// sameIn: the row of view v standing for r ("": none), as $ and u switch to
// it: a ticket's own row there; from a pull request (a checkout of it: its
// own), the ticket under it, else one Linear attaches to it (a merged one's,
// on its own). Between the stages' and focus views, keys are the same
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
	m.note, m.noteFailed = clean.String(fmt.Sprintf(format, args...)), false // (a failure's output quoted: maybe others' text)
	m.noteUntil = time.Now().Add(4 * time.Second)
}

// warn: as say, in red, for longer
func (m *model) warn(format string, args ...any) {
	m.say(format, args...)
	m.noteFailed, m.noteUntil = true, time.Now().Add(8*time.Second)
}

// told: what something I asked for came to (merged, saved, turned on), in a
// notification, over whichever window I'm on by then; why a key did
// nothing: said (say), where it was pressed
func (m *model) told(format string, args ...any) {
	if m.notify == nil {
		m.say(format, args...)
		return
	}
	m.notify(false, clean.String(fmt.Sprintf(format, args...)))
}

// failed: as told, in red: it wasn't done, why
func (m *model) failed(format string, args ...any) {
	if m.notify == nil {
		m.warn(format, args...)
		return
	}
	m.notify(true, clean.String(fmt.Sprintf(format, args...)))
}

// run starts a script, detached (see spawn); env: added to its
// environment. exited: closed as it ends (nil: it didn't start)
func (m *model) run(env []string, name string, args ...string) (exited <-chan error) {
	exited, err := m.act(env, name, args...)
	if err != nil {
		m.failed("%s: %v", name, err)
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
		m.scroll, m.tabRow = 0, "" // (landed on anew, back on it too)
	}
	m.cursor = to
	if m.held != nil && m.visible[to].Key != m.held.key { // moved off it: where it belongs now, if anywhere
		m.refilter()
	}
}

// shipped: whether the row of that key, selected in section sec, has just
// moved to the Outbox (merging, say): nothing left of it for me, it goes
// there at once, not held (see keepHeld), so I go on down the list, as when
// merging the pull requests a review streak approved
func (m *model) shipped(key, sec string) bool {
	outbox := groupNames[board.Shipping]
	if key == "" || sec == outbox || m.mode == projectsMode || m.mode == nextMode {
		return false
	}
	i := slices.IndexFunc(m.visible, func(v *board.Row) bool { return v.Key == key })
	return i >= 0 && groupNames[sectionOf(m.visible[i])] == outbox
}

// heldRow: the row held (see keepHeld), in the section it was in; stray: no
// longer listed there (faded, see row)
type heldRow struct {
	key, sec string
	stray    bool
}

// keepHeld: the row selected (key, at visible's at, in section sec) kept
// listed as the data changed: where it belongs still, as listed; else
// where it was, in its section, faded. Gone from the data: not
func (m *model) keepHeld(key string, at int, sec string) {
	m.held = nil
	i := slices.IndexFunc(m.rows, func(r *board.Row) bool { return r.Key == key })
	if key == "" || i < 0 {
		return
	}
	r := m.rows[i]
	j := slices.IndexFunc(m.visible, func(v *board.Row) bool { return v.Key == key })
	if j >= 0 && m.sectionKey(r) == sec {
		m.held = &heldRow{key: key, sec: sec}
		return
	}
	// It, and the rows under it (its checkouts, its tickets: with it, see
	// underHeld), out of where they'd be
	var under []*board.Row
	m.visible = slices.DeleteFunc(m.visible, func(v *board.Row) bool {
		if m.below(v, key) {
			under = append(under, v)
			return true
		}
		return v.Key == key
	})
	// Among its section's rows (the visible grouped, see list), as near
	// its place as they allow
	order := map[string]int{}
	for k, s := range m.sections() {
		order[s.key] = k
	}
	lo, hi := 0, len(m.visible)
	for k, v := range m.visible {
		switch o := order[m.sectionKey(v)]; {
		case o < order[sec]:
			lo = k + 1
		case o > order[sec] && hi == len(m.visible):
			hi = k
		}
	}
	m.visible = slices.Insert(m.visible, max(min(at, hi), lo), append([]*board.Row{r}, under...)...)
	m.held = &heldRow{key: key, sec: sec, stray: true}
}

// below: whether r is listed under the row of that key (the views of rows
// on their own: none is)
func (m *model) below(r *board.Row, key string) bool {
	if m.flat() {
		return false
	}
	for p := r.Parent; p != nil; p = p.Parent {
		if p.Key == key {
			return true
		}
	}
	return false
}

// underHeld: whether r is the row held's, or under it (in its section
// with it, see keepHeld)
func (m *model) underHeld(r *board.Row) bool {
	return m.held != nil && (r.Key == m.held.key || m.below(r, m.held.key))
}

// fromEnd: whether the tab shown sits at its end, its latest last (scroll
// counting up from it): the Agent tab, the Discussion tab (a ticket's
// comments, a pull request's, oldest first: see discussionStops)
func (m *model) fromEnd() bool {
	switch m.shownTab() {
	case tabAgent:
		return true
	case tabDiscussion:
		r := m.selected()
		return r != nil && r.Issue == nil
	}
	return false
}

// detailDown, detailUp: the details scrolled a line (see fromEnd: there,
// scroll counts up from the end)
func (m *model) detailDown() {
	if m.fromEnd() { // (past its end, as far as the inline prompt hides: see paneBody)
		m.scroll = max(m.scroll-1, -m.pastEnd)
	} else {
		m.scroll++
	}
}

func (m *model) detailUp() {
	if m.fromEnd() {
		m.scroll++
	} else {
		m.scroll = max(m.scroll-1, 0)
	}
}

// detailEdge: the details scrolled to their end (else their top), as far
// as they go (see paneBody: it keeps the scroll within them, the Agent
// tab's, a ticket's Discussion tab's up from its end, see fromEnd)
func (m *model) detailEdge(end bool) {
	m.fileOn = "" // (w from the window's top again, see fileAtop)
	if end == m.fromEnd() {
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
// stepped through; over the list, the cursor a row on, as j, k; on the help
// page, it scrolled (nothing while a dialog is up). Whether it did
func (m *model) wheel(msg tea.MouseMsg) bool {
	if by := map[tea.MouseButton]int{tea.MouseButtonWheelDown: wheelLines, tea.MouseButtonWheelUp: -wheelLines}[msg.Button]; m.help && m.confirm == nil && by != 0 {
		m.scrollHelp(by)
		return true
	}
	listW, detailW := m.panes()
	inline := m.ask != nil && (m.ask.pane || m.ask.talk != nil) || m.answer != nil // (its Agent tab's prompt, comment mode's box, a request's card: the tab scrolled, no more)
	if m.help || m.confirm != nil || m.ask != nil && !inline || m.picker != nil || m.pool != nil || msg.Action != tea.MouseActionPress ||
		msg.Y < 0 || msg.Y >= m.listHeight() {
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
	if tabs { // over the details: the next tab, the previous one (as ctrl+tab, ctrl+shift+tab)
		if detailW == 0 || msg.X < listW || inline {
			return false
		}
		m.stepTab(dir)
		return true
	}
	if detailW == 0 || msg.X < listW {
		if inline {
			return false
		}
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

// full: whether the details are across the window, made so (tab)
func (m *model) full() bool { return m.detailFull }

// detailShown: whether the details show: always, beside the list (from
// splitMin columns: a narrower window, the list alone), across the window
// once made full (tab). Its size not known yet: as shown
func (m *model) detailShown() bool {
	return m.detailFull || m.width == 0 || m.width >= splitMin
}

// edit: a key on r's fields, the same on every row it applies to: s its
// state (a ticket's status, a Sentry issue's, a pull request's lifecycle:
// draft, merge, close), a whom it's assigned to (a pull request: its reviewers); a
// ticket's p priority, l labels, P project; e a pull request's comments
// acknowledged, or not (as gmail archives), a done ticket's talk (see
// acknowledgeTalk); p a pull request's agent to
// push its changes (see pushFor)
func (m *model) edit(k string, r *board.Row) tea.Cmd {
	switch {
	case r.Ticket != nil:
		if f := map[string]func(*board.Row) tea.Cmd{"s": m.setStatus, "a": m.assign, "p": m.setPriority,
			"l": m.labels, "P": m.moveTicket, "e": m.acknowledgeTalk}[k]; f != nil {
			return f(r)
		}
	case r.Issue != nil && k == "s":
		return m.setIssueStatus(r)
	case r.Issue != nil && k == "a":
		return m.assignIssue(r)
	case prRow(r) && k == "s": // (see prstatus.go)
		return m.prStatus(r)
	case prRow(r) && k == "a": // (see reviewers.go)
		return m.requestReviews(r)
	case prRow(r) && k == "e": // (see ack.go)
		return m.acknowledge(r)
	case r.Ticket == nil && r.Issue == nil && r.Task != "" && k == "p": // (a checkout of it too, as f)
		return m.pushFor(r)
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

// nextWaiting: the cursor on the next row needing me, or whose agent is idle
// (dir: 1, else -1 the previous one), past the end back at the start; none
// shown: said so
func (m *model) nextWaiting(dir int) {
	n := len(m.visible)
	for i := 1; i <= n; i++ {
		if at := ((m.cursor+dir*i)%n + n) % n; m.visible[at].NeedsMe || m.visible[at].Agent == "idle" {
			m.move(at)
			return
		}
	}
	m.say("Nothing needs you here, no agent idle")
}

// clickPic: a left click on an image, a link (see notePics, noteLinks): it
// opened (one deck shows: peeked at, see peek.go; nil: none there, or a
// dialog up)
func (m *model) clickPic(msg tea.MouseMsg) tea.Cmd {
	if m.help || m.confirm != nil || m.ask != nil || m.picker != nil || m.pool != nil || msg.Action != tea.MouseActionPress ||
		msg.Button != tea.MouseButtonLeft {
		return nil
	}
	for _, s := range m.picSpots {
		if msg.Y == s.y && msg.X >= s.x && msg.X < s.end {
			if peekOf(s.url) != nil { // (one deck shows: peeked at, over it, see peek.go)
				return tea.Batch(m.openPeek(s.url), func() tea.Msg { return nil })
			}
			return m.browse(s.url, s.url)
		}
	}
	return nil
}

// click: a left click, on the list: the cursor on the row there (the row
// selected already: its details full screen, as tab); on a tab of the
// details': that tab. A right click, anywhere: out of full screen (as tab
// again). Nothing while a dialog or the help is up.
// Whether it did
func (m *model) click(msg tea.MouseMsg) bool {
	if m.help || m.confirm != nil || m.ask != nil || m.answer != nil || m.picker != nil || m.pool != nil || msg.Action != tea.MouseActionPress {
		return false
	}
	if msg.Button == tea.MouseButtonRight { // full screen left
		if !m.full() {
			return false
		}
		m.detailFull = false
		return true
	}
	if msg.Button != tea.MouseButtonLeft {
		return false
	}
	listW, detailW := m.panes()
	line := msg.Y
	if detailW == 0 || msg.X < listW {
		if line < len(m.shownRows) && m.shownRows[line] == doneLine {
			m.showDone = true
			m.refilter()
			return true
		}
		if line >= len(m.shownRows) || m.shownRows[line] < 0 || m.shownRows[line] >= len(m.visible) {
			return false
		}
		if at := m.shownRows[line]; at == m.cursor {
			m.detailFull = true // (selected already: clicked again, as tab)
		} else {
			m.move(at)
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
	m.pin.key = "" // (its line: this one, see viewList)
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
	m.pin.key = ""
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
	m.tab = (t + tabCount) % tabCount
	m.scroll = 0
	if r := m.selected(); r != nil {
		m.tabRow = r.Key
	}
}

// stepTab: the tab d after the one shown, in r's order (see tabOrder)
func (m *model) stepTab(d int) {
	order := m.tabOrder(m.selected())
	if len(order) == 0 {
		return
	}
	at := max(slices.Index(order, m.shownTab()), 0)
	m.setTab(order[(at+d+len(order))%len(order)])
}

// noPR: r a row with no pull request (local work, its branch not pushed),
// not a Sentry issue's nor a ticket's: no Overview tab, no Discussion tab
func noPR(r *board.Row) bool {
	return r != nil && r.Issue == nil && r.Ticket == nil && detailKey(r) == ""
}

// agentTabShown: whether r's Agent tab has anything to show: its agent's
// transcript, or why one wasn't started
func (m *model) agentTabShown(r *board.Row) bool {
	return r != nil && (r.Session != "" || m.eggFor(r) != noEgg) // (its agent on its way too: see spawnFor)
}

// shownTab: the tab shown: the one chosen on the row selected, while it
// has it; else where the row lands (see landTab), as chosen: held as it
// changes (-1: no tab at all). Its work's Code or Pending tab chosen, its
// diff not fetched yet (deck --detail code): where it lands meanwhile, the
// choice kept for once it's there
func (m *model) shownTab() int {
	r := m.selected()
	if r == nil {
		return m.tab
	}
	early := m.tab == tabDiff && workDiff(r) && (m.diffs[diffKey(r)] == nil || m.pendingAwaited(r)) ||
		m.tab == tabPending && !workDiff(r) && pendingKey(m.pendingDir(r)) != "" && m.pendingOf(r) == nil || // (local work's: there already, see pendingShown)
		m.tab == tabJobs && r.Session != "" && !m.crewRead(r.Session)
	if m.tabRow == r.Key && early {
		return m.landTab(r)
	}
	order := m.tabOrder(r)
	if m.tabRow == r.Key && m.tab == tabDiff && !slices.Contains(order, tabDiff) && slices.Contains(order, tabPending) {
		m.tab = tabPending // (its work all pending: its Code there, see codeShown)
	}
	if m.tabRow != r.Key || !slices.Contains(order, m.tab) {
		m.tab, m.tabRow = m.landTab(r), r.Key
	}
	return m.tab
}

func (m *model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	defer m.trackLevels() // (after sessions: their levels as they made them)
	defer m.sessions()    // (after look: a row looked at, its session's done seen)
	defer m.look()        // (the row looked at, seen: see seen.go)
	switch msg.(type) {
	case clockMsg, spinner.TickMsg, glowMsg, crewMsg: // (the shown tab as it was: see tabLines)
	default:
		m.gen++
	}
	switch msg.(type) {
	case palette, codeMsg, picMsg, tea.WindowSizeMsg: // (the colors, the images, a cell's size: all that's drawn with them)
		m.paints++
	}
	switch msg := msg.(type) {
	case poolMsg, poolSizeMsg, poolDoneMsg:
		return m, m.poolUpdate(msg)
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if pics.on { // (the font's size changed, maybe: the images' sizes with it)
			measureCells()
			forgetRenders()
		}
		// Sized (the pane shown, or not): the details fetched at once, not
		// on the first second
		return m, tea.Batch(m.fetchDetails(), m.prefetchDetails())
	case clockMsg:
		m.now = time.Time(msg)
		m.flushSeen()
		m.flushLevels()
		return m, tea.Batch(clock(), m.pollTranscript(), m.fetchDetails(), m.prefetchDetails(), m.prefetchRefs(), m.spinIfBusy(), fetchPics(),
			m.glowTick(), m.peekFetch(), m.seeDone(), m.askRunning(), m.countDirty(), m.countAgents(), m.readCrew())
	case glowMsg:
		m.glowArmed, m.glowAt = false, time.Time(msg)
		return m, m.glowTick()
	case picsWantedMsg:
		return m, fetchPics()
	case dirtyMsg:
		return m, m.gotDirty(msg)
	case countedMsg:
		return m, m.gotCounted(msg)
	case runningMsg:
		m.gotRunning(msg)
	case codeWantedMsg:
		return m, fetchCode()
	case codeMsg:
		gotCode(msg)
	case nextMsg:
		return m, m.goNext(msg.top)
	case picMsg:
		gotPic(msg)
	case answerSentMsg:
		m.gotAnswerSent(msg)
	case projectMsg:
		return m, m.openProject(msg)
	case showMsg:
		m.wanted, m.wantedAt = string(msg), time.Now()
		return m, m.showWanted()
	case liveMsg:
		return m, m.gotLive(msg)
	case transcriptMsg:
		return m, m.gotTranscript(msg)
	case crewMsg:
		return m, m.gotCrew(msg)
	case notesSentMsg:
		m.gotNotesSent(msg)
		return m, nil
	case promptSentMsg:
		m.gotPromptSent(msg)
	case diffMsg:
		m.gotDiff(msg)
	case noiseMsg:
		m.gotNoise(msg)
	case viewedMsg:
		return m, m.gotViewed(msg)
	case viewSyncedMsg:
		return m, m.gotViewSynced(msg)
	case pendingChangedMsg:
		return m, m.gotPendingChanged(msg)
	case detailMsg: // (the next prefetch at once: not on the next second)
		m.gotDetails(msg)
		return m, tea.Batch(m.fetchLogs(msg.key), m.rowBehind(msg.key), m.prefetchDetails())
	case logsMsg:
		m.gotLogs(msg)
	case issueMsg:
		m.gotIssue(msg)
	case ticketMsg:
		m.gotTicket(msg)
		return m, m.prefetchDetails()
	case spawnMsg:
		m.gotSpawn(msg)
	case imageMsg:
		if m.ask != nil {
			m.ask.addImage(msg.path)
		}
	case imageErrMsg:
		m.failed("%s", msg.err)
	case pasteTextMsg: // no image: the input pastes the clipboard's text
		if m.ask != nil {
			return m, m.ask.update(tea.KeyMsg{Type: tea.KeyCtrlV})
		}
	case refsFetchedMsg:
		m.refsBusy = false
	case pollMsg:
		m.pollArmed = false
		return m, m.pollShown()
	case boardMsg:
		m.now = time.Now()
		m.setRows(msg.rows, msg.status, true)
		m.unspawned = m.readUnspawned()
		return m, tea.Batch(m.fetchDetails(), m.pruneAcked(), m.pruneRefs(), m.showWanted(), m.showStarted()) // the one shown, its row changed (see setRows); the others prefetched
	case notesMsg: // an agent wrote one (see watchNotes)
		m.notes = msg
		return m, nil
	case palette: // the color scheme switched
		msg.apply()
		for _, log := range m.logs { // rendered in the old one
			log.width = 0
		}
		forgetRenders()
		forgetCode()
	case touchedMsg: // (an agent's change, see gotTouched)
		return m, m.gotTouched(msg)
	case settingsMsg:
		s := settings.Load() // (mine, edited: at once)
		m.noise, m.specs, m.shortNames = s.GitHub.Noise, s.SpecPatterns(), s.ShortNames()
		if time.Since(m.ownSettings) < 2*time.Second { // deck's own (see pinSpaces): applied already
			return m, nil
		}
		if m.refreshing { // its trackers may have read them before: run again once over
			m.refreshAgain = true
			return m, nil
		}
		return m, m.refreshAll()
	case signedInMsg:
		return m, m.signedIn(msg.err)
	case refreshedMsg:
		m.refreshing = false
		if m.refreshAgain {
			m.refreshAgain = false
			return m, m.refreshAll()
		}
	case syncedMsg:
		if len(msg.failed) > 0 { // its last known state kept: said, as the status line does after r
			m.failed("%s: not refreshed (%s failed)", m.labelOf(msg.key), strings.Join(msg.failed, ", "))
		}
		if !msg.edit {
			m.release(msg.key) // listed now (its row reloads from the caches refreshed)
			return m, m.staleRow(msg.key)
		} else if m.editing[msg.key]--; m.editing[msg.key] <= 0 { // listed now: the edit, no longer
			delete(m.editing, msg.key)
			delete(m.edits, msg.key)
		}
	case described:
		return m, m.gotDescribed(msg)
	case settingsEdited:
		return m, m.gotSettingsEdited(msg)
	case nvimReady:
		return m, m.gotNvimReady(msg)
	case nvimOver:
		return m, m.gotNvimOver(msg)
	case nvimStopped:
		return m, m.gotNvimStopped(msg)
	case notesSpawned:
		m.gotNotesSpawned(msg)
	case spawnEndedMsg:
		if at, ok := m.spawns[msg.key]; ok && at.Equal(msg.at) && !msg.underWay {
			delete(m.spawns, msg.key) // none coming: why, told (see eggFor)
		}
		m.unspawned = m.readUnspawned()
	case doneMsg:
		if msg.failed && msg.undo != nil {
			msg.undo()
		}
		if msg.failed {
			m.failed("%s", msg.note)
		} else if msg.nothing {
			m.say("%s", msg.note)
		} else if msg.note != "" {
			m.told("%s", msg.note)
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
			m.relist() // (the row edited, held: see keepHeld)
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
		// Its details fetched again at once too (what was done shows there
		// without waiting on the trackers), and once they're over (what
		// they tell may change them: a merge group's commit, say)
		return m, tea.Batch(m.startSpinner(), synced(false), m.staleRow(key))
	case listMsg:
		return m, m.gotList(msg)
	case reviewersMsg:
		return m, m.gotReviewers(msg)
	case concernsMsg:
		m.release(syncKey(msg.row)) // the check over (queueing it holds it again)
		return m, m.concerns(msg.row, msg.concerns)
	case promptPlan:
		return m, m.gotPromptPlan(msg)
	case toldNote: // (its notification not shown: the bottom line)
		if msg.failed {
			m.warn("%s", msg.text)
		} else {
			m.say("%s", msg.text)
		}
	case noteMsg:
		if msg.failed {
			m.failed("%s", msg.text)
		} else {
			m.say("%s", msg.text)
		}
	case askMsg:
		if msg.to != m.ask {
			return m, nil
		}
		return m.Update(msg.msg)
	case costMsg:
		m.gotCost(msg)
	case mcpMsg:
		return m, m.gotServers(msg)
	case mcpSignedMsg:
		return m, m.gotSigned(msg)
	case settleMsg:
		return m, m.gotSettle(msg)
	case commandsMsg:
		if m.ask != nil {
			m.ask.skills, m.ask.told = msg, true
		}
	case skillsMsg:
		if m.ask != nil && len(msg) > 0 && !m.ask.told { // (none told, its harness failing: those known kept)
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
	case peekHeadMsg:
		m.gotPeekHead(msg)
	case tea.MouseMsg:
		if m.peekShown() != nil && m.confirm == nil {
			return m, m.peekMouse(msg)
		}
		if m.picker != nil && !m.help && m.confirm == nil && (m.ask == nil || m.ask.pane) { // (as View shows it)
			return m, m.pickerMouse(msg)
		}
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
		if m.peekShown() != nil && m.confirm == nil {
			return m, m.peekKey(msg)
		}
		cmd := m.key(msg)
		// What the Agent tab now shows, read at once
		return m, tea.Batch(cmd, m.pollTranscript(), m.fetchDetails(), m.spinIfBusy())
	default:
		// The focused input's own (the clipboard ctrl+v read): back to it
		var cmd tea.Cmd
		switch p := m.peekShown(); {
		case p != nil && p.search.typing:
			m.inPeek(p, func() { cmd = m.searchInput(msg) })
		case m.ask != nil:
			cmd = m.ask.update(msg)
		case m.filtering:
			m.filter, cmd = m.filter.Update(msg)
			m.refilter()
		case m.search.typing:
			cmd = m.searchInput(msg)
		}
		return m, cmd
	}
	return m, nil
}

func (m *model) key(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()
	switch {
	case k == "ctrl+c": // (a box discarded, see discard.go; q quits)
		cmd, taken := m.cancelKey()
		if !taken {
			return m.interruptAgent()
		}
		return cmd
	case k == "ctrl+s": // (whatever's open, left as it is: see nvim.go)
		return m.gitKey()
	case k == "ctrl+z":
		if cmd, ok := m.undoDiscard(); ok {
			return cmd
		}
	}
	switch {
	case m.confirm != nil:
		return m.confirmKey(msg)
	case m.answer != nil:
		return m.answerKey(msg)
	case m.ask != nil && m.ask.pane && m.inlineOn(m.selected()) == nil: // (its row gone from under it: closed, kept)
		m.closeInline()
		return nil
	case m.ask != nil:
		return m.askKey(msg)
	case m.picker != nil:
		return m.pickerKey(msg)
	case m.pool != nil && !m.help:
		return m.poolKey(k)
	case m.help:
		return m.helpKey(k)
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

	if m.search.typing {
		return m.searchKey(msg)
	}

	if m.chord == "" { // (line mode's keys, see lines.go; comment mode's, talk.go)
		if cmd, ok := m.lineKey(k); ok {
			return cmd
		}
		if cmd, ok := m.talkKey(k); ok {
			return cmd
		}
	}

	// g, then a second key: gg the first row, g? the keys, gp the projects pinned
	// (pins.go). z, then a second key: zz the cursor's line centered, za
	// closed tickets shown or hidden (as vim's, a fold toggled). y, then a
	// second key: yy the row's page copied (o opens it). Another: nothing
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
			if m.talkOn() { // (comment mode's: its first comment, see talkable)
				m.talkTo(talkFirst(m.paneStops, -1))
			} else if m.lineOn() { // (line mode's: its first row, the file's head, see lines.go)
				m.lines.at, m.lines.stop, m.lines.follow = 0, "", true
			} else if m.full() {
				m.detailEdge(false)
				m.jumpHunk(-2) // (its first hunk marked, see hunks.go)
			} else {
				m.move(0)
			}
		case "g?":
			m.help, m.helpTop = true, 0
		case "gp": // wherever, whatever the row
			return m.pinSpaces()
		}
		return nil
	}

	half := max(m.listHeight()/2, 1) // (a window a few lines high: a line still)
	// The details full (tab): the moves move in them, as in a vim buffer;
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
			m.jumpHunk(2) // (its last hunk marked, see hunks.go)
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
		case "þ", "ß": // (see hunks.go; the Agent tab: from prompt to prompt, see landPrompt)
			dir := map[string]int{"þ": 1, "ß": -1}[k]
			if m.shownTab() == tabAgent {
				m.promptJump = dir
			}
			m.jumpHunk(dir)
			return nil
		case "ctrl+n", "ctrl+p": // a diff a file at a time: file to file (see focus.go); else a row still
			if m.focused() && len(m.focusSpans) > 0 { // (files to show: the last one, none further, stays)
				m.stepFile(map[string]int{"ctrl+n": 1, "ctrl+p": -1}[k])
				return nil
			}
		case "Þ", "ẞ": // (the list's sections: not full screen)
			return nil
		case "ctrl+k":
			m.alternate(m.selected())
			return nil
		case "ctrl+t":
			m.pickFile(m.selected())
			return nil
		}
	}
	if t := tabOfKey(k); t >= 0 { // a tab by its kind, wherever its pill (see tabKeys)
		m.showTabKind(t)
		return nil
	}
	switch k {
	case "q", "à": // (à: my vim's; ctrl+c: whatever is open, see above)
		return m.quit()
	case "esc": // the search's matches lit no more, else the filter cleared (full screen: kept, tab leaves it); never quits (q does)
		if m.search.query != "" {
			m.search.query = ""
		} else if m.filter.Value() != "" {
			m.filter.SetValue("")
			m.refilter()
		}
	case "j", "down", "ctrl+n": // (j, k full screen: a line, see above; ctrl+n, ctrl+p: a row still, but on a file)
		m.move(m.cursor + 1)
	case "k", "up", "ctrl+p":
		m.move(m.cursor - 1)
	case "pgdown", "pgup": // the details shown, half their height (drawn: kept in them, see paneBody)
		if m.detailShown() {
			for range half {
				if k == "pgup" {
					m.detailUp()
				} else {
					m.detailDown()
				}
			}
		}
	case "g", "z", "y": // (a second key, see above)
		m.chord = k
	case "home", "end": // the details shown, to their top, their end; else the list, as gg, G
		if m.detailShown() {
			m.detailEdge(k == "end")
		} else if k == "home" {
			m.move(0)
		} else {
			m.move(len(m.visible) - 1)
		}
	case "G":
		m.move(len(m.visible) - 1)
	case "c": // what's written on the tab shown: comment mode (Discussion, see talk.go), lines (Code, full screen: lines.go), its description (Overview: describe.go)
		if r := m.selected(); r != nil && !m.busyOn(r) && m.detailShown() {
			switch tab := m.shownTab(); {
			case m.focused() && m.linesHere(r): // (a work's: notes for its agent, see worknotes.go)
				return m.enterLines(r)
			case tab == tabDiscussion:
				return m.enterTalk()
			case tab == tabMain && (prRow(r) || r.Ticket != nil):
				return m.editDescription(r)
			}
		}
	case "C": // a new comment (Discussion, see comment.go)
		if r := m.selected(); r != nil && !m.busyOn(r) && m.detailShown() && m.shownTab() == tabDiscussion {
			return m.newComment(r)
		}
	case "v": // my review submitted, or discarded (see submit.go)
		if r := m.selected(); r != nil && !m.busyOn(r) {
			return m.submitReview(r)
		}
	case "s", "a", "p", "l", "P", "e": // its fields, whatever the row (see edit)
		if r := m.selected(); r != nil && !m.busyOn(r) {
			return m.edit(k, r)
		}
	case "þ", "ß": // the next row needing me or with an idle agent, the previous one (as ]], [[ in my vim)
		m.nextWaiting(map[string]int{"þ": 1, "ß": -1}[k])
	case "Þ", "ẞ": // the next section, the previous one
		m.nextSection(map[string]int{"Þ": 1, "ẞ": -1}[k])
	case "ctrl+d", "ctrl+u": // as in vim: the list half a page on, the cursor where it was on screen
		if k == "ctrl+u" {
			m.halfPage(-1, half)
		} else {
			m.halfPage(1, half)
		}
	case "tab": // the details across the window, the list hidden; back beside it
		m.detailFull = !m.detailFull
	case "alt+tab", "alt+shift+tab": // ctrl+tab, ctrl+shift+tab: kitty sends these in deck (Bubble Tea can't tell them from tab); a narrow window's list alone: nothing
		if m.detailShown() {
			m.stepTab(map[string]int{"alt+tab": 1, "alt+shift+tab": -1}[k])
		}
	case "é", "?": // the details searched, on, back (see search.go; é: my vim's /)
		return m.openSearch(k == "?")
	case "n", "N":
		m.searchNext(map[string]int{"n": 1, "N": -1}[k])
	case "ç": // the agents' worktrees (see worktrees.go)
		return m.openPool()
	case "b", "u": // a view, again: the stages'
		v := map[string]mode{"b": projectsMode, "u": nextMode}[k]
		if m.mode == v {
			v = stagesMode
		}
		m.detailFull = false // (another row: beside the list)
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
	case "A": // my note on it (see notes.go)
		if r := m.selected(); r != nil {
			return m.annotate(r)
		}
	case "ctrl+f":
		m.filtering = true
		m.filter.CursorEnd()
		return m.filter.Focus()
	case "r":
		return m.refreshAll()
	case "L": // Linear signed in again (see signin.go)
		return m.signIn()
	case "alt+,", "ctrl+,": // (ctrl+,: kitty sends alt+, in deck, see editsettings.go)
		return m.editSettings()
	case "h": // (see noise.go; an agent's tools: see tools.go)
		if m.detailShown() && m.shownTab() == tabAgent {
			m.toggleTools()
			return nil
		}
		m.toggleNoise(m.selected())
	case "w": // (see viewed.go)
		return m.toggleViewed(m.selected())
	case "ctrl+k": // (full screen, see focus.go)
		m.alternate(m.selected())
	case "ctrl+t": // (see focus.go)
		m.pickFile(m.selected())
	default:
		if r := m.selected(); r != nil {
			return m.action(k, r)
		}
	}
	return nil
}
