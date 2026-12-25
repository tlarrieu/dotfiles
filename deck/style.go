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
	gPrompt         = "󰝗" // md format quote open: a prompt of mine, atop its turn's card (see transcriptTurns)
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
	gNvim      = "" // linux neovim: a neovim suspended (see nvimjob.go)
)

// md magnify: the search (see search.go)
const gSearch = string(rune(0xF0349))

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

// Agents' and their prompts' glyphs
const (
	gAgents = "󱙺" // md robot outline: an agent's kind (see barKind)
	gShell  = "󱆃" // md bash: the inline prompt a shell command (! typed, see setBash)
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
	"running":    {glyph: gAgentRunning, style: blue},
	"monitoring": {glyph: gAgentRunning, style: cyan},
	"done":       {glyph: gAgentDone, style: green},
	"attention":  {glyph: gAgentAttention, style: yellow},
	"idle":       {glyph: gAgentDone, style: dim},
}

// fileKind: a file's glyph, as my nvim shows it (nvim-web-devicons, my
// overrides in config/nvim/lua/plug/devicons.lua: by its name, its
// extension, else its filetype; else the plugin's own),
// and its filetype, as nvim names it ("": none of nvim's)
type fileKind struct{ glyph, filetype string }

// fileKinds: a file's kind by its name, else its extension, lowered (see
// fileKindOf); none: gFile, its extension
var fileKinds = map[string]fileKind{
	// Ruby
	".rb":           {"󰴭", "ruby"},  // U+F0D2D
	"gemfile":       {"󰴭", "ruby"},  // U+F0D2D
	".gemspec":      {"󰴭", "ruby"},  // U+F0D2D
	".ru":           {"󰴭", "ruby"},  // U+F0D2D
	"config.ru":     {"󰴭", "ruby"},  // U+F0D2D
	".jbuilder":     {"󰴭", "ruby"},  // U+F0D2D
	".irbrc":        {"󰴭", "ruby"},  // U+F0D2D
	".irbrc.local":  {"󰴭", "ruby"},  // U+F0D2D
	".pryrc":        {"󰴭", "ruby"},  // U+F0D2D
	".pryrc.local":  {"󰴭", "ruby"},  // U+F0D2D
	".rake":         {"󰣖", "ruby"},  // U+F08D6
	"rakefile":      {"󰣖", "ruby"},  // U+F08D6
	".erb":          {"󰅴", "eruby"}, // U+F0174
	"routes.rb":     {"󰑪", "ruby"},  // U+F046A
	"seeds.rb":      {"󰹢", "ruby"},  // U+F0E62
	"database.yml":  {"󱙋", "yaml"},  // U+F164B
	".ruby-version": {"󰎠", ""},      // U+F03A0
	".ruby-gemset":  {"󰹢", ""},      // U+F0E62
	".rubocop.yml":  {"", "yaml"},  // U+E64F
	// the web
	".html":               {"󰗀", "html"},            // U+F05C0
	".templ":              {"󰗀", "templ"},           // U+F05C0
	".gotmpl":             {"󰗀", ""},                // U+F05C0
	".mjml":               {"󰅴", ""},                // U+F0174
	".css":                {"󰐣", "css"},             // U+F0423
	".scss":               {"󰐣", "scss"},            // U+F0423
	".js":                 {"", "javascript"},      // U+E60C
	".mjs":                {"", "javascript"},      // U+E60C
	".ts":                 {"", "typescript"},      // U+E628
	".tsx":                {"", "typescriptreact"}, // U+E628
	".jsx":                {"󰜈", "javascriptreact"}, // U+F0708
	".test.jsx":           {"󰜈", "javascriptreact"}, // U+F0708
	".spec.jsx":           {"󰜈", "javascriptreact"}, // U+F0708
	".test.tsx":           {"󰜈", "typescriptreact"}, // U+F0708
	".spec.tsx":           {"󰜈", "typescriptreact"}, // U+F0708
	"tailwind.config.js":  {"󱏿", "javascript"},      // U+F13FF
	"package.json":        {"", "json"},            // U+EB29
	"robots.txt":          {"󱚝", "robots"},          // U+F169D
	"favicon.ico":         {"", ""},                // U+F005
	"favicon_dev.ico":     {"", ""},                // U+F005
	"favicon_staging.ico": {"", ""},                // U+F005
	// Go
	".go":    {"󰟓", "go"},      // U+F07D3
	"go.mod": {"󰐱", "gomod"},   // U+F0431
	"go.sum": {"󰎠", "gosum"},   // U+F03A0
	".mod":   {"", "modsim3"}, // U+E65E
	// other languages
	".lua":         {"󰢱", "lua"},      // U+F08B1
	".sh":          {"󱆃", "sh"},       // U+F1183
	".bash":        {"󱆃", "bash"},     // U+F1183
	".bashrc":      {"󱆃", "sh"},       // U+F1183
	".zsh":         {"", "zsh"},      // U+E795
	".fish":        {"󰈺", "fish"},     // U+F023A
	".py":          {"", "python"},   // U+E606
	".sql":         {"", "sql"},      // U+E706
	".ml":          {"", "ocaml"},    // U+E67A
	".mli":         {"", "ocaml"},    // U+E67A
	"dune":         {"", "dune"},     // U+E2A6
	"dune-project": {"", "dune"},     // U+E2A6
	".c":           {"", "c"},        // U+E61E
	".cpp":         {"", "cpp"},      // U+E61D
	".hs":          {"󰲒", "haskell"},  // U+F0C92
	".rs":          {"", "rust"},     // U+E68B
	".lisp":        {"", "lisp"},     // U+E6B0
	".java":        {"", "java"},     // U+F0F4
	".jar":         {"", ""},         // U+F0F4
	".pl":          {"", "perl"},     // U+E67E
	".vim":         {"", "vim"},      // U+E7C5
	".tex":         {"", "plaintex"}, // U+E69B
	".typ":         {"", "typst"},    // U+F37F
	".gabc":        {"󰽲", ""},         // U+F0F72
	// text, data
	".md":      {"", "markdown"}, // U+F48A
	".txt":     {"", "text"},     // U+F15C
	".log":     {"", ""},         // U+F18D
	".json":    {"󰅩", "json"},     // U+F0169
	".yml":     {"󰷐", "yaml"},     // U+F0DD0
	".yaml":    {"󰷐", "yaml"},     // U+F0DD0
	".toml":    {"", "toml"},     // U+E6B2
	".edi":     {"󱡠", ""},         // U+F1860
	".edifact": {"󱡠", ""},         // U+F1860
	".ledger":  {"󰭣", "ledger"},   // U+F0B63
	"license":  {"󰿃", "text"},     // U+F0FC3
	".exe":     {"", ""},         // U+EAE8
	// locks
	".lock":             {"󰈡", ""},     // U+F0221
	"package-lock.json": {"󰈡", "json"}, // U+F0221
	// images
	".png":  {"", ""},    // U+E60D
	".jpg":  {"", ""},    // U+E60D
	".jpeg": {"", ""},    // U+E60D
	".gif":  {"", ""},    // U+E60D
	".svg":  {"", "svg"}, // U+E60D
	".ico":  {"", ""},    // U+E60D
	// building
	"makefile":           {"󱌣", "make"},       // U+F1323
	".mk":                {"󱌣", "make"},       // U+F1323
	"justfile":           {"", "just"},       // U+F0AD
	"dockerfile":         {"", "dockerfile"}, // U+E650
	"docker-compose.yml": {"", "yaml"},       // U+E650
	".dockerignore":      {"", "gitignore"},  // U+E650
	// git, ignores
	".gitignore":     {"", "gitignore"},     // U+E668
	".gitconfig":     {"", "gitconfig"},     // U+E65D
	".gitmodules":    {"", "gitconfig"},     // U+E65D
	".gitattributes": {"", "gitattributes"}, // U+E65D
	".keep":          {"", "text"},          // U+F417
	".ignore":        {"", "gitignore"},     // U+E668
	".rgignore":      {"", "gitignore"},     // U+E668
	".fdignore":      {"", "gitignore"},     // U+E668
	// settings
	".conf":       {"", ""},          // U+E615
	".ini":        {"", "dosini"},    // U+E615
	".kitty":      {"󰄛", ""},          // U+F011B
	".desktop":    {"󱕷", "desktop"},   // U+F1577
	".dircolors":  {"󰌁", "dircolors"}, // U+F0301
	".dir_colors": {"󰌁", "dircolors"}, // U+F0301
	"xorg.conf":   {"", "xf86conf"},  // U+F369
	".xresources": {"", "xdefaults"}, // U+F369
	".xdefaults":  {"", "xdefaults"}, // U+F369
	".xprofile":   {"", "sh"},        // U+F369
	".neomuttrc":  {"", "neomuttrc"}, // U+E615
	"neomuttrc":   {"", "neomuttrc"}, // U+E615
	"mailcap":     {"", "mailcap"},   // U+E615
	"zathurarc":   {"", "zathurarc"}, // U+E615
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

// gFile: a file's glyph, its kind not known (fa file lines, as my nvim's)
const gFile = ""

// fileKindOf: path's kind: by its name, else its longest extension known
// (.test.tsx before .tsx), any case, as nvim's; none known:
// gFile, its filetype its extension ("text" without one)
func fileKindOf(path string) fileKind {
	name := lower(filepath.Base(path))
	ext := filepath.Ext(name)
	k, ok := fileKinds[name]
	for i := 0; i < len(name) && !ok; i++ {
		if name[i] == '.' {
			k, ok = fileKinds[name[i:]]
		}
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
	gGaugeOn     = "▰" // a gauge's cells, used and not: the usage limits' (see limits.go)
	gGaugeOff    = "▱" //
	gWorktree    = "" // cod worktree: an agent worktree's slot (see barRow)
	sepRight     = "" // powerline upper left triangle: a left block's end
	sepLeft      = "" // powerline upper right triangle: a right block's start
	sepThin      = "" // powerline thin, left: apart in a left block
)
