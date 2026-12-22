package main

import (
	"cmp"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"deck/board"
)

const (
	gSuccess        = "󰗡" // md check circle outline: the size of the md glyphs around it
	gFailure        = "󰅚" // md close circle outline: as gSuccess
	gCanceled       = "󰜺" // md cancel: a check cancelled (as GitHub's, not a failure of its own)
	gPending        = "󰦖"
	gConflict       = ""
	gDraft          = ""
	gChanges        = "󰏫"
	gBotReviewing   = ""
	gApproved       = "󰔔" // md thumb up outline
	gSpecMode       = "󱈬" // md beaker check outline (specs, see specs.go)
	gNoiseHidden    = "󰘓" // md file hidden (h, see noise.go)
	gNextFile       = "" // fa arrow right to bracket: the next file (ctrl+n, see focus.go)
	gViewed         = "󰴅" // md eye check outline: a file viewed (w, see viewed.go)
	gHunk           = "" // fa caret right: the hunk jumped to (þ ß, see hunks.go)
	gReviewRequired = "󰛐" // md eye outline
	gCodeOwner      = "󰨒" // md shield account outline: a code owner asked, in a pull request's reviewers
	gReviewChanged  = "󱥽" // md eye refresh outline: gReviewRequired's, changed since my review
	gReviewTeam     = "󰀎"
	gNoTeam         = "󰭙"
	gNoPR           = ""
	gNoReviewer     = "󰛑" // md eye off outline: gReviewRequired's pair
	gUnknown        = "󰔟"
	gQueued         = ""
	gMerged         = ""
	gPullRequest    = "" // oct git pull request: an open one (a ticket's, see ticket.go)
	gPullClosed     = "" // oct git pull request closed
	gDeploying      = "󱓞"
	gDeployed       = "󰅠"
	gAuto           = "󰘬"
	gQueuePos       = ""
	gThread         = "" // cod code review: a review thread (on lines of code), apart from comments
	gStack          = "󰌨" // md layers: a stacked pull request's place in its stack
	gComment        = "" // cod comment: a comment, a review's summary (on no line)
	gPaperclip      = "󰏢" // md paperclip: a file attached (see fileNode)
	gReply          = "󰼠" // md reply outline: a reply in a review thread (see threadTalk)
	gDraftComment   = "" // cod pencil: in my pending review
	gCommit         = "" // cod git commit: a push's commits (see pushCard)
	gForcePush      = "" // cod repo force push
	gSending        = "󱅥" // md send outline: mine, GitHub's answer awaited (see sending)
	gPromptQueued   = "" // cod layers: my prompt waiting for its agent's turn to end (see promptTail)
	gThinking       = "󰧑" // md brain: an agent at work (see agentTab)
	gPrompt         = "󰝗" // md format quote open: my latest prompt, atop the Agent tab (see headPrompt)
	gDiscard        = "󰆇" // md comment remove outline: my pending review discarded (see submit.go)
	gAnnotation     = "" // cod note: my note on a row (see notes.go)
	gMain           = ""
	gUnpushed       = "󰄝"
	gChangesLocal   = "󰴓"
	gAgentRunning   = "󱚣"
	gAgentDone      = "󱜙"
	gAgentAttention = "󱚟"
	gAgentSpawning  = "󱏲"
	gAgentSilent    = "󱚠" // nothing said yet (see agentTab)

	// Sentry's issues: their level, their substatus, their events today
	// and users
	gLevel      = "" // its level, by its color
	gNew        = ""
	gRegressed  = "󰋚" // md history
	gEscalating = "󰔵" // md trending up
	gOngoing    = "󰅐" // md clock outline
	// A row under another, linked to it (a checkout of it, a ticket or an
	// issue it links): as a tree draws it, the last one of its unit's
	// corner (see linkMark)
	gLinkTee  = "├─"
	gLinkLast = "╰─"
	gEvents   = "󰐰" // md pulse
	gUsers    = "󰀄" // md account

	// Linear's tickets: their state (by its type), their priority, their
	// due date
	gTicketTriage     = "󰚇" // md inbox
	gTicketBacklog    = "󱥸" // md dots circle
	gTicketTodo       = "󰝦" // md circle outline
	gTicketStarted    = "󰪟" // md circle slice 2
	gTicketHold       = "󰪡" // md circle slice 4
	gTicketReview     = "󰪣" // md circle slice 6
	gTicketValidation = "󰪤" // md circle slice 7
	gTicketDone       = "󰗠" // md check circle
	gTicketCanceled   = "󰅙" // md close circle
	gTicketDuplicate  = "󰜺" // md cancel
	gUrgent           = "󰀧" // md alert box
	gHigh             = "󰢾" // md signal cellular 3
	gMedium           = "󰢽" // md signal cellular 2
	gLow              = "󰢼" // md signal cellular 1
	gNoPriority       = "󰍴" // md minus
	gDue              = "󰃰" // md calendar clock
	gProgress         = "󰦕" // md progress check: its sub-issues done, of all
	gProject          = "󰉖" // md folder outline: a project's
	gZero             = "󰬹" // md numeric 0: a pill's count of none (see pillCount)
	gNinePlus         = "󰿮" // md numeric 9 plus: a pill's count past 9 (see pillCount)
	gDollar           = "󰇁" // md currency usd: the Agent tab's key ($, see tabKeys)
)

const (
	gCapLeft   = ""
	gCapRight  = ""
	gCursor    = "󰫈"
	gCursorOff = "󰋙"
	gNote      = "" // a callout's: > [!NOTE] (see mdAlert)
	gTip       = "" // > [!TIP]
	gImportant = "" // > [!IMPORTANT]
	gWarning   = "" // > [!WARNING]
	gCaution   = "" // > [!CAUTION]
	gFilter    = "󰈳"
)

// md creation (sparkles): a row's activity new since I last looked, last
// of its icons (see seen.go)
const gUnseen = string(rune(0xF0674))

// md face agent: an agent, a bot, as a person's face would be (Linear's
// agents in the assign picker, GitHub's bots among the reviewers)
const gAppUser = string(rune(0xF0D70))

func countGlyph(n int) string {
	if n > 9 {
		return "󰲲"
	}
	return string(rune(0xF0C9E + 2*max(n, 0)))
}

// The title's glyph, before deck's name: the view's (see modes)
const (
	gDeck     = "󰀱" // md anchor: the stages'
	gAgents   = "󱙺" // md robot outline: an agent's kind (see barKind)
	gShell    = "󱆃" // md bash: the inline prompt a shell command (! typed, see setBash)
	gProjects = "" // U+EABE (codicons)
	gNext     = "󰣉" // md bullseye arrow: the next view's (what needs me)
)

// The views' empty states' glyphs (see empty)
var (
	gNothing   = string(rune(0xF109F)) // md coffee maker: the stages', nothing needs you
	gNoProject = string(rune(0xF0DB5)) // md cactus
	gNoMatch   = string(rune(0xF0980)) // md magnify close: the filter's, nothing matching
	gNoRow     = string(rune(0xF0CFE)) // md cursor default click outline: the details', no row
)

// The projects' view's: a team's board's section, before its name; a
// ticket's assignee
const (
	gTeam       = "󰡉" // md account group
	gPinned     = "" // cod pinned: a space pinned (see gp, linear.pinned)
	gAssignee   = "󰀉" // md account circle
	gUnassigned = "󰭕" // md account circle outline: no one's (a ticket's, see ticketTab)
	gArchive    = "󰀼" // md archive: a Sentry issue archived (see setIssueStatus)
	gLabel      = "󰓹" // md tag: its labels
)

// A multi picker's items: checked, not (see picker)
const (
	gChecked = "󰄲" // md checkbox marked
)

// The sections' glyphs, before their names (see viewList)
var (
	gInbox  = "󰄠" // md tray arrow down: Plan's tickets, then Sentry's issues
	gBench  = "󰲽" // md progress wrench: the work under way
	gAudit  = "󰢨" // md clipboard check outline: my pull requests, checked and reviewed
	gLoupe  = "󱉶" // md magnify scan: a review's, in its pane's head (see paneHead)
	gOutbox = "󰄝" // md tray arrow up: gInbox's pair, on its way out
)

// The loading bar's ticks, filled and empty
const (
	gTick      = "▰"
	gTickEmpty = "▱"
)

// barCells: how many ticks the loading bar has
const barCells = 5

// The spinner's frames: the loading bar filling up a tick at a time, then
// empty, again
var spinFrames = func() []string {
	frames := make([]string, 0, barCells+1)
	for filled := 1; filled <= barCells+1; filled++ {
		frames = append(frames, bar(filled%(barCells+1)))
	}
	return frames
}()

// bar: the loading bar, its first filled ticks filled
func bar(filled int) string {
	return strings.Repeat(gTick, filled) + strings.Repeat(gTickEmpty, barCells-filled)
}

// wideBar: the spinner's frame, stretched to cells (the bottom line's, as
// wide as what it stands for, see barStatus): as much of it filled
func wideBar(frame string, cells int) string {
	filled := (strings.Count(frame, gTick)*cells + barCells/2) / barCells
	return strings.Repeat(gTick, filled) + strings.Repeat(gTickEmpty, cells-filled)
}

var sizeGlyphs = map[string]string{
	"XS": "󱎣", "S": "󱎤", "M": "󱎥", "L": "󱎦", "XL": "󱎧",
}

// The terminal's own palette (kitty's theme), as the rest of the desktop
func fg(c string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(c)) }

var (
	red, green, yellow, blue, magenta, cyan = fg("1"), fg("2"), fg("3"), fg("4"), fg("5"), fg("6")

	dim    = lipgloss.NewStyle().Faint(true)
	bold   = lipgloss.NewStyle().Bold(true)
	accent = magenta
)

type face struct {
	glyph string
	style lipgloss.Style
	word  string // for the detail pane
}

var faces = map[string]face{
	"SUCCESS":            {gSuccess, green, "passing"},
	"FAILURE":            {gFailure, red, "failing"},
	"CANCELLED":          {gCanceled, dim, "cancelled"},
	"FAILING":            {gPending, red, "failing, still running"}, // FAILURE's blink, see ciFace
	"PENDING":            {gPending, blue, "running"},
	"CONFLICT":           {gConflict, red, "conflicts with its base"},
	"DRAFT":              {gDraft, dim, "draft"},
	"CHANGES_REQUESTED":  {gChanges, yellow, "changes requested"},
	"APPROVED":           {gApproved, green, "approved"},
	"BOT_REVIEWING":      {gBotReviewing, blue, "a bot is reviewing"},
	"BOT_REVIEW_FAILED":  {gBotReviewing, red, "a bot's review failed"},
	"APPROVED_ELSEWHERE": {gApproved, dim, "approved, by none of my teams"},
	"REVIEW_REQUIRED":    {gReviewRequired, dim, "review required"},
	"REVIEW_TEAM":        {gReviewTeam, dim, "requested from my team"},
	"REVIEW_CHANGED":     {gReviewChanged, yellow, "changed since my review"},
	"NO_TEAM":            {gNoTeam, yellow, "none of my teams asked"},
	"NO_REVIEWER":        {gNoReviewer, yellow, "bots only, no human"},
	"UNKNOWN":            {gUnknown, blue, "mergeability unknown"},
	"QUEUED":             {gQueued, dim, "in the merge queue"},
	"NO_PR":              {gNoPR, dim, "no pull request"},
	"MERGED":             {gMerged, magenta, "merged"},
	"DEPLOYING":          {gDeploying, blue, "deploying"},
	"DEPLOYED":           {gDeployed, green, "deployed"},

	// A Sentry issue's level, then its substatus (see board.Issue)
	"FATAL":      {gLevel, red.Bold(true), "fatal"},
	"ERROR":      {gLevel, red, "error"},
	"WARNING":    {gLevel, yellow, "warning"},
	"INFO":       {gLevel, blue, "info"},
	"DEBUG":      {gLevel, dim, "debug"},
	"NEW":        {gNew, yellow, "new"},
	"REGRESSED":  {gRegressed, red, "regressed"},
	"ESCALATING": {gEscalating, red.Bold(true), "escalating"},
	"ONGOING":    {gOngoing, dim, "ongoing"},

	// A Linear ticket's state (see board.TicketFace), then its priority
	"TICKET_TRIAGE":     {gTicketTriage, magenta, "in triage"},
	"TICKET_BACKLOG":    {gTicketBacklog, dim, "in the backlog"},
	"TICKET_UNSTARTED":  {gTicketTodo, plain(), "to do"},
	"TICKET_STARTED":    {gTicketStarted, yellow, "started"},
	"TICKET_HOLD":       {gTicketHold, red, "on hold"},
	"TICKET_REVIEW":     {gTicketReview, green, "in review"},
	"TICKET_VALIDATION": {gTicketValidation, cyan, "in validation"},
	"TICKET_COMPLETED":  {gTicketDone, dim, "done"},
	"TICKET_CANCELED":   {gTicketCanceled, dim, "canceled"},
	"TICKET_DUPLICATE":  {gTicketDuplicate, dim, "duplicate"},
	"URGENT":            {gUrgent, red.Bold(true), "urgent"},
	"HIGH":              {gHigh, red, "high"},
	"MEDIUM":            {gMedium, yellow, "medium"},
	"LOW":               {gLow, blue, "low"},
	"NO_PRIORITY":       {gNoPriority, dim, "no priority"},
}

// levelFace: a level's color and name, as the header and the next view
// tell it
type levelFace struct {
	style lipgloss.Style
	word  string
}

var levelFaces = map[board.Level]levelFace{
	board.Blocked: {red.Bold(true), "blocked"},
	board.Stuck:   {yellow, "stuck"},
	board.Done:    {green, "done"},
	board.Work:    {cyan, "to review"},
	board.MyPR:    {blue, "pull requests"},
	board.Sentry:  {magenta, "Sentry"},
	board.Quiet:   {dim, "when you can"},
}

var agentFaces = map[string]face{
	"running":    {gAgentRunning, blue, "running"},
	"monitoring": {gAgentRunning, cyan, "monitoring"},
	"done":       {gAgentDone, green, "done"},
	"attention":  {gAgentAttention, yellow, "needs you"},
	"idle":       {gAgentDone, dim, "idle"},
}

// fileKind: a file's glyph, as nvim-web-devicons has it,
// and its filetype, as nvim names it ("": none of nvim's)
type fileKind struct{ glyph, filetype string }

// fileKinds: a file's kind by its name, else its extension (see
// fileKindOf); none: gFile, its extension
var fileKinds = map[string]fileKind{
	".rb":          {"", "ruby"},            // U+E791, as devicons
	"Gemfile":      {"", "ruby"},            // U+E791, as devicons
	"Rakefile":     {"", "ruby"},            // U+E791, as devicons
	".gemspec":     {"", "ruby"},            // U+E791, as devicons
	".rake":        {"", "ruby"},            // U+E791, as devicons
	".erb":         {"", "eruby"},           // U+E60E, as devicons
	".html":        {"", "html"},            // dev html5
	".md":          {"", "markdown"},        // oct markdown
	".json":        {"", "json"},            // seti json
	".yml":         {"", "yaml"},            // U+E615, as devicons
	".yaml":        {"", "yaml"},            // U+E615, as devicons
	".js":          {"", "javascript"},      // U+E60C, as devicons
	".mjs":         {"", "javascript"},      // U+E60C, as devicons
	".ts":          {"", "typescript"},      // seti typescript
	".tsx":         {"", "typescriptreact"}, // dev react
	".jsx":         {"", "javascriptreact"}, // U+E625, as devicons
	".go":          {"󰟓", "go"},              // md language go, as my nvim has it
	"go.mod":       {"󰟓", "gomod"},           // md language go, as my nvim has it
	"go.sum":       {"󰟓", "gosum"},           // md language go, as my nvim has it
	".lua":         {"", "lua"},             // seti lua
	".sh":          {"", "sh"},              // dev terminal
	".bash":        {"", "bash"},            // U+E760, as devicons
	".zsh":         {"", "zsh"},             // dev terminal
	".fish":        {"", "fish"},            // dev terminal
	".py":          {"", "python"},          // seti python
	".css":         {"", "css"},             // U+E6B8, as devicons
	".scss":        {"", "scss"},            // seti sass
	".sql":         {"", "sql"},             // dev database
	".png":         {"", ""},                // seti image
	".jpg":         {"", ""},                // seti image
	".jpeg":        {"", ""},                // seti image
	".gif":         {"", ""},                // seti image
	".svg":         {"󰜡", "svg"},             // U+F0721, as devicons
	".ico":         {"", ""},                // seti image
	".lock":        {"", ""},                // U+E672, as devicons
	"Gemfile.lock": {"", ""},                // U+E672, as devicons
	".toml":        {"", "toml"},            // U+E6B2, as devicons
	".txt":         {"󰈙", "text"},            // md file document
	"Dockerfile":   {"󰡨", "dockerfile"},      // md docker
}

// gHexagon, gHexagonOn: before each item of a picker to pick one from,
// filled on the cursor's; gHexagonChecked: on those checked, a picker
// to pick several from (see viewPicker)
const (
	gHexagon        = "󰋙" // md hexagon outline
	gHexagonOn      = "󰫈" // md hexagon slice 6
	gHexagonChecked = "󰁘" // md arrow right bold hexagon outline
	gTelescope      = "" // fae telescope: a picker's filter (see viewPicker)
)

// gFile: a file's glyph, its kind not known (fa file)
const gFile = ""

// fileKindOf: path's kind: by its name, else its extension; none known:
// gFile, its filetype its extension ("text" without one)
func fileKindOf(path string) fileKind {
	name := filepath.Base(path)
	ext := strings.ToLower(filepath.Ext(name))
	k, ok := fileKinds[name]
	if !ok {
		k, ok = fileKinds[ext]
	}
	if !ok {
		k.glyph = gFile
	}
	if k.filetype == "" {
		k.filetype = cmp.Or(strings.TrimPrefix(ext, "."), "text")
	}
	return k
}

// fileIcon: path's glyph, dimmed, a space after it (two cells, see
// pickItem.glyph)
func fileIcon(path string) string {
	return dim.Render(fileKindOf(path).glyph + " ")
}

// The bottom line's glyphs (see statusbar.go)
const (
	gModeNormal  = "󰹻" // the mode icons, as my nvim statusline has them: normal
	gModeInsert  = "󰏪" // insert: typing (the filter, a picker, a prompt)
	gModeVisual  = "󰩭" // visual: a range of lines (v, see lines.go)
	gModeCommand = "󰞷" // command: a chord begun
	gModeLines   = "󰫙" // select: a cursor, comment mode (see talk.go), line mode (lines.go)
	gGitHub      = "󰊤" // md github: a pull request's kind (see barKind)
	gRepo        = "" // cod repo: a repository
	gBranch      = "" // dev git branch
	gLocal       = "󰘬" // md source branch: local work's kind, no pull request
	gUpdated     = "󰚰" // md update: when the data was last loaded (see barStatus)
	gWorktree    = "" // cod worktree: an agent worktree's slot (see barRow)
	sepRight     = "" // powerline upper left triangle: a left block's end
	sepLeft      = "" // powerline upper right triangle: a right block's start
	sepThin      = "" // powerline thin, left: apart in a left block
)
