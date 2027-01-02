// Package glyphs: icons any app could use, by what they're for (git.go: what
// git and GitHub have): Nerd Font's but where told. Each is a character alone, two cells wide: styled along with a space
// after it. Written as themselves, pinned by code point in the tests: an edit
// can drop one silently.
//
// What a state is drawn with, its color and its word are the app's to tell.
package glyphs

const (
	Success   = "󰗡" // md check circle outline: the size of the md glyphs around it
	Failure   = "󰅚" // md close circle outline: as Success
	Canceled  = "󰜺" // md cancel: not a failure of its own
	SignedOut = "󰯧" // md account off outline: a service I'm signed out of, not failing
	Skipped   = "" // codicon: a slashed circle, the size of Success (oct skip, GitHub's own, is larger)
	Pending   = "󰦖"
	Unknown   = "󰔟"
	Checked   = "󰄲" // md checkbox marked
	Sending   = "󱅥" // md send outline: sent, its answer awaited
	Updated   = "󰚰" // md update: when the data was last loaded
	Deploying = "󱓞"
	Deployed  = "󰅠"

	Search       = string(rune(0xF0349)) // md magnify
	Filter       = "󰈳"
	NoMatch      = string(rune(0xF0980)) // md magnify close: the filter's, nothing matching
	Prompt       = "󰝗"                   // md format quote open: a prompt of mine, atop its turn's card
	PromptQueued = ""                   // cod layers: my prompt waiting for its agent's turn to end
	Mention      = string(rune(0xF0065)) // md at
	Snooze       = string(rune(0xF068E)) // md alarm snooze
	Archive      = ""                   // cod archive
	Pinned       = ""                   // cod pinned
	Label        = "󰓹"                   // md tag
	Project      = string(rune(0xF01A7)) // md cube outline: Linear's
	Due          = "󰃰"                   // md calendar clock
	Team         = ""                   // oct people
	Assignee     = "󰀉"                   // md account circle
	Unassigned   = ""                   // fa user circle outline: no one's
	Nvim         = ""                   // linux neovim

	Urgent     = "󰀧" // md alert box
	High       = "󰢾" // md signal cellular 3
	Medium     = "󰢽" // md signal cellular 2
	Low        = "󰢼" // md signal cellular 1
	NoPriority = "󰍴" // md minus

	ModeNormal  = "󰹻" // the mode icons, as my nvim statusline has them: normal
	ModeInsert  = "󰏪" // insert: typing (the filter, a picker, a prompt)
	ModeVisual  = "󰩭" // visual: a range of lines
	ModeCommand = "󰞷" // command: a chord begun
	ModeLines   = "󰫙" // select: a cursor on a line

	CapLeft      = ""
	CapRight     = ""
	SepRight     = "" // powerline upper left triangle: a left block's end
	SepLeft      = "" // powerline upper right triangle: a right block's start
	SepThinRight = "" // powerline thin, right: apart in a right block
	SepThin      = "" // powerline thin, left: apart in a left block
	GaugeOn      = "▰" // a gauge's cells, used and not
	GaugeOff     = "▱"
	Zero         = "󰬹" // md numeric 0: a count of none
	NinePlus     = "󰿮" // md numeric 9 plus: a count past 9

	// kitty's own drawings, as its box's: a dot, and those a line joins from
	// under it, from its left, from both, from over it, from over and under.
	// Escaped: no font shows them
	Bullet     = "\uf5ee"
	BulletTie  = "\uf5f6"
	BulletEnd  = "\uf5f2"
	BulletBend = "\uf5fe"
	BulletLast = "\uf5f8"
	BulletOn   = "\uf5fa"

	// A row under another it links to, drawn as a tree: LinkLast ends a unit
	LinkFirst = "╭─" // the first of several sharing what's under them
	LinkTee   = "├─"
	LinkLast  = "╰─"

	Note      = "" // a callout's: > [!NOTE]
	Tip       = "" // > [!TIP]
	Important = "" // > [!IMPORTANT]
	Warning   = "" // > [!WARNING]
	Caution   = "" // > [!CAUTION]

	Hexagon        = "󰋙" // md hexagon outline
	HexagonOn      = "󰫈" // md hexagon slice 6
	HexagonChecked = "󰁘" // md arrow right bold hexagon outline
	Delete         = "󰚃" // md delete circle
	Telescope      = "" // fae telescope: a picker's filter
	Paperclip      = "󰏢" // md paperclip: a file attached
)
