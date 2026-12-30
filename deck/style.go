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
	gBotFailed      = "󱚢" // md robot dead outline: a bot's review failed
	gApproved       = "󰔔" // md thumb up outline
	gApprovedElse   = "󱤔" // md thumbs up down outline: approved, by none of my teams
	gSpecMode       = "󱈬" // md beaker check outline (specs)
	gNoiseHidden    = "󰘓" // md file hidden (h)
	gNextFile       = "" // fa arrow right to bracket: the next file (ctrl+n)
	gViewed         = "󰴅" // md eye check outline: a file viewed (w)
	gHunk           = "" // fa caret right: the hunk jumped to (þ ß)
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
	gPullRequest    = "" // oct git pull request: an open one
	gPullClosed     = "" // oct git pull request closed
	gDeploying      = "󱓞"
	gDeployed       = "󰅠"
	gAuto           = "󰘬"
	gQueuePos       = ""
	gThread         = "" // cod code review: a review thread (on lines of code), apart from comments
	gStack          = "󰌨" // md layers: a stacked pull request's place in its stack
	gComment        = "" // cod comment: a comment, a review's summary (on no line)
	gPaperclip      = "󰏢" // md paperclip: a file attached
	gReply          = "󰼠" // md reply outline: a reply in a review thread
	gDraftComment   = "" // cod pencil: in my pending review
	gPromptUnsent   = "󰘎" // md form textbox: text left in its agent's box
	gSending        = "󱅥" // md send outline: mine, GitHub's answer awaited
	gPromptQueued   = "" // cod layers: my prompt waiting for its agent's turn to end
	gThinking       = "󰧑" // md brain: an agent at work
	gPrompt         = "󰝗" // md format quote open: a prompt of mine, atop its turn's card
	gDiscard        = "󰆇" // md comment remove outline: my pending review discarded
	gAnnotation     = "" // cod note: my note on a row
	gMain           = ""
	gUnpushed       = "󰄝"
	gChangesLocal   = "󰴓"
	gAgentRunning   = "󱚣"
	gAgentDone      = "󱜙"
	gAgentAttention = "󱚟"
	gAgentSpawning  = "󱏲"
	gAgentSilent    = "󱚠"

	gLevel      = ""
	gNew        = ""
	gRegressed  = "󰋚" // md history
	gEscalating = "󰔵" // md trending up
	gOngoing    = "󰅐" // md clock outline
	// kitty's own drawings, as its box's: a dot, and those a line joins from
	// under it, from its left, from both, from over it, from over and under.
	// Escaped: no font shows them
	gBullet     = "\uf5ee"
	gBulletTie  = "\uf5f6"
	gBulletEnd  = "\uf5f2"
	gBulletBend = "\uf5fe"
	gBulletLast = "\uf5f8"
	gBulletOn   = "\uf5fa"
	// A row under another it links to (a checkout, a ticket, an issue),
	// drawn as a tree: gLinkLast ends a unit
	gLinkFirst = "╭─" // the first of the tickets pull requests share
	gLinkTee   = "├─"
	gLinkLast  = "╰─"
	gEvents    = "󰐰" // md pulse
	gUsers     = "󰀄" // md account

	gTicketTriage     = "󰚇"          // md inbox
	gTicketBacklog    = "󱥸"          // md dots circle
	gTicketTodo       = "󰝦"          // md circle outline
	gTicketStarted    = "󰪟"          // md circle slice 2
	gTicketHold       = "󰪡"          // md circle slice 4
	gTicketReview     = "󰪣"          // md circle slice 6
	gTicketValidation = "󰪤"          // md circle slice 7
	gTicketDone       = "󰗠"          // md check circle
	gTicketCanceled   = "󰅙"          // md close circle
	gTicketDuplicate  = "󰜺"          // md cancel
	gUrgent           = "󰀧"          // md alert box
	gHigh             = "󰢾"          // md signal cellular 3
	gMedium           = "󰢽"          // md signal cellular 2
	gLow              = "󰢼"          // md signal cellular 1
	gNoPriority       = "󰍴"          // md minus
	gDue              = "󰃰"          // md calendar clock
	gProgress         = "󰦕"          // md progress check: its sub-issues done, of all
	gProject          = "󰉖"          // md folder outline: a project's
	gHealth           = "\U000F05F6" // md heart pulse: a project's health
	gZero             = "󰬹"          // md numeric 0: a pill's count of none
	gNinePlus         = "󰿮"          // md numeric 9 plus: a pill's count past 9
	gDollar           = "󰇁"          // md currency usd: the Agent tab's key ($)
)

const (
	gCapLeft   = ""
	gCapRight  = ""
	gNote      = "" // a callout's: > [!NOTE]
	gTip       = "" // > [!TIP]
	gImportant = "" // > [!IMPORTANT]
	gWarning   = "" // > [!WARNING]
	gCaution   = "" // > [!CAUTION]
	gFilter    = "󰈳"
	gNvim      = "" // linux neovim: a neovim suspended
)

// md magnify: the search
const gSearch = string(rune(0xF0349))

// md creation (sparkles): a row's activity new since I last looked, last of
// its icons
const gUnseen = string(rune(0xF0674))

// md at: a mention of me, or of a team of mine; dim once answered
const gMention = string(rune(0xF0065))

// md alarm snooze: a row snoozed, the time left
const gSnooze = string(rune(0xF068E))

// md timer outline, md pause: the time a row just reviewed has left
const (
	gLeaving = string(rune(0xF051B))
	gPaused  = string(rune(0xF03E4))
)

// md face agent: an agent, a bot, as a person's face would be (Linear's
// agents in the assign picker, GitHub's bots among the reviewers)
const gAppUser = string(rune(0xF0D70))

func countGlyph(n int) string {
	if n > 9 {
		return "󰲲"
	}
	return string(rune(0xF0C9E + 2*max(n, 0)))
}

const (
	gAgents = "󱙺" // md robot outline: an agent's kind
	gShell  = "󱆃" // md bash: the inline prompt a shell command (! typed)
)

var (
	gNothing   = string(rune(0xF109F)) // md coffee maker: the stages', nothing needs you
	gNoProject = string(rune(0xF0DB5)) // md cactus
	gNoMatch   = string(rune(0xF0980)) // md magnify close: the filter's, nothing matching
	gNoRow     = string(rune(0xF0CFE)) // md cursor default click outline: the details', no row
)

const (
	gTeam       = "" // oct people
	gPinned     = "" // cod pinned: a space pinned
	gDuty       = "󰡾" // md lifebuoy: on duty; a space on duty for
	gIncident   = "󰧠" // md cloud alert: a service's incident
	gAssignee   = "󰀉" // md account circle
	gUnassigned = "󰭕" // md account circle outline: no one's (a ticket's)
	gArchive    = "" // cod archive: a row, a Sentry issue archived
	gLabel      = "󰓹" // md tag: its labels
)

const (
	gChecked = "󰄲" // md checkbox marked
)

var (
	gInbox  = "󰄠" // md tray arrow down: Plan's tickets, then Sentry's issues
	gBench  = "󰲽" // md progress wrench: the work under way
	gAudit  = "󰢨" // md clipboard check outline: my pull requests, checked and reviewed
	gLoupe  = "󱉶" // md magnify scan: a review's, in its pane's head
	gOutbox = "󰄝" // md tray arrow up: gInbox's pair, on its way out
)

const (
	gTick      = "▰"
	gTickEmpty = "▱"
)

const barCells = 5

var spinFrames = func() []string {
	frames := make([]string, 0, barCells+1)
	for filled := 1; filled <= barCells+1; filled++ {
		frames = append(frames, bar(filled%(barCells+1)))
	}
	return frames
}()

func bar(filled int) string {
	return strings.Repeat(gTick, filled) + strings.Repeat(gTickEmpty, barCells-filled)
}

// brailleSpin: three dots around a cell, one turn as long as the bar's
var brailleSpin = [barCells + 1]string{"⠋", "⠙", "⠸", "⠴", "⠦", "⠇"}

// tightSpin: the spinner's frame in a single cell, where no bar fits
func tightSpin(frame string) string { return brailleSpin[strings.Count(frame, gTick)] }

// wideBar: the spinner's frame stretched to cells, as wide as what it stands
// for
func wideBar(frame string, cells int) string {
	filled := (strings.Count(frame, gTick)*cells + barCells/2) / barCells
	return strings.Repeat(gTick, filled) + strings.Repeat(gTickEmpty, cells-filled)
}

var sizeGlyphs = map[string]string{
	"XS": "󱎣", "S": "󱎤", "M": "󱎥", "L": "󱎦", "XL": "󱎧",
}

// The terminal's own palette (kitty's theme), as the rest of the desktop
func fg(c string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(c)) }

func bg(c string) lipgloss.Style { return lipgloss.NewStyle().Background(lipgloss.Color(c)) }

var (
	red, green, yellow, blue, magenta, cyan = fg("1"), fg("2"), fg("3"), fg("4"), fg("5"), fg("6")

	dim    = lipgloss.NewStyle().Faint(true)
	bold   = lipgloss.NewStyle().Bold(true)
	accent = magenta
)

type face struct {
	glyph string
	style lipgloss.Style
	word  string
}

var faces = map[string]face{
	"SUCCESS":            {gSuccess, green, "passing"},
	"FAILURE":            {gFailure, red, "failing"},
	"CANCELLED":          {gCanceled, dim, "cancelled"},
	"PENDING":            {gPending, blue, "running"},
	"CONFLICT":           {gConflict, red, "conflicts with its base"},
	"DRAFT":              {gDraft, dim, "draft"},
	"CHANGES_REQUESTED":  {gChanges, yellow, "changes requested"},
	"APPROVED":           {gApproved, green, "approved"},
	"BOT_REVIEWING":      {gBotReviewing, blue, "a bot is reviewing"},
	"BOT_REVIEW_FAILED":  {gBotFailed, red, "a bot's review failed"},
	"APPROVED_ELSEWHERE": {gApprovedElse, dim, "approved, by none of my teams"},
	"REVIEW_REQUIRED":    {gPullRequest, dim, "review required"},
	"OPEN":               {gPullRequest, dim, "open"},
	"REVIEW_TEAM":        {gReviewTeam, dim, "requested from my team"},
	"REVIEW_CHANGED":     {gReviewChanged, yellow, "changed since my review"},
	"NO_TEAM":            {gNoTeam, yellow, "none of my teams asked"},
	"NO_REVIEWER":        {gNoReviewer, yellow, "bots only, no human"},
	"UNKNOWN":            {gUnknown, blue, "mergeability unknown"},
	"QUEUED":             {gQueued, dim, "in the merge queue"},
	"NO_PR":              {gNoPR, dim, "no pull request"},
	"MERGED":             {gMerged, magenta, "merged"},
	"CLOSED":             {gPullClosed, red, "closed"},
	"DEPLOYING":          {gDeploying, blue, "deploying"},
	"DEPLOYED":           {gDeployed, green, "deployed"},

	"FATAL":      {gLevel, red.Bold(true), "fatal"},
	"ERROR":      {gLevel, red, "error"},
	"WARNING":    {gLevel, yellow, "warning"},
	"INFO":       {gLevel, blue, "info"},
	"DEBUG":      {gLevel, dim, "debug"},
	"NEW":        {gNew, yellow, "new"},
	"REGRESSED":  {gRegressed, red, "regressed"},
	"ESCALATING": {gEscalating, red.Bold(true), "escalating"},
	"ONGOING":    {gOngoing, dim, "ongoing"},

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

var levelWords = map[board.Level]string{
	board.Blocked: "blocked",
	board.Stuck:   "stuck",
	board.Done:    "done",
	board.Work:    "to review",
	board.MyPR:    "pull requests",
	board.Sentry:  "Sentry",
	board.Quiet:   "when you can",
}

var agentFaces = map[string]face{
	"running":    {glyph: gAgentRunning, style: blue},
	"monitoring": {glyph: gAgentRunning, style: cyan},
	"done":       {glyph: gAgentDone, style: green},
	"attention":  {glyph: gAgentAttention, style: yellow},
	"idle":       {glyph: gAgentDone, style: dim},
	"stuck":      {glyph: gAgentRunning, style: red}, // no state of its own: running, by the row's level
}

func agentFace(r *board.Row) (face, bool) {
	if r.Agent == "running" && r.Level == board.Stuck {
		return agentFaces["stuck"], true
	}
	f, ok := agentFaces[r.Agent]
	return f, ok
}

// fileKind: a file's glyph as my nvim shows it, its filetype as nvim names
// it ("": none of nvim's)
type fileKind struct{ glyph, filetype string }

// keys: a file name or an extension, lowered
var fileKinds = map[string]fileKind{
	".rb":                 {"󰴭", "ruby"},            // U+F0D2D
	"gemfile":             {"󰴭", "ruby"},            // U+F0D2D
	".gemspec":            {"󰴭", "ruby"},            // U+F0D2D
	".ru":                 {"󰴭", "ruby"},            // U+F0D2D
	"config.ru":           {"󰴭", "ruby"},            // U+F0D2D
	".jbuilder":           {"󰴭", "ruby"},            // U+F0D2D
	".irbrc":              {"󰴭", "ruby"},            // U+F0D2D
	".irbrc.local":        {"󰴭", "ruby"},            // U+F0D2D
	".pryrc":              {"󰴭", "ruby"},            // U+F0D2D
	".pryrc.local":        {"󰴭", "ruby"},            // U+F0D2D
	".rake":               {"󰣖", "ruby"},            // U+F08D6
	"rakefile":            {"󰣖", "ruby"},            // U+F08D6
	".erb":                {"󰅴", "eruby"},           // U+F0174
	"routes.rb":           {"󰑪", "ruby"},            // U+F046A
	"seeds.rb":            {"󰹢", "ruby"},            // U+F0E62
	"database.yml":        {"󱙋", "yaml"},            // U+F164B
	".ruby-version":       {"󰎠", ""},                // U+F03A0
	".ruby-gemset":        {"󰹢", ""},                // U+F0E62
	".rubocop.yml":        {"", "yaml"},            // U+E64F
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
	".go":                 {"󰟓", "go"},              // U+F07D3
	"go.mod":              {"󰐱", "gomod"},           // U+F0431
	"go.sum":              {"󰎠", "gosum"},           // U+F03A0
	".mod":                {"", "modsim3"},         // U+E65E
	".lua":                {"󰢱", "lua"},             // U+F08B1
	".sh":                 {"󱆃", "sh"},              // U+F1183
	".bash":               {"󱆃", "bash"},            // U+F1183
	".bashrc":             {"󱆃", "sh"},              // U+F1183
	".zsh":                {"", "zsh"},             // U+E795
	".fish":               {"󰈺", "fish"},            // U+F023A
	".py":                 {"", "python"},          // U+E606
	".sql":                {"", "sql"},             // U+E706
	".ml":                 {"", "ocaml"},           // U+E67A
	".mli":                {"", "ocaml"},           // U+E67A
	"dune":                {"", "dune"},            // U+E2A6
	"dune-project":        {"", "dune"},            // U+E2A6
	".c":                  {"", "c"},               // U+E61E
	".cpp":                {"", "cpp"},             // U+E61D
	".hs":                 {"󰲒", "haskell"},         // U+F0C92
	".rs":                 {"", "rust"},            // U+E68B
	".lisp":               {"", "lisp"},            // U+E6B0
	".java":               {"", "java"},            // U+F0F4
	".jar":                {"", ""},                // U+F0F4
	".pl":                 {"", "perl"},            // U+E67E
	".vim":                {"", "vim"},             // U+E7C5
	".tex":                {"", "plaintex"},        // U+E69B
	".typ":                {"", "typst"},           // U+F37F
	".gabc":               {"󰽲", ""},                // U+F0F72
	".md":                 {"", "markdown"},        // U+F48A
	".txt":                {"", "text"},            // U+F15C
	".log":                {"", ""},                // U+F18D
	".json":               {"󰅩", "json"},            // U+F0169
	".yml":                {"󰷐", "yaml"},            // U+F0DD0
	".yaml":               {"󰷐", "yaml"},            // U+F0DD0
	".toml":               {"", "toml"},            // U+E6B2
	".edi":                {"󱡠", ""},                // U+F1860
	".edifact":            {"󱡠", ""},                // U+F1860
	".ledger":             {"󰭣", "ledger"},          // U+F0B63
	"license":             {"󰿃", "text"},            // U+F0FC3
	".exe":                {"", ""},                // U+EAE8
	".lock":               {"󰈡", ""},                // U+F0221
	"package-lock.json":   {"󰈡", "json"},            // U+F0221
	".png":                {"", ""},                // U+E60D
	".jpg":                {"", ""},                // U+E60D
	".jpeg":               {"", ""},                // U+E60D
	".gif":                {"", ""},                // U+E60D
	".svg":                {"", "svg"},             // U+E60D
	".ico":                {"", ""},                // U+E60D
	"makefile":            {"󱌣", "make"},            // U+F1323
	".mk":                 {"󱌣", "make"},            // U+F1323
	"justfile":            {"", "just"},            // U+F0AD
	"dockerfile":          {"", "dockerfile"},      // U+E650
	"docker-compose.yml":  {"", "yaml"},            // U+E650
	".dockerignore":       {"", "gitignore"},       // U+E650
	".gitignore":          {"", "gitignore"},       // U+E668
	".gitconfig":          {"", "gitconfig"},       // U+E65D
	".gitmodules":         {"", "gitconfig"},       // U+E65D
	".gitattributes":      {"", "gitattributes"},   // U+E65D
	".keep":               {"", "text"},            // U+F417
	".ignore":             {"", "gitignore"},       // U+E668
	".rgignore":           {"", "gitignore"},       // U+E668
	".fdignore":           {"", "gitignore"},       // U+E668
	".conf":               {"", ""},                // U+E615
	".ini":                {"", "dosini"},          // U+E615
	".kitty":              {"󰄛", ""},                // U+F011B
	".desktop":            {"󱕷", "desktop"},         // U+F1577
	".dircolors":          {"󰌁", "dircolors"},       // U+F0301
	".dir_colors":         {"󰌁", "dircolors"},       // U+F0301
	"xorg.conf":           {"", "xf86conf"},        // U+F369
	".xresources":         {"", "xdefaults"},       // U+F369
	".xdefaults":          {"", "xdefaults"},       // U+F369
	".xprofile":           {"", "sh"},              // U+F369
	".neomuttrc":          {"", "neomuttrc"},       // U+E615
	"neomuttrc":           {"", "neomuttrc"},       // U+E615
	"mailcap":             {"", "mailcap"},         // U+E615
	"zathurarc":           {"", "zathurarc"},       // U+E615
}

// gHexagonOn: the cursor's item; gHexagonChecked: checked, in a multi picker
const (
	gHexagon        = "󰋙" // md hexagon outline
	gHexagonOn      = "󰫈" // md hexagon slice 6
	gHexagonChecked = "󰁘" // md arrow right bold hexagon outline
	gTelescope      = "" // fae telescope: a picker's filter
)

// gFile: a file's glyph, its kind not known (fa file lines, as my nvim's)
const gFile = ""

// by name, else its longest extension known (.test.tsx before .tsx), any
// case, as nvim's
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

// fileIcon: path's glyph, dimmed, a space after it: the glyph spans two
// cells
func fileIcon(path string) string {
	return dim.Render(fileKindOf(path).glyph + " ")
}

const (
	gModeNormal  = "󰹻" // the mode icons, as my nvim statusline has them: normal
	gModeInsert  = "󰏪" // insert: typing (the filter, a picker, a prompt)
	gModeVisual  = "󰩭" // visual: a range of lines (v)
	gModeCommand = "󰞷" // command: a chord begun
	gModeLines   = "󰫙" // select: a cursor, comment mode, line mode (lines.go)
	gGitHub      = "󰊤" // md github: a pull request's kind
	gRepo        = "" // cod repo: a repository
	gBranch      = "" // dev git branch
	gLocal       = "󰘬" // md source branch: local work's kind, no pull request
	gUpdated     = "󰚰" // md update: when the data was last loaded
	gGaugeOn     = "▰" // a gauge's cells, used and not: the usage limits'
	gGaugeOff    = "▱"
	gWorktree    = "" // cod worktree: an agent worktree's slot
	sepRight     = "" // powerline upper left triangle: a left block's end
	sepLeft      = "" // powerline upper right triangle: a right block's start
	sepThinRight = "" // powerline thin, right: apart in a right block
	sepThin      = "" // powerline thin, left: apart in a left block
)
