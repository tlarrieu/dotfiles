package main

// Deck's own icons, what it alone has or how it reads the rest; those any app
// could use are deck/glyphs'. As there: written as themselves, pinned by the
// test.
const (
	// The stages, a row's place and marks
	gInbox  = "󰄠" // md tray arrow down: Plan's tickets, then Sentry's issues
	gBench  = "󰲽" // md progress wrench: the work under way
	gAudit  = "󰢨" // md clipboard check outline: my pull requests, checked and reviewed
	gLoupe  = "󱉶" // md magnify scan: a review's, in its pane's head
	gOutbox = "󰄝" // md tray arrow up: gInbox's pair, on its way out
	// md creation (sparkles): a row's activity new since I last looked, last of
	// its icons
	gUnseen = string(rune(0xF0674))
	// cod unarchive: in gUnseen's place, back from the archive with
	// nothing in its News tab
	gBack = string(rune(0xEC76))
	// md timer outline, md pause: the time a row just reviewed has left
	gLeaving    = string(rune(0xF051B))
	gPaused     = string(rune(0xF03E4))
	gAnnotation = "" // cod note: my note on a row
	gDuty       = "󰡾" // md lifebuoy: on duty; a space on duty for

	// Agents, what I ask of them
	gAgents         = "󱙺" // md robot outline: an agent's kind
	gAgentRunning   = "󱚣"
	gAgentDone      = "󱜙"
	gAgentAttention = "󱚟"
	gAgentSpawning  = "󱏲"
	gAgentSilent    = "󱚠"
	gSubagents      = "󱨚" // md robot industrial outline: an agent's subagents at work
	// md face agent: an agent, a bot, as a person's face would be (Linear's
	// agents in the assign picker, GitHub's bots among the reviewers)
	gAppUser      = string(rune(0xF0D70))
	gThinking     = "󰧑" // md brain: an agent at work
	gPrompt       = "󰝗" // md format quote open: a prompt of mine, atop its turn's card
	gPromptUnsent = "󰘎" // md form textbox: text left in its agent's box
	gPromptQueued = "" // cod layers: my prompt waiting for its agent's turn to end
	gShell        = "󱆃" // md bash: the inline prompt a shell command (! typed)
	gDollar       = "󰇁" // md currency usd: the Agent tab's key ($)

	// Pull requests as I see them, their code
	gNoPR          = ""
	gNoReviewer    = "󰛑" // md eye off outline: glyphs.ReviewRequired's pair
	gNoTeam        = "󰭙"
	gReviewTeam    = "󰀎"
	gReviewChanged = "󱥽" // md eye refresh outline: glyphs.ReviewRequired's, changed since my review
	gApprovedElse  = "󱤔" // md thumbs up down outline: approved, by none of my teams
	gBotReviewing  = ""
	gBotFailed     = "󱚢" // md robot dead outline: a bot's review failed
	gSpecMode      = "󱈬" // md beaker check outline (specs)
	gNoiseHidden   = "󰘓" // md file hidden (h)
	gNextFile      = "" // fa arrow right to bracket: the next file (ctrl+n)
	gVerify        = "󰶚" // md shield search: my code checked before its push
	gLeftover      = "󰩺" // md trash can outline: a backup branch no longer needed

	// Tickets, as my Linear has them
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
	gProgress         = "󰦕"          // md progress check: its sub-issues done, of all
	gProject          = "󰉖"          // md folder outline: a project's
	gHealth           = "\U000F05F6" // md heart pulse: a project's health

	// Sentry's issues, the services' incidents
	gLevel      = ""
	gNew        = ""
	gRegressed  = "󰋚" // md history
	gEscalating = "󰔵" // md trending up
	gOngoing    = "󰅐" // md clock outline
	gEvents     = "󰐰" // md pulse
	gUsers      = "󰀄" // md account
	gIncident   = "󰧠" // md cloud alert: a service's incident

	// Nothing to show
	gNothing   = string(rune(0xF109F)) // md coffee maker: the stages', nothing needs you
	gNoProject = string(rune(0xF0DB5)) // md cactus
	gNoRow     = string(rune(0xF0CFE)) // md cursor default click outline: the details', no row
)
