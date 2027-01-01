package main

import "testing"

// As deck/glyphs' own are
func TestGlyphsPinned(t *testing.T) {
	for _, g := range []struct {
		name string
		got  string
		want rune
	}{
		{"gVerify", gVerify, 0xF0D9A},
		{"gLeaving", gLeaving, 0xF051B},
		{"gHealth", gHealth, 0xF05F6},
		{"gPaused", gPaused, 0xF03E4},
		{"gAnnotation", gAnnotation, 0xEB26},
		{"gPromptQueued", gPromptQueued, 0xEBD2},
		{"gThinking", gThinking, 0xF09D1},
		{"gPrompt", gPrompt, 0xF0757},
		{"gPromptUnsent", gPromptUnsent, 0xF060E},
		{"gBotReviewing", gBotReviewing, 0xF477},
		{"gBotFailed", gBotFailed, 0xF16A2},
		{"gApprovedElse", gApprovedElse, 0xF1914},
		{"gSpecMode", gSpecMode, 0xF122C},
		{"gNoiseHidden", gNoiseHidden, 0xF0613},
		{"gNextFile", gNextFile, 0xF090},
		{"gDuty", gDuty, 0xF087E},
		{"gIncident", gIncident, 0xF09E0},
		{"gReviewChanged", gReviewChanged, 0xF197D},
		{"gReviewTeam", gReviewTeam, 0xF000E},
		{"gNoTeam", gNoTeam, 0xF0B59},
		{"gNoPR", gNoPR, 0xEBBC},
		{"gNoReviewer", gNoReviewer, 0xF06D1},
		{"gSubagents", gSubagents, 0xF1A1A},
		{"gLeftover", gLeftover, 0xF0A7A},
		{"gAgentRunning", gAgentRunning, 0xF16A3},
		{"gAgentDone", gAgentDone, 0xF1719},
		{"gAgentAttention", gAgentAttention, 0xF169F},
		{"gAgentSpawning", gAgentSpawning, 0xF13F2},
		{"gLevel", gLevel, 0xE89F},
		{"gNew", gNew, 0xEB9A},
		{"gBack", gBack, 0xEC76},
		{"gRegressed", gRegressed, 0xF02DA},
		{"gEscalating", gEscalating, 0xF0535},
		{"gOngoing", gOngoing, 0xF0150},
		{"gEvents", gEvents, 0xF0430},
		{"gUsers", gUsers, 0xF0004},
		{"gInbox", gInbox, 0xF0120},
		{"gAgents", gAgents, 0xF167A},
		{"gShell", gShell, 0xF1183},
		{"gTicketTriage", gTicketTriage, 0xF0687},
		{"gTicketBacklog", gTicketBacklog, 0xF1978},
		{"gTicketTodo", gTicketTodo, 0xF0766},
		{"gTicketStarted", gTicketStarted, 0xF0A9F},
		{"gTicketHold", gTicketHold, 0xF0AA1},
		{"gTicketReview", gTicketReview, 0xF0AA3},
		{"gTicketValidation", gTicketValidation, 0xF0AA4},
		{"gTicketDone", gTicketDone, 0xF05E0},
		{"gTicketCanceled", gTicketCanceled, 0xF0159},
		{"gTicketDuplicate", gTicketDuplicate, 0xF073A},
		{"gProject", gProject, 0xF0256},
		{"gProgress", gProgress, 0xF0995},
		{"gBench", gBench, 0xF0CBD},
		{"gAudit", gAudit, 0xF08A8},
		{"gLoupe", gLoupe, 0xF1276},
		{"gOutbox", gOutbox, 0xF011D},
		{"gDollar", gDollar, 0xF01C1},
		{"gUnseen", gUnseen, 0xF0674},
		{"gAgentSilent", gAgentSilent, 0xF16A0},
		{"gAppUser", gAppUser, 0xF0D70},
		{"gNothing", gNothing, 0xF109F},
		{"gNoProject", gNoProject, 0xF0DB5},
		{"gNoRow", gNoRow, 0xF0CFE},
	} {
		if r := []rune(g.got); len(r) != 1 || r[0] != g.want {
			t.Errorf("%s: %q, want U+%X", g.name, g.got, g.want)
		}
	}
}
