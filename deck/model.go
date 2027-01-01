package main

import (
	"deck/agentd/wire"
	"deck/archive"
	"deck/board"
	"deck/clean"
	"deck/files"
	"deck/glyphs"
	"deck/settings"
	"deck/source"
	"deck/theme"
	"deck/transcript"
	"deck/ui"
	"fmt"
	"maps"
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
)

const (
	tabAgent = iota
	tabJobs  // what its agent runs in the background: in the Agent tab's place, $ going from one to the other
	tabMain  // what the row is: a pull request's checks and description, a ticket's, an issue's
	tabActivity
	tabDiff // a pull request's, the work checked out (local, a ticket's, an issue's)
	_       // Pending and Uncommitted once: kept on disk by number
	_
	tabNews // of the Activity tab, what's to read: in its place, 2 going from one to the other
	tabNew  // of the Code tab, what's new: in its place, 3 going from one to the other
	tabCount
)

var tabNames = [tabCount]string{"Agent", "Jobs", "Overview", "Activity", "Code", "", "", "News", "Unseen"}

type model struct {
	tabPick
	rows      []*board.Row
	visible   []*board.Row
	status    board.Status
	details   map[string]*detail   // the detail tabs' data, by pull request
	diffs     map[string]*rowDiff  // the Code tab's, by row
	marking   map[string]bool      // those being marked seen
	firstSeen map[codeSeen]bool    // those marked seen as first shown
	codeNext  map[string]time.Time // a checkout's code: not read again for a change before then
	codeLate  map[string]bool      // a change put off till then
	fetching  map[string]bool
	// details fetched before they're shown, off in tests and the demo;
	// prefetching: those being so fetched
	prefetch    bool
	prefetching map[string]bool
	// the review queue's heads: when each was last fetched, whether one is
	// under way, the queue the cached ones were last pruned to (nil: not
	// yet)
	refsAt     map[string]time.Time
	refsBusy   bool
	refsPruned *string

	width, height  int
	cursor, offset int
	// held: the row selected, kept where it was as the data changed, till I
	// move off it. pin: its line on screen, kept as rows come and go
	held *heldRow
	// the pull requests just reviewed, by row key; when their timers last ran
	lingers map[string]time.Time
	keep    func(pr string, on, bench bool) // built still, once no longer listed; nil: the demo's
	// a ticket just taken, built in till linear-issues lists it (off: its save
	// failed); nil: the demo's. rebuild: the board as last read, those in
	claim func(rec source.Record, on bool)
	// a ticket just let go, left out till linear-issues lists it as mine no
	// more (off: its save failed); nil: the demo's
	letGoOf    func(id string, on bool)
	rebuild    func() tea.Msg
	lingeredAt time.Time
	joins      map[*board.Row]*join // by their first pull request (Joined)
	nests      map[*board.Row]bool  // those drawn under the pull request they're on
	pin        struct {
		key  string
		line int
	}
	rowLines  []int
	shownRows []int // the row on each list line on screen (-1: none)
	frame     string
	listDrawn string // the list in it; "": not shown
	// its rows glowing, by line, to draw again; relight: their colors moved on
	glowRows  map[int]func() string
	relight   bool
	scrolled  bool // by the key, the wheel under way: the details, no more
	drawn     bool
	reuse     bool
	pulse     pulse
	tails     map[string]tail // the Agent tabs, by session
	older     string          // the session whose transcript is to be read from its start
	tabSpots  []tabSpot
	peeks     []*peek    // the links peeked at, the last on top
	peekOn    *board.Row // the peek's row, while it's drawn or keyed
	picSpots  []ui.PicSpot
	agentPane selectPane // the Agent tab, for the selection
	picking   *selection // nil: none
	clicked   struct {   // the last click, and how many there in a row
		at      time.Time
		x, y, n int
	}
	showDone    bool // closed tickets, others', those of projects not mine shown (za), else hidden
	seen        map[string]seenMark
	seenKept    *files.Kept[seenMark]
	levelsKept  *files.Kept[levelMark]
	seenFile    string               // where they're kept ("": not kept)
	noise       map[string][]string  // the files I don't read, by repository
	specs       []string             // what a spec is, from github.specs
	shortNames  map[string]string    // projects' short names, from agents.projects
	seeding     map[string]time.Time // the repositories whose noise is asked for (zero), or failed (when)
	noiseHidden prMarks              // the pull requests whose noise is hidden (h)
	notes       map[string]string    // my notes on rows, by noteKey
	notesDir    string               // where they're kept ("": not kept)
	keptDir     string               // where fetched details are kept ("": not kept)
	seenDirty   bool
	levelMarks  map[string]levelMark
	levelsFile  string // where they're kept ("": not kept)
	levelsDirty bool
	looking     string
	lookSince   time.Time // when I looked at it before (zero: never)
	hiddenDone  map[string]int
	hiddenTaken map[string]int
	hiddenOpen  map[string]int // up for grabs, in projects not mine
	hiddenAway  map[string]int
	awayMatch   int                      // those of every section, matching the filter
	archived    map[string]archive.Entry // by archiveKey
	away        map[*board.Row]bool      // see awayRows
	groups      map[*board.Row]string    // the archive's rows, by what they're archived with
	groupNamed  map[string]*archivedGroup
	missing     map[string]time.Time                 // those archived told no more, since when
	saveArchive func(map[string]archive.Entry) error // nil: not kept
	snoozed     string                               // the time last picked, its value
	snoozeFile  string                               // where it's kept ("": not kept)
	// The view ge was typed in, where I was there
	beforeArchive mode
	archiveFrom   place
	wheelSeq      int // the wheel's notches: a fetch once the last one rests

	title        string
	running      map[string]wire.Info // what the daemon's agents run on, by session, as last told
	runningAsked bool
	dirty        dirty
	counts       map[string]dirCount
	counting     bool
	nvimSince    time.Time
	nvims        []*nvimJob
	quitBy       time.Time // q, told what it would lose, quits until then
	nvimUp       bool      // neovim given the terminal (t, c, ctrl+,)
	detailFull   bool
	sessionBase  map[*board.Row]board.Level // the rows needing me for a session done, as the board had them
	scroll       int
	drawnScroll  int // the scroll as last drawn: which way it went since

	filter    textinput.Model
	filtering bool
	// Where I was as the filter's typing began: esc goes back there
	filterFrom place
	search     search
	// The view shown: the stages', the projects' ($, rows by Linear
	// project), or the focus view (gu)
	mode mode
	// A key waiting for its second (g: gg, gp, g?; z: zz, za; y: yy), else ""
	chord  string
	picker *ui.Picker
	pool   *poolView
	// poolDoing: what a worktrees' action does while it runs (a recreate, a
	// warm-up), shown under the view's rows, in the bar once closed; told
	// once over
	poolDoing string
	// The agents ctrl+b starts, not listed yet, by checkout
	coming map[string]*coming
	// When each checkout was last pushed by p
	pushedAt map[string]time.Time
	verifies map[string]*verify // by row
	boxAt    ui.BoxSpot         // the text box typed in, as last drawn
	// The projects' view's changes saved, shown on their rows until
	// linear-projects lists them: by row key
	edits map[string][]*rowEdit
	// rows as their trackers tell them, before their edits
	unedited map[*board.Row]board.Row
	// changes shown on details, being saved, by details key; those a fetch began
	// before
	touched   map[string]int
	overtaken map[string]bool
	// Each team's lists (states, labels, members), as Linear tells them, and
	// when; kept in listsDir too ("": not kept, as in tests)
	lists    map[string]teamList
	listsDir string
	// the agents' prompts inline, by session; kept (esc'd) in draftsDir ("":
	// not kept, as in tests), until sent and in their transcript
	drafts    map[string]promptDraft
	draftsDir string
	// the other texts left unsent, kept in unsentDir ("": not kept); unsentSaved:
	// as last written there, by file
	unsentDir   string
	unsentSaved map[string]string
	pending     map[string][]pendingPrompt
	sends       int
	// requests agents ask, pending, by session; the card I'm in; answered
	// ones, not yet gone (by session, their id)
	requests map[string]*agentRequest
	answer   *answering
	answered map[string]string
	// cards left, by session: gone back to where I was, while it asks the same
	left map[string]*answering
	// When each tracker was last rerun for a row behind its details: once a
	// minute at most
	caughtUp map[string]time.Time
	// Pull requests whose details changed, since when: their rows to catch up
	behind       map[string]time.Time
	listsReading map[string]bool

	spin       spinner.Model
	spinning   bool
	refreshing bool
	// The settings edited while refreshing: refreshed again once over
	refreshAgain bool
	// signing in to Linear (L): its browser's answer awaited
	signingIn bool
	// skillsIn: the skills an agent can call, by the folder it starts in, as
	// told last; a prompt opened there again is listed at once, asked again
	// behind
	skillsIn map[string][]skill
	cols     colsKept
	// gen: bumped by each message but the clock's, the spinner's; the tab
	// shown, its lines as built last
	gen      int
	paints   int
	tabCache struct {
		key   tabKey
		lines []string
		stops []stop
		marks diffMarks
	}
	// Hunk jumps (þ, ß): the hunks of the diff drawn last (none: another
	// tab); the jump asked (1 on, -1 back; 2, -2: to the last, the first; gg
	// G); the hunk it went to (another scroll since: from where it's at)
	paneHunks           []int
	paneFiles           []fileSpan
	fileJump            string
	fileScroll          int
	fileWas, fileOn     string
	viewed              map[string]*prViewed
	hunkJump            int
	promptJump          int // a jump asked in the Agent tab: 1 the next prompt, -1 the previous one, made as it is drawn
	hunkScroll, hunkWas int
	hunkOn              string
	fileHunk            int // fileJump's: its hunk to show too (1: its first; 0: none)
	// A file at a time (full screen): the file shown, by pull request. The
	// files of the diff drawn last, the one shown (-1: none left to read),
	// and its noise hidden; beside the list, all of them
	focusFiles             focusMarks
	focusSpans, focusNoise []fileSpan
	focusHunks             []int
	focusCodes, paneCodes  []codeRow
	paneDrop               int // the tab's first line dropped as drawn (its top border)
	paneFoot               []string
	focusAt                int
	focusTab               string
	drawnTab               string
	drawnFull              bool
	drawnSpans             []fileSpan
	drawnHunks             []int
	drawnNoise             []fileSpan
	filePick               string              // ctrl+t off a diff: the Code tab whose files to pick from once drawn
	leftTexts              map[string]leftText // by ask.leftKey
	talkDrafts             map[string]talkDraft
	undescribed            map[string]undescribed // by syncKey
	discard                *discarded             // the box last discarded (ctrl+c), to bring back (ctrl+z)
	workNotes              map[string][]*workNote // notes on agents' work, by its diff's key
	noteIDs                int
	// Comment mode (c on the Activity tab): its cursor (nil: off); the
	// stops of the tab drawn last, the lines of it shown (from, to)
	talk             *talkCursor
	lines            *lineCursor
	paneStops        []stop
	paneFrom, paneTo int
	// The rows being refreshed alone, their reruns under way, the loading
	// bar over their CI and review meanwhile: by row key
	syncing map[string]int
	// The reruns of rows' edits under way, by row key: each edit held on its
	// row until the last is over
	editing  map[string]int
	loadedAt time.Time
	now      time.Time

	note       string
	noteFailed bool
	noteUntil  time.Time
	failUntil  time.Time // a refresh's failure told until then

	help    bool // the keys' page (g?)
	helpTop int
	confirm *confirm
	ask     *ask

	logs        map[string]*agentLog
	reading     map[string]bool
	crews       map[string]transcript.Crew
	crewsOf     map[string]*transcript.Crews
	jobsCleared map[string]time.Time // by session: its jobs over by then, hidden
	clearedFile string
	// A check of the shown one's due
	wanted    string
	wantedAt  time.Time
	startedIn string // a project's checkout an agent was started in, to show as it comes, when
	startedAt time.Time
	project   *projectMsg // one asked for behind neovim, for once it's over
	live      *liveAgent
	toolsOpen bool
	liveAsked string // the last one to be, when
	liveAt    time.Time
	pollArmed bool
	// The Thinking label's glow: its frame due, its time
	glowArmed bool
	glowAt    time.Time

	sigs  map[string]string
	flash map[string]time.Time
	// spawns: rows an agent was asked for from here (f, s), since then
	spawns       map[string]time.Time
	spawnsBelow  map[string]time.Time // those with an agent on a checkout of theirs, since when
	spawnPrompts map[string]string
	// How far past its end the Agent tab scrolls: as much as its inline
	// prompt hides, open
	pastEnd int
	// The rows the Agent tab's input box took, last drawn unfocused: kept as
	// it's focused
	boxRows int
	boxRow  string // whose: the row's key

	// When deck wrote the settings last: the change seen then its own,
	// nothing to refresh
	ownSettings time.Time

	// What runs outside: a script, detached; a shell library's function; the
	// trackers; a browser window jumped to. Tests stub them
	act         func(env []string, name string, args ...string) (exited <-chan error, err error)
	sh          func(fn string, args ...string) (string, error)
	refresh     func(trackers ...string) tea.Cmd
	reload      func() tea.Msg // the board, from the caches
	login       func() error
	where       func(session string) (path, harness string) // nil: no transcript read
	focus       func(url string) bool
	clip        func(text string) error
	exec        func(c *exec.Cmd, done tea.ExecCallback) tea.Cmd                     // a program given the terminal
	job         func(j *nvimJob, done func(stopped bool, err error) tea.Msg) tea.Cmd // a neovim, that ctrl+z suspends
	notify      func(failed bool, text string)                                       // a notification; nil: the bottom line
	jobLogs     map[string][]logLine
	readingLogs map[string]bool
	issues      map[string]*issueEvent
	tickets     map[string]*ticketDetail
	since       map[string]time.Time      // tickets' last updates, by row: a later one, their details are behind
	projects    map[string]*projectDetail // by their rows' keys

	// Why agents weren't started, read again as the board reloads and
	// agent-pr ends; dismissed with x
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
	settingsMsg  struct{}
	syncedMsg    struct {
		key    string
		edit   bool
		held   bool // edited and held till now
		failed []string
	}
)

func itoa(n int) string        { return strconv.Itoa(n) }
func lower(s string) string    { return strings.ToLower(s) }
func dirExists(d string) bool  { st, err := os.Stat(d); return err == nil && st.IsDir() }
func clock() tea.Cmd           { return tea.Tick(time.Second, func(t time.Time) tea.Msg { return clockMsg(t) }) }
func (m *model) Init() tea.Cmd { return tea.Batch(clock(), m.warmLists(false), m.resumeVerifies()) }

func count[T any](l []T, is func(T) bool) int {
	n := 0
	for _, x := range l {
		if is(x) {
			n++
		}
	}
	return n
}

func newModel(rows []*board.Row, status board.Status, filter string) *model {
	f := textinput.New()
	f.Prompt = ""
	f.Cursor.SetMode(cursor.CursorHide) // the terminal's instead
	f.SetValue(filter)
	now := time.Now()
	m := &model{
		filter: f, search: newSearch(), spin: spinner.New(spinner.WithSpinner(spinner.Spinner{Frames: glyphs.Spin, FPS: time.Second / 8}),
			spinner.WithStyle(theme.Blue)),
		now: now, details: map[string]*detail{}, sigs: map[string]string{}, flash: map[string]time.Time{}, spawns: map[string]time.Time{}, spawnsBelow: map[string]time.Time{}, spawnPrompts: map[string]string{},
		logs: map[string]*agentLog{}, reading: map[string]bool{}, crews: map[string]transcript.Crew{}, crewsOf: map[string]*transcript.Crews{}, fetching: map[string]bool{},
		drafts: map[string]promptDraft{}, pending: map[string][]pendingPrompt{},
		requests: map[string]*agentRequest{}, left: map[string]*answering{}, answered: map[string]string{},
		jobLogs: map[string][]logLine{}, readingLogs: map[string]bool{}, issues: map[string]*issueEvent{},
		tickets: map[string]*ticketDetail{}, since: map[string]time.Time{}, projects: map[string]*projectDetail{}, hiddenDone: map[string]int{}, hiddenTaken: map[string]int{}, hiddenOpen: map[string]int{}, seen: map[string]seenMark{}, notes: map[string]string{},
		act: spawn, sh: helper, refresh: refreshTrackers, reload: func() tea.Msg { return nil }, login: portalLogin, where: whereTranscript, focus: focusPage, clip: copyText, exec: tea.ExecProcess,
		readUnspawned: source.Unspawned, dismiss: source.DismissUnspawned,
	}
	m.setRows(rows, status, false)
	return m
}

func sig(r *board.Row) string {
	return fmt.Sprintf("%d|%s|%v|%s|%s|%s|%d|%d|%d|%d|%d|%d|%d|%v|%s|%s", r.Drafts, r.CI, r.CIRunning, r.Stack, r.Review, r.Agent, r.QueuePos, r.Threads,
		r.Comments, r.Said, r.Ahead, r.Changed, r.Stage, r.NeedsMe, r.Title, r.Base)
}

func (m *model) setRows(rows []*board.Row, status board.Status, flash bool) {
	rows = board.Headed(m.withComing(m.withLingers(rows)), status.Spaces)
	seen := map[string]string{}
	for _, r := range rows {
		s := sig(r)
		if old, ok := m.sigs[r.Key]; flash && old != s {
			m.flash[r.Key] = m.now.Add(3 * time.Second)
			// Its details were fetched before it changed: the pane agrees
			// with its row
			if d := m.details[detailKey(r)]; ok && d != nil {
				d.stale()
			}
			if d := m.diffs[diffKey(r)]; ok && d != nil {
				d.stale()
			}
			if d := m.diffs[workKey(m.codeDir(r))]; ok && d != nil {
				d.stale()
			}
		}
		if r.Ticket != nil && r.Since.After(m.since[r.Key]) {
			if d := m.tickets[r.Ticket.ID]; d != nil && !m.since[r.Key].IsZero() {
				d.stale()
			}
			m.since[r.Key] = r.Since
		}
		seen[r.Key] = s
	}
	m.tookQueued(m.status.Turns, status.Turns)
	if f := failure(status); f != "" && f != failure(m.status) { // told a while, as it comes
		m.failUntil = m.now.Add(failShown)
	}
	m.sigs, m.rows, m.status, m.loadedAt = seen, rows, status, m.now
	maps.DeleteFunc(m.unedited, func(r *board.Row, _ board.Row) bool { return !slices.Contains(m.everyRow(), r) })
	for _, r := range rows { // saved, not listed yet
		m.editAgain(r)
	}
	m.tellCounts()
	m.comeBack()
	m.forget()
	m.trackLevels()
	m.relist()
	m.seedSeen()
	m.dropStale()
}

// forget: what's kept of rows no longer listed, as deck runs for days
func (m *model) forget() {
	details, tickets, issues, sessions, spaces := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	rows := m.rows
	for _, p := range m.peeks { // their own rows: kept while peeked at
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
		if r.Head != nil {
			spaces[r.Key] = true
		}
		sessions[r.Session] = true
	}
	pages := map[string]bool{}
	kept := map[string]bool{}
	for _, r := range rows {
		kept[diffKey(r)] = true
		kept[workKey(m.codeDir(r))] = true
		kept[newKey(r)] = true
	}
	for key := range m.diffs {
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
	forget(m.projects, spaces)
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

func forget[V any](kept map[string]V, listed map[string]bool) {
	for k := range kept {
		if !listed[k] {
			delete(kept, k)
		}
	}
}

func (m *model) selected() *board.Row {
	if m.peekOn != nil {
		return m.peekOn
	}
	if m.cursor < 0 || m.cursor >= len(m.visible) {
		return nil
	}
	return m.visible[m.cursor]
}

func (m *model) refilter() {
	m.held = nil
	m.list(false)
}

// typed: the filter's text changed: off a header, a parent there for what's
// under it, on the first ticket it matches
func (m *model) typed() {
	m.refilter()
	terms := ui.ParseTerms(m.filter.Value())
	if r := m.selected(); m.mode != projectsMode || r == nil || m.filter.Value() == "" || terms.Match(r.Search) {
		return
	}
	for i, r := range m.visible {
		if i > m.cursor && r.Head == nil && terms.Match(r.Search) {
			m.move(i)
			return
		}
	}
}

func (m *model) relist() { m.list(true) }

func (m *model) list(hold bool) { m.listFrom(hold, m.selectedIn()) }

// selectedIn: the selected row's section
func (m *model) selectedIn() string {
	if r := m.selected(); r != nil {
		return m.sectionKey(r)
	}
	return ""
}

// listFrom: sec: where the selected row was, before its edit
func (m *model) listFrom(hold bool, sec string) {
	keep, at := "", m.cursor
	if r := m.selected(); r != nil {
		keep = r.Key
		// Its work a pull request now: its one row left is there
		if r.Twin != nil && !slices.ContainsFunc(m.rows, func(x *board.Row) bool { return x.Key == keep }) {
			keep = r.Twin.Key
		}
		if there := m.cameOf(r); there != nil {
			keep = there.Key
		}
	}
	typed := ui.ParseTerms(m.filter.Value())
	// The rows a child alone matches under are listed too: under no header,
	// it wouldn't be drawn
	shown := map[*board.Row]bool{}
	var folded []*board.Row
	clear(m.hiddenDone)
	clear(m.hiddenTaken)
	clear(m.hiddenOpen)
	others := map[string]bool{} // the projects not mine: folded, but those pinned or on duty for, asked for
	for _, s := range m.status.Spaces {
		others[s.Key] = s.Others && !s.Pinned && !s.Duty
	}
	m.hiddenAway, m.awayMatch = map[string]int{}, 0
	var away []*board.Row
	t := tie(m.rows)
	m.away = m.awayRows(t)
	if m.mode == archiveMode {
		shown = m.groupUp(t, func(r *board.Row) bool { return typed.Match(r.Search) })
	}
	for _, r := range m.rows {
		if m.mode == archiveMode {
			break
		}
		if r.Head != nil { // once its tickets are told
			continue
		}
		ok := (m.mode == projectsMode) == (r.Group == board.Projects) &&
			(m.mode != nextMode || r.NeedsMe || r.Leaving > 0 && r.Level.Lit()) && (m.mode != projectsMode || !ticketOf(r, "me")) &&
			typed.Match(r.Search)
		if ok && m.mode != projectsMode && (m.away[r] || m.flat() && m.put(r)) { // the boards show all of theirs
			if m.put(r) {
				away = append(away, r)
			}
			ok = false
		}
		if ok && m.mode == stagesMode && closedTicket(r) && sectionOf(r) == board.Plan {
			ok = false // nothing left to do there: the projects' view has it
		}
		if ok && !m.showDone && (closedTicket(r) || m.mode == projectsMode && (takenTicket(r) || others[r.Space])) {
			folded = append(folded, r)
			ok = false
		}
		if m.flat() {
			shown[r] = ok
			continue
		}
		for ; ok && r != nil && !shown[r]; r = r.Parent {
			shown[r] = true
			if j := over(r); j != nil && m.away[r.Parent] && slices.ContainsFunc(t.joined[j], func(p *board.Row) bool { return !m.away[p] }) {
				break // there for another of them
			}
		}
	}
	told := map[string]bool{}
	for _, r := range away { // a group once
		if with := m.archived[archiveKey(r)].With; !shown[r] && !told[with] {
			told[with] = true
			m.awayMatch++
			m.hiddenAway[m.sectionKey(r)]++
		}
	}
	for _, r := range folded {
		switch {
		case shown[r]:
		case closedTicket(r):
			m.hiddenDone[m.sectionKey(r)]++
		case takenTicket(r):
			m.hiddenTaken[m.sectionKey(r)]++
		default:
			m.hiddenOpen[m.sectionKey(r)]++
		}
	}
	if m.mode == projectsMode {
		full := map[string]bool{}
		for r, ok := range shown {
			full[r.Space] = full[r.Space] || ok
		}
		for _, r := range m.rows {
			if r.Head != nil {
				shown[r] = full[r.Space] || m.filter.Value() == "" || typed.Match(r.Search) ||
					m.hiddenDone[r.Space]+m.hiddenTaken[r.Space]+m.hiddenOpen[r.Space] > 0
			}
		}
	}
	m.visible = m.visible[:0]
	for _, r := range m.rows {
		if shown[r] {
			m.visible = append(m.visible, r)
		}
	}
	// In the order the sections show: the projects' as board.Spaces orders
	// them; the next view ranked
	switch m.mode {
	case nextMode:
		m.ranked(m.visible)
	case archiveMode:
		m.byArchived(m.visible)
	default:
		sort.SliceStable(m.visible, func(i, j int) bool {
			ra, rb := listRank(m.visible[i]), listRank(m.visible[j])
			return ra[0] < rb[0] || ra[0] == rb[0] && ra[1] < rb[1]
		})
	}
	if hold && m.shipped(keep, sec) {
		hold, keep, m.cursor = false, "", at
		m.held = nil
	}
	if hold {
		m.keepHeld(keep, at, sec)
	}
	m.joinUp()
	m.cursor = min(m.cursor, max(len(m.visible)-1, 0))
	for i, r := range m.visible {
		if r.Key == keep {
			m.cursor = i
		}
	}
	if r := m.selected(); r == nil || r.Key != keep {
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

// sameIn: the row of view v standing for r ("": none). Between the stages'
// and focus views, keys are the same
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
	r = detailRow(r)
	if r.Number == 0 {
		return ""
	}
	pr := prName(r)
	attached := ""
	for _, t := range m.rows {
		switch {
		case t.Ticket == nil || t.Group == board.Projects:
		case t.Parent == r && (!r.Shares || t.Ticket.PRs[pr] != ""): // sharing: maybe another's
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
	m.note, m.noteFailed = clean.String(fmt.Sprintf(format, args...)), false // a failure's output quoted: maybe others' text
	m.noteUntil = time.Now().Add(4 * time.Second)
}

// warn: as say, in red, for longer
func (m *model) warn(format string, args ...any) {
	m.say(format, args...)
	m.noteFailed, m.noteUntil = true, time.Now().Add(8*time.Second)
}

// told: in a notification, over whichever window I'm on by then
func (m *model) told(format string, args ...any) {
	if m.notify == nil {
		m.say(format, args...)
		return
	}
	m.notify(false, clean.String(fmt.Sprintf(format, args...)))
}

func (m *model) failed(format string, args ...any) {
	if m.notify == nil {
		m.warn(format, args...)
		return
	}
	m.notify(true, clean.String(fmt.Sprintf(format, args...)))
}

// run: exited: closed as it ends (nil: it didn't start)
func (m *model) run(env []string, name string, args ...string) (exited <-chan error) {
	exited, err := m.act(env, name, args...)
	if err != nil {
		m.failed("%s: %v", name, err)
		return nil
	}
	return exited
}

// refreshAll reruns every tracker and the details, once at a time
func (m *model) refreshAll() tea.Cmd {
	if m.refreshing {
		return nil
	}
	m.refreshing = true
	m.staleDetails()
	return tea.Batch(m.startSpinner(), m.refresh("merge-queue", "review-queue", "local-work", "sentry-issues", "linear-issues", "linear-projects", "service-status"), m.fetchDetails(),
		m.warmLists(true)) // the teams' lists too
}

func (m *model) startSpinner() tea.Cmd {
	if m.spinning {
		return nil
	}
	m.spinning = true
	return m.spin.Tick
}

func (m *model) spinIfBusy() tea.Cmd {
	if m.agentBusy() || len(m.fetching) > 0 {
		return m.startSpinner()
	}
	return nil
}

// place: a row, its tab, how far the list and its details were scrolled
type place struct {
	key string
	tabPick
	offset, scroll int
}

func (m *model) here() place {
	p := place{tabPick: m.tabPick, offset: m.offset, scroll: m.scroll}
	if r := m.selected(); r != nil {
		p.key = r.Key
	}
	return p
}

// goBack: its row no longer listed: stays where it is
func (m *model) goBack(p place) {
	if at := m.visibleAt(p.key); at >= 0 {
		m.cursor, m.tabPick, m.offset, m.scroll = at, p.tabPick, p.offset, p.scroll
		m.pin.key = ""
	}
}

func (m *model) move(to int) {
	to = max(min(to, len(m.visible)-1), 0)
	if to != m.cursor {
		m.scroll, m.tabRow = 0, "" // landed on anew, back on it too
	}
	m.cursor = to
	if m.held != nil && m.visible[to].Key != m.held.key {
		m.refilter()
	}
}

// shipped: whether the row has just moved to the Outbox: not held then, the
// cursor goes on down the list
func (m *model) shipped(key, sec string) bool {
	outbox := groupNames[board.Shipping]
	if key == "" || sec == outbox || m.mode != stagesMode {
		return false
	}
	i := slices.IndexFunc(m.visible, func(v *board.Row) bool { return v.Key == key })
	return i >= 0 && groupNames[sectionOf(m.visible[i])] == outbox
}

type heldRow struct {
	key, sec string
	stray    bool
	whole    bool // a pull request, its tickets with it, none shared
}

// keepHeld: the row kept listed as the data changed: where it belongs, else
// where it was, in its section, faded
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
	var under []*board.Row
	m.visible = slices.DeleteFunc(m.visible, func(v *board.Row) bool {
		if m.below(v, key) {
			under = append(under, v)
			return true
		}
		return v.Key == key
	})
	order := map[string]int{}
	for k, s := range m.sections() {
		order[s.key] = k
	}
	lo, hi := 0, len(m.visible)
	for k, v := range m.visible {
		switch o := order[m.sectionKey(v)]; {
		case o < order[sec], o == order[sec] && v.Head != nil:
			lo = k + 1
		case o > order[sec] && hi == len(m.visible):
			hi = k
		}
	}
	m.visible = slices.Insert(m.visible, max(min(at, hi), lo), board.TicketsFirst(append([]*board.Row{r}, under...))...)
	m.held = &heldRow{key: key, sec: sec, stray: true, whole: r.Joined != nil && !r.Shares}
}

// below: whether r is listed under the row of that key (the views of rows
// on their own: none is)
func (m *model) below(r *board.Row, key string) bool {
	if m.flat() || m.mode == archiveMode {
		return false
	}
	for p := r.Parent; p != nil; p = p.Parent {
		if p.Key == key {
			return true
		}
	}
	return false
}

func (m *model) underHeld(r *board.Row) bool {
	return m.held != nil && (r.Key == m.held.key || m.below(r, m.held.key))
}

// the tabs whose latest is last: scroll counts up from their end, the
// Activity tab's oldest first
func (m *model) fromEnd() bool {
	switch m.shownTab() {
	case tabAgent:
		return true
	case tabActivity:
		r := m.selected()
		return r != nil && r.Issue == nil
	}
	return false
}

func (m *model) detailDown() {
	if m.fromEnd() { // past its end, as far as the inline prompt hides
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

func (m *model) detailScroll(up bool, lines int) {
	for range lines {
		if up {
			m.detailUp()
		} else {
			m.detailDown()
		}
	}
}

func (m *model) detailEdge(end bool) {
	m.fileOn = ""
	if end == m.fromEnd() {
		m.scroll = 0
	} else {
		m.scroll = math.MaxInt32
	}
}

const wheelLines = 3

// wheelRest: the row it's left on is fetched once the wheel rests this long
// (not each row it went by)
const wheelRest = 150 * time.Millisecond

type wheelRestMsg int

// Shift (or sideways) steps the tabs
func (m *model) wheel(msg tea.MouseMsg) bool {
	if by := map[tea.MouseButton]int{tea.MouseButtonWheelDown: wheelLines, tea.MouseButtonWheelUp: -wheelLines}[msg.Button]; m.help && m.confirm == nil && by != 0 {
		m.scrollHelp(by)
		return true
	}
	listW, detailW := m.panes()
	inline := m.ask != nil && (m.ask.pane || m.ask.talk != nil) || m.answer != nil // its Agent tab's prompt, comment mode's box, a request's card: the tab scrolled, no more
	if m.help || m.confirm != nil || m.ask != nil && !inline || m.picker != nil || m.pool != nil || msg.Action != tea.MouseActionPress ||
		msg.Y < 0 || msg.Y >= m.listHeight() {
		return false
	}
	dir, tabs := 0, msg.Shift
	switch msg.Button {
	case tea.MouseButtonWheelDown:
		dir = 1
	case tea.MouseButtonWheelUp:
		dir = -1
	case tea.MouseButtonWheelRight: // sideways: as shift, some terminals' shift+wheel
		dir, tabs = 1, true
	case tea.MouseButtonWheelLeft:
		dir, tabs = -1, true
	default:
		return false
	}
	if tabs {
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
	m.scrolled = true
	m.detailScroll(dir <= 0, wheelLines)
	return true
}

func (m *model) full() bool { return m.detailFull }

// detailShown: whether the details show: beside the list from splitMin
// columns (narrower: the list alone), across the window once made full
// (tab). Size not known yet: as shown
func (m *model) detailShown() bool {
	return m.detailFull || m.width == 0 || m.width >= splitMin
}

// edit: a key on r's fields, the same on every row it applies to
func (m *model) edit(k string, r *board.Row) tea.Cmd {
	switch {
	case k == "e", k == "b":
		if m.mode == projectsMode {
			m.say("Nothing to archive in the projects' view")
			return nil
		}
		if archiveKey(r) == "" && r.Twin == nil && m.mode != archiveMode {
			return nil
		}
		if k == "b" {
			return m.snooze(r)
		}
		return m.archive(r)
	case k == " " && m.detailShown() && codeTab(m.shownTab()): // the tab shown's alone
		return m.seeCode(r)
	case k == " " && newsRow(r) && m.isNew(r): // first: what's to acknowledge, the next one
		m.markSeen(r)
	case k == " " && len(r.ToEnable) > 0:
		return m.handled(r)
	case r.Head != nil:
		return m.editSpace(k, r)
	case r.Ticket != nil:
		if f := map[string]func(*board.Row) tea.Cmd{"s": m.setStatus, "a": m.assign, "p": m.setPriority,
			"l": m.labels, "P": m.moveTicket, " ": m.acknowledgeTalk}[k]; f != nil {
			return f(r)
		}
	case r.Issue != nil && k == "s":
		return m.setIssueStatus(r)
	case r.Issue != nil && k == "a":
		return m.assignIssue(r)
	case prRow(r) && k == "s":
		return m.prStatus(r)
	case prRow(r) && k == "a":
		return m.requestReviews(r)
	case prRow(r) && k == " ":
		return m.acknowledge(r)
	case r.Ticket == nil && r.Issue == nil && r.Task != "" && k == "p": // a checkout of it too, as f
		return m.pushFor(r)
	case r.Ticket == nil && r.Issue == nil && !prRow(r) && k == "p":
		return m.push(r)
	}
	return nil
}

// nextSection: -1 goes to its own section's top first, as [[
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
	if at > 0 && sec(at-1) == here { // inside its section: to its top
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
		if at := ((m.cursor+dir*i)%n + n) % n; !m.isAway(m.visible[at]) && (m.visible[at].NeedsMe || m.visible[at].Agent == "idle") {
			m.move(at)
			return
		}
	}
	m.say("Nothing needs you here, no agent idle")
}

// clickPic: a left click on an image, a link: it opened (peeked at, one deck
// shows); nil: none there, or a dialog up
func (m *model) clickPic(msg tea.MouseMsg) tea.Cmd {
	if m.help || m.confirm != nil || m.ask != nil || m.picker != nil || m.pool != nil || msg.Action != tea.MouseActionPress ||
		msg.Button != tea.MouseButtonLeft {
		return nil
	}
	for _, s := range m.picSpots {
		if msg.Y == s.Y && msg.X >= s.X && msg.X < s.End {
			if peekOf(s.Url) != nil {
				return tea.Batch(m.openPeek(s.Url), func() tea.Msg { return nil })
			}
			return m.browse(s.Url, s.Url)
		}
	}
	return nil
}

func (m *model) click(msg tea.MouseMsg) bool {
	if m.help || m.confirm != nil || m.ask != nil || m.answer != nil || m.picker != nil || m.pool != nil || msg.Action != tea.MouseActionPress {
		return false
	}
	if msg.Button == tea.MouseButtonRight {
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
		if line < len(m.shownRows) && m.shownRows[line] == awayLine {
			m.toggleArchive()
			return true
		}
		if line >= len(m.shownRows) || m.shownRows[line] < 0 || m.shownRows[line] >= len(m.visible) {
			return false
		}
		if at := m.shownRows[line]; at == m.cursor {
			m.detailFull = true
		} else {
			m.move(at)
		}
		return true
	}
	x := msg.X - listW - detailInset // a cell of padding
	for _, s := range m.tabSpots {
		if line == 0 && x >= s.x && x < s.end {
			if s.tab != m.shownTab() {
				m.setTab(s.tab)
			} else if talkTab(s.tab) { // as its key again
				m.showTabKind(tabActivity)
			} else if codeTab(s.tab) {
				m.showTabKind(tabDiff)
			} else if agentSide(s.tab) {
				m.showTabKind(tabAgent)
			}
			return true
		}
	}
	return false
}

// not drawn yet: nothing
func (m *model) center() {
	if len(m.rowLines) != len(m.visible) || len(m.visible) == 0 {
		return
	}
	m.offset = max(m.rowLines[m.cursor]-m.listHeight()/2, 0)
	m.pin.key = ""
}

// halfPage: the cursor moved as many lines, past a header if on one
func (m *model) halfPage(dir, half int) {
	if len(m.rowLines) != len(m.visible) || len(m.visible) == 0 {
		m.move(m.cursor + dir*half)
		return
	}
	last := m.rowLines[len(m.rowLines)-1]
	m.pin.key = ""
	m.offset = max(min(m.offset+dir*half, last+1+b2i(m.listHeight() >= listGapMin)-m.listHeight()), 0)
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
		switch m.tab {
		case tabActivity:
			m.overNews = r.Key
		case tabNews:
			m.overNews = ""
		case tabDiff:
			m.overNew = r.Key
		case tabNew:
			m.overNew = ""
		case tabJobs:
			m.overAgent = r.Key
		case tabAgent:
			m.overAgent = ""
		}
	}
}

func (m *model) stepTab(d int) {
	order := m.tabOrder(m.selected())
	if len(order) == 0 {
		return
	}
	at := max(slices.Index(order, m.shownTab()), 0)
	m.setTab(order[(at+d+len(order))%len(order)])
}

// noPR: r a row with no pull request (local work, its branch not pushed),
// not a Sentry issue's, a ticket's nor a space's: no Overview tab, no Activity tab
func noPR(r *board.Row) bool {
	return r != nil && r.Issue == nil && r.Ticket == nil && r.Head == nil && detailKey(r) == ""
}

// agentTabShown: whether r's Agent tab has anything to show: its agent's
// transcript, or why one wasn't started
func (m *model) agentTabShown(r *board.Row) bool {
	return r != nil && (r.Session != "" || m.eggFor(r) != noEgg || m.checkAlone(r))
}

// shownTab: the tab shown: the one chosen on the row, while it has it; else
// where the row lands (-1: none). A Code or Unseen tab chosen before its diff is
// fetched lands meanwhile; the choice kept till it's there
func (m *model) shownTab() int {
	r := m.selected()
	if r == nil {
		return m.tab
	}
	early := m.tab == tabDiff && workDiff(r) && m.wholeOf(r) == nil && !m.codeShown(r) ||
		m.tab == tabJobs && r.Session != "" && !m.crewRead(r.Session)
	if m.tabRow == r.Key && early {
		return m.landTab(r)
	}
	order := m.tabOrder(r)
	if m.tabRow == r.Key && m.tab == tabNew && !slices.Contains(order, tabNew) {
		if key, d := m.seeing(r); d == nil && key != "" && slices.Contains(order, tabDiff) { // chosen early: all of it meanwhile
			return tabDiff
		}
		m.tab = tabDiff // all seen
	}
	if m.tabRow == r.Key && m.tab == tabNews && !slices.Contains(order, tabNews) {
		m.tab = tabActivity // all read
	}
	if m.tabRow != r.Key {
		m.overNews, m.overAgent, m.overNew = "", "", ""
	}
	if m.tabRow != r.Key || !slices.Contains(order, m.tab) {
		m.tab, m.tabRow, m.early = m.landTab(r), r.Key, 0
	}
	m.settleSide(r)
	return m.tab
}

func (m *model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	defer m.trackLevels()
	defer m.sessions() // after look: a row looked at, its session's done seen
	defer m.look()
	switch msg.(type) {
	case clockMsg, spinner.TickMsg, glowMsg, crewMsg, wheelRestMsg:
	default:
		m.gen++
	}
	switch msg.(type) {
	case theme.Palette, ui.CodeMsg, ui.PicMsg, tea.WindowSizeMsg: // the colors, the images, a cell's size: all that's drawn with them
		m.paints++
	}
	switch msg := msg.(type) {
	case toPushMsg:
		m.gotToPush(msg)
	case verifyStartedMsg:
		return m, m.verifyStarted(msg)
	case verifyReadMsg:
		return m, m.verifyRead(msg)
	case projectReadyMsg:
		return m, m.gotProjectReady(msg)
	case projectSpawnedMsg:
		m.gotProjectSpawned(msg)
	case poolMsg, poolSizeMsg, poolDoneMsg:
		return m, m.poolUpdate(msg)
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if ui.Pics.On { // the font's size changed, maybe: the images' sizes with it
			ui.MeasureCells()
			ui.ForgetRenders()
		}
		// Sized (the pane shown, or not): the details fetched at once, not
		// on the first second
		return m, tea.Batch(m.fetchDetails(), m.prefetchDetails())
	case clockMsg:
		m.now = time.Time(msg)
		lingered := m.runLingers()
		m.dropComing()
		m.snoozeOver()
		m.flushSeen()
		m.flushLevels()
		return m, tea.Batch(clock(), lingered, m.pollTranscript(), m.fetchDetails(), m.prefetchDetails(), m.prefetchRefs(), m.spinIfBusy(), ui.FetchPics(),
			m.dutyOver(), m.glowTick(), m.peekFetch(), m.seeDone(), m.askRunning(), m.countDirty(), m.countAgents(), m.readCrew(), m.rowsBehind())
	case glowMsg:
		m.glowArmed, m.glowAt = false, time.Time(msg)
		return m, m.glowTick()
	case ui.PicsWantedMsg:
		return m, ui.FetchPics()
	case dirtyMsg:
		return m, m.gotDirty(msg)
	case countedMsg:
		return m, m.gotCounted(msg)
	case runningMsg:
		m.gotRunning(msg)
	case ui.CodeWantedMsg:
		return m, ui.FetchCode()
	case ui.CodeMsg:
		ui.GotCode(msg)
		return m, ui.FetchCode() // those wanted meanwhile
	case nextMsg:
		return m, m.goNext(msg.top)
	case ui.PicMsg:
		ui.GotPic(msg)
	case answerSentMsg:
		m.gotAnswerSent(msg)
	case projectMsg:
		return m, m.openProject(msg)
	case showMsg:
		return m, m.wantAgent(string(msg))
	case liveMsg:
		return m, m.gotLive(msg)
	case transcriptMsg:
		return m, m.gotTranscript(msg)
	case crewMsg:
		return m, m.gotCrew(msg)
	case notesSentMsg:
		return m, m.gotNotesSent(msg)
	case promptSentMsg:
		m.gotPromptSent(msg)
	case diffMsg:
		m.gotDiff(msg)
		return m, tea.Batch(m.fetchWork(), m.fetchNew()) // its commit known now
	case codeMarkedMsg:
		return m, m.gotCodeMarked(msg)
	case noiseMsg:
		m.gotNoise(msg)
	case viewedMsg:
		return m, m.gotViewed(msg)
	case viewSyncedMsg:
		return m, m.gotViewSynced(msg)
	case codeChangedMsg:
		return m, m.gotCodeChanged(msg)
	case detailMsg: // the next prefetch at once: not on the next second
		m.gotDetails(msg)
		return m, tea.Batch(m.fetchLogs(msg.key), m.rowBehind(msg.key), m.prefetchDetails())
	case caughtUpMsg:
		if msg.failed {
			m.markBehind(msg.key)
		}
	case logsMsg:
		m.gotLogs(msg)
	case issueMsg:
		m.gotIssue(msg)
	case ticketMsg:
		m.gotTicket(msg)
		return m, m.prefetchDetails()
	case spaceMsg:
		m.gotProject(msg)
		return m, m.prefetchDetails()
	case spawnMsg:
		m.gotSpawn(msg)
	case ui.ImageMsg:
		if m.ask != nil {
			m.ask.addImage(msg.Path)
		}
	case ui.ImageErrMsg:
		m.failed("%s", msg.Err)
	case ui.PasteTextMsg: // no image: the input pastes the clipboard's text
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
		return m, tea.Batch(m.fetchDetails(), m.pruneRefs(), m.showWanted(), m.showStarted()) // the one shown, its row changed; the others prefetched
	case notesMsg:
		m.notes = msg
		return m, m.reload // the flags they tell to enable
	case theme.Palette:
		msg.Apply()
		ui.ForgetRenders()
		ui.ForgetCode()
	case touchedMsg:
		return m, m.gotTouched(msg)
	case settingsMsg:
		s := settings.Load() // mine, edited: at once
		m.noise, m.specs, m.shortNames = s.GitHub.Noise, s.SpecPatterns(), s.ShortNames()
		if time.Since(m.ownSettings) < 2*time.Second { // deck's own: applied already
			return m, nil
		}
		if m.refreshing { // its trackers may have read them before: run again once over
			m.refreshAgain = true
			return m, m.reload
		}
		return m, tea.Batch(m.reload, m.refreshAll())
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
			if msg.held {
				m.editListed(msg.key)
			}
			m.release(msg.key) // listed now (its row reloads from the caches refreshed)
			return m, m.staleRow(msg.key)
		}
		m.editListed(msg.key) // the edit, no longer
	case described:
		return m, m.gotDescribed(msg)
	case nvimReady:
		return m, m.gotNvimReady(msg)
	case nvimOver:
		return m, m.gotNvimOver(msg)
	case nvimStopped:
		return m, m.gotNvimStopped(msg)
	case notesSpawned:
		return m, m.gotNotesSpawned(msg)
	case spawnEndedMsg:
		if !msg.underWay { // none coming: why, told
			m.notSpawned(msg.key, msg.at)
		}
		m.unspawned = m.readUnspawned()
	case doneMsg:
		m.untouch(msg.touched)
		if msg.failed && msg.undo != nil {
			msg.undo()
		}
		if !msg.failed && msg.saved != nil {
			msg.saved()
		}
		if msg.failed {
			m.failed("%s", msg.note)
		} else if msg.nothing {
			m.say("%s", msg.note)
		} else if msg.note != "" {
			m.told("%s", msg.note)
		}
		if !msg.failed && msg.reviewed != "" {
			m.linger(msg.reviewed)
		}
		var marked tea.Cmd
		if !msg.failed {
			marked = m.markCode(msg.seen)
		} else if msg.back != nil {
			marked = msg.back()
		}
		if !msg.failed && msg.edit != nil && !msg.shown { // on its row at once, until listed
			m.awaitTrackers(msg.key)
			m.editRows(msg.key, msg.edit)
		}
		// a saved edit is held until its trackers have caught up
		if msg.failed || len(msg.rerun) == 0 {
			if !msg.failed && msg.edit != nil {
				m.editListed(msg.key)
			}
			m.release(msg.key)
			return m, marked
		}
		rerun, key := m.refresh(msg.rerun...), msg.key
		synced := func(edit bool) tea.Cmd {
			return func() tea.Msg {
				done, _ := rerun().(refreshedMsg)
				return syncedMsg{key: key, edit: edit, held: msg.held, failed: done.failed}
			}
		}
		if msg.edit != nil && !msg.held { // saved: its details too, as they are now
			m.release(key)
			return m, tea.Batch(synced(true), m.staleRow(key), marked)
		}
		// Before its trackers are over, to show at once, and after: what
		// they tell may change them (a merge group's commit, say)
		return m, tea.Batch(m.startSpinner(), synced(false), m.staleRow(key), marked)
	case listMsg:
		m.gotList(msg)
	case reviewersMsg:
		return m, m.gotReviewers(msg)
	case concernsMsg:
		m.release(syncKey(msg.row)) // the check over (queueing it holds it again)
		return m, m.concerns(msg.row, msg.concerns)
	case promptPlan:
		return m, m.gotPromptPlan(msg)
	case toldNote: // its notification not shown: the bottom line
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
		m.gotServers(msg)
	case mcpSignedMsg:
		return m, m.gotSigned(msg)
	case settleMsg:
		m.gotSettle(msg)
	case commandsMsg:
		if m.ask != nil {
			m.ask.skills, m.ask.told = msg, true
		}
	case skillsMsg:
		if m.ask != nil && len(msg) > 0 && !m.ask.told {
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
		if m.boxMouse(msg) {
			return m, nil
		}
		if m.peekShown() != nil && !m.peekDialog() {
			return m, m.peekMouse(msg)
		}
		if m.picker != nil && !m.help && m.confirm == nil && (m.ask == nil || m.ask.pane) {
			return m, m.pickerMouse(msg)
		}
		if cmd, handled := m.selectMouse(msg); handled {
			return m, cmd
		}
		if open := m.clickPic(msg); open != nil {
			return m, open
		}
		m.scrolled = false
		if m.wheel(msg) { // fetched once it rests
			if m.scrolled {
				m.gen--
			}
			if m.dragging() {
				m.picking.scrolled = true
			}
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
	case edgeMsg:
		return m, m.atEdge()
	case tea.KeyMsg:
		m.picking = nil
		if m.peekShown() != nil {
			if m.peekDialog() {
				return m, tea.Batch(m.peekDialogKey(msg), m.peekFetch(), m.spinIfBusy())
			}
			return m, m.peekKey(msg)
		}
		m.scrolled = false
		cmd := m.key(msg)
		if m.scrolled { // what's shown is the same
			m.gen--
		}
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
			m.typed()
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
	case k == "ctrl+c": // a box discarded; q quits
		cmd, taken := m.cancelKey()
		if !taken {
			return m.interruptAgent()
		}
		return cmd
	case k == "ctrl+s": // whatever's open, left as it is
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
	case m.ask != nil && m.ask.pane && m.inlineOn(m.selected()) == nil: // its row gone from under it: closed, kept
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
		case "enter", "down", "up", "esc":
			m.filtering = false
			m.filter.Blur()
			if k == "esc" {
				m.filter.SetValue("")
				m.refilter()
				m.goBack(m.filterFrom)
			}
			return nil
		}
		var cmd tea.Cmd
		m.filter, cmd = m.filter.Update(msg)
		m.typed()
		return cmd
	}

	if m.search.typing {
		return m.searchKey(msg)
	}

	if m.chord == "" { // line mode's keys; comment mode's
		if cmd, ok := m.lineKey(k); ok {
			return cmd
		}
		if cmd, ok := m.talkKey(k); ok {
			return cmd
		}
	}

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
		case "gg": // the details full: their top
			if m.talkOn() {
				m.talkTo(talkFirst(m.paneStops, -1))
			} else if m.lineOn() {
				m.lines.at, m.lines.stop, m.lines.follow = 0, "", true
			} else if m.full() {
				m.detailEdge(false)
				m.jumpHunk(-2)
			} else {
				m.move(0)
			}
		case "g?":
			m.help, m.helpTop = true, 0
		case "ge":
			m.toggleArchive()
		case "gb", "gu":
			v := map[string]mode{"b": projectsMode, "u": nextMode}[k]
			if m.mode == v {
				v = stagesMode
			}
			m.view(v)
			if v == nextMode { // as super+u: on what needs me the most
				m.move(0)
			}
		case "gp": // wherever, whatever the row
			return m.pinSpaces()
		case "gd":
			return m.toggleDuty()
		case "gD":
			return m.pickDuty(nil)
		case "gs":
			return m.openIncident()
		}
		return nil
	}

	half := max(m.listHeight()/2, 1) // a window a few lines high: a line still
	if m.full() {
		switch k {
		case "j", "down":
			m.scrolled = true
			m.detailDown()
			return nil
		case "k", "up":
			m.scrolled = true
			m.detailUp()
			return nil
		case "G":
			m.detailEdge(true)
			m.jumpHunk(2)
			return nil
		case "ctrl+d", "ctrl+u":
			m.scrolled = true
			m.detailScroll(k == "ctrl+u", half)
			return nil
		case "þ", "ß":
			dir := map[string]int{"þ": 1, "ß": -1}[k]
			if m.shownTab() == tabAgent {
				m.promptJump = dir
			}
			m.jumpHunk(dir)
			return nil
		case "ctrl+n", "ctrl+p": // a diff a file at a time: file to file; else a row still
			if m.focused() && len(m.focusSpans) > 0 { // files to show: the last one, none further, stays
				m.stepFile(map[string]int{"ctrl+n": 1, "ctrl+p": -1}[k])
				return nil
			}
		case "Þ", "ẞ": // the list's sections: not full screen
			return nil
		}
	}
	if t := tabOfKey(k); t >= 0 { // a tab by its kind, wherever its pill
		m.showTabKind(t)
		return nil
	}
	switch k {
	case "q", "à": // à: my vim's; ctrl+c: whatever is open
		if m.mode == archiveMode {
			m.toggleArchive()
			return nil
		}
		return m.quit()
	case "esc": // the search's lit matches first; never quits (q does)
		if m.search.query != "" {
			m.search.query = ""
		} else if m.filter.Value() != "" {
			m.filter.SetValue("")
			m.refilter()
		}
	case "j", "down", "ctrl+n": // j, k full screen: a line; ctrl+n, ctrl+p: a row still, but on a file
		m.move(m.cursor + 1)
	case "k", "up", "ctrl+p":
		m.move(m.cursor - 1)
	case "pgdown", "pgup": // the details shown, half their height (drawn: kept in them)
		if m.detailShown() {
			m.scrolled = true
			m.detailScroll(k == "pgup", half)
		}
	case "g", "z", "y":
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
	case "c":
		if r := m.selected(); r != nil && !m.busyOn(r) && m.detailShown() {
			switch tab := m.shownTab(); {
			case m.focused() && m.linesHere(r):
				return m.enterLines(r, false)
			case talkTab(tab):
				return m.enterTalk()
			case tab == tabMain && (prRow(r) || onLinear(r)):
				return m.editDescription(r)
			}
		}
	case "C":
		if r := m.selected(); r != nil && !m.busyOn(r) && m.detailShown() {
			switch {
			case m.focused() && m.linesHere(r):
				return m.enterLines(r, true)
			case talkTab(m.shownTab()):
				return m.newComment(r)
			}
		}
	case "v":
		if r := m.selected(); r != nil && !m.busyOn(r) {
			if r.Head != nil {
				return m.updateProject(r)
			}
			return m.submitReview(r)
		}
	case "s", "a", "p", "l", "P", "e", "b", " ":
		if r := m.selected(); r != nil && !m.busyOn(r) {
			return m.edit(k, r)
		}
	case "þ", "ß": // the next row needing me or with an idle agent, the previous one (as ]], [[ in my vim)
		m.nextWaiting(map[string]int{"þ": 1, "ß": -1}[k])
	case "Þ", "ẞ":
		m.nextSection(map[string]int{"Þ": 1, "ẞ": -1}[k])
	case "ctrl+d", "ctrl+u": // as in vim: the list half a page on, the cursor where it was on screen
		if k == "ctrl+u" {
			m.halfPage(-1, half)
		} else {
			m.halfPage(1, half)
		}
	case "tab": // the details across the window, the list hidden; back beside it
		m.detailFull = !m.detailFull
	case "alt+tab", "alt+shift+tab": // kitty's ctrl+tab, which Bubble Tea can't tell from tab; a narrow window: nothing
		if m.detailShown() {
			m.stepTab(map[string]int{"alt+tab": 1, "alt+shift+tab": -1}[k])
		}
	case "é", "?": // the details searched, on, back
		return m.openSearch(k == "?")
	case "n", "N":
		m.searchNext(map[string]int{"n": 1, "N": -1}[k])
	case "ç":
		return m.openPool()
	case "ctrl+b":
		return m.pickProject()
	case "I":
		return m.promptProject()
	case "A":
		if r := m.selected(); r != nil {
			return m.annotate(r)
		}
	case "ctrl+f":
		m.filtering, m.filterFrom = true, m.here()
		m.filter.CursorEnd()
		return m.filter.Focus()
	case "r":
		return m.refreshAll()
	case "L":
		return m.signIn()
	case "alt+,", "ctrl+,": // ctrl+,: kitty sends alt+, in deck
		return m.editSettings()
	case "h":
		if m.detailShown() && agentSide(m.shownTab()) {
			m.toggleTools()
			return nil
		}
		m.toggleNoise(m.selected())
	case "w":
		return m.toggleViewed(m.selected())
	case "ctrl+k":
		m.alternate(m.selected())
	case "ctrl+t":
		m.pickFile(m.selected())
	default:
		if r := m.selected(); r != nil {
			return m.action(k, r)
		}
	}
	return nil
}
