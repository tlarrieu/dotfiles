package main

import "github.com/charmbracelet/lipgloss"

// Glyphs: Nerd Font codepoints (escaped, so
// that no edit can drop them silently)
const (
	gSuccess        = "\uf058"
	gFailure        = "\uf530"
	gPending        = "\U000F0996"
	gConflict       = "\U000F0029"
	gDraft          = "\uf4dd"
	gChanges        = "\U000F03EB"
	gBotReviewing   = "\uf477"
	gApproved       = "\U000F0513"
	gReviewRequired = "\U000F0208"
	gReviewTeam     = "\U000F000E"
	gNoTeam         = "\U000F0B59"
	gNoPR           = "\uebbc"
	gNoReviewer     = "\U000F0209"
	gUnknown        = "\U000F051F"
	gQueued         = "\uf4db"
	gMerged         = "\uf419"
	gDeploying      = "\U000F14DE"
	gDeployed       = "\U000F0160"
	gAuto           = "\U000F062C"
	gPrompt         = "\uf408"
	gQueuePos       = "\uea90"
	gThread         = "\ueac7"
	gComment        = "\uec0a"
	gMain           = "\uec43"
	gUnpushed       = "\U000F011D"
	gChangesLocal   = "\U000F0D13"
	gAgentRunning   = "\U000F16A3"
	gAgentDone      = "\U000F1719"
	gAgentAttention = "\U000F169F"
)

// The band's rounded ends: powerline's half circles (kitty draws them
// itself, in exactly one cell)
const (
	gCapLeft   = "\ue0b6"
	gCapRight  = "\ue0b4"
	gCursor    = "\U000f0ac8" // hexagon slice 6 (full): the row (or skill) selected
	gCursorOff = "\U000f02d9" // hexagon outline: the others
)

// countGlyph: a section's count, as a glyph: md-numeric_0_circle to
// md-numeric_9_circle (every other code point, each before its outline),
// then md-numeric_9_plus_circle past 9
func countGlyph(n int) string {
	if n > 9 {
		return "\U000F0CB2"
	}
	return string(rune(0xF0C9E + 2*max(n, 0)))
}

var sizeGlyphs = map[string]string{
	"XS": "\U000F13A3", "S": "\U000F13A4", "M": "\U000F13A5", "L": "\U000F13A6", "XL": "\U000F13A7",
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
	"NO_TEAM":            {gNoTeam, yellow, "none of my teams asked"},
	"NO_REVIEWER":        {gNoReviewer, yellow, "bots only, no human"},
	"UNKNOWN":            {gUnknown, blue, "mergeability unknown"},
	"QUEUED":             {gQueued, dim, "in the merge queue"},
	"NO_PR":              {gNoPR, dim, "no pull request"},
	"MERGED":             {gMerged, magenta, "merged"},
	"DEPLOYING":          {gDeploying, blue, "deploying"},
	"DEPLOYED":           {gDeployed, green, "deployed"},
}

var agentFaces = map[string]face{
	"running":    {gAgentRunning, blue, "running"},
	"monitoring": {gAgentRunning, cyan, "monitoring"},
	"done":       {gAgentDone, green, "done"},
	"attention":  {gAgentAttention, yellow, "needs you"},
	"idle":       {gAgentDone, dim, "idle"},
}
