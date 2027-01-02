package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/theme"

	"github.com/charmbracelet/lipgloss"
)

type face struct {
	glyph string
	style lipgloss.Style
	word  string
}

var faces = map[string]face{
	"SUCCESS":            {glyphs.Success, theme.Green, "passing"},
	"FAILURE":            {glyphs.Failure, theme.Red, "failing"},
	"CANCELLED":          {glyphs.Canceled, theme.Dim, "cancelled"},
	"PENDING":            {glyphs.Pending, theme.Blue, "running"},
	"CONFLICT":           {glyphs.Conflict, theme.Red, "conflicts with its base"},
	"DRAFT":              {glyphs.Draft, theme.Dim, "draft"},
	"CHANGES_REQUESTED":  {glyphs.Changes, theme.Yellow, "changes requested"},
	"APPROVED":           {glyphs.Approved, theme.Green, "approved"},
	"BOT_REVIEWING":      {gBotReviewing, theme.Blue, "a bot is reviewing"},
	"BOT_REVIEW_FAILED":  {gBotFailed, theme.Red, "a bot's review failed"},
	"APPROVED_ELSEWHERE": {gApprovedElse, theme.Dim, "approved, by none of my teams"},
	"REVIEW_REQUIRED":    {glyphs.PullRequest, theme.Dim, "review required"},
	"OPEN":               {glyphs.PullRequest, theme.Dim, "open"},
	"REVIEW_TEAM":        {gReviewTeam, theme.Dim, "requested from my team"},
	"REVIEW_CHANGED":     {gReviewChanged, theme.Yellow, "changed since my review"},
	"NO_TEAM":            {gNoTeam, theme.Yellow, "none of my teams asked"},
	"NO_REVIEWER":        {gNoReviewer, theme.Yellow, "bots only, no human"},
	"UNKNOWN":            {glyphs.Unknown, theme.Blue, "mergeability unknown"},
	"QUEUED":             {glyphs.Queued, theme.Dim, "in the merge queue"},
	"NO_PR":              {gNoPR, theme.Dim, "no pull request"},
	"MERGED":             {glyphs.Merged, theme.Magenta, "merged"},
	"CLOSED":             {glyphs.PullClosed, theme.Red, "closed"},
	"DEPLOYING":          {glyphs.Deploying, theme.Blue, "deploying"},
	"DEPLOYED":           {glyphs.Deployed, theme.Green, "deployed"},

	"FATAL":      {gLevel, theme.Red.Bold(true), "fatal"},
	"ERROR":      {gLevel, theme.Red, "error"},
	"WARNING":    {gLevel, theme.Yellow, "warning"},
	"INFO":       {gLevel, theme.Blue, "info"},
	"DEBUG":      {gLevel, theme.Dim, "debug"},
	"NEW":        {gNew, theme.Yellow, "new"},
	"REGRESSED":  {gRegressed, theme.Red, "regressed"},
	"ESCALATING": {gEscalating, theme.Red.Bold(true), "escalating"},
	"ONGOING":    {gOngoing, theme.Dim, "ongoing"},

	"TICKET_TRIAGE":     {gTicketTriage, theme.Magenta, "in triage"},
	"TICKET_BACKLOG":    {gTicketBacklog, theme.Dim, "in the backlog"},
	"TICKET_UNSTARTED":  {gTicketTodo, theme.Plain(), "to do"},
	"TICKET_STARTED":    {gTicketStarted, theme.Yellow, "started"},
	"TICKET_HOLD":       {gTicketHold, theme.Red, "on hold"},
	"TICKET_REVIEW":     {gTicketReview, theme.Green, "in review"},
	"TICKET_VALIDATION": {gTicketValidation, theme.Cyan, "in validation"},
	"TICKET_COMPLETED":  {gTicketDone, theme.Dim, "done"},
	"TICKET_CANCELED":   {gTicketCanceled, theme.Dim, "canceled"},
	"TICKET_TRASHED":    {glyphs.Delete, theme.Red, "deleted"},
	"TICKET_DUPLICATE":  {gTicketDuplicate, theme.Dim, "duplicate"},
	"URGENT":            {glyphs.Urgent, theme.Red.Bold(true), "urgent"},
	"HIGH":              {glyphs.High, theme.Red, "high"},
	"MEDIUM":            {glyphs.Medium, theme.Yellow, "medium"},
	"LOW":               {glyphs.Low, theme.Blue, "low"},
	"NO_PRIORITY":       {glyphs.NoPriority, theme.Dim, "no priority"},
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
	"running":    {glyph: gAgentRunning, style: theme.Blue},
	"monitoring": {glyph: gAgentRunning, style: theme.Cyan},
	"done":       {glyph: gAgentDone, style: theme.Green},
	"attention":  {glyph: gAgentAttention, style: theme.Yellow},
	"idle":       {glyph: gAgentDone, style: theme.Dim},
	"stuck":      {glyph: gAgentRunning, style: theme.Red}, // no state of its own: running, by the row's level
}

func agentFace(r *board.Row) (face, bool) {
	if r.Agent == "running" && r.Level == board.Stuck {
		return agentFaces["stuck"], true
	}
	f, ok := agentFaces[r.Agent]
	return f, ok
}

// fileIcon: path's glyph, dimmed, a space after it: the glyph spans two
// cells
func fileIcon(path string) string {
	return theme.Dim.Render(glyphs.OfFile(path).Glyph + " ")
}
