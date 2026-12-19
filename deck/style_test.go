package main

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestCountGlyph(t *testing.T) {
	for n, want := range map[int]rune{0: 0xF0C9E, 1: 0xF0CA0, 3: 0xF0CA4, 9: 0xF0CB0, 10: 0xF0CB2, 42: 0xF0CB2} {
		if got := []rune(countGlyph(n))[0]; got != want {
			t.Errorf("countGlyph(%d) = U+%X, want U+%X", n, got, want)
		}
	}
}

// Each glyph, pinned to its code point: they're written as themselves in
// style.go (easier to see), and an edit can drop or swap one silently.
// Here as numbers, out of an edit's reach
func TestGlyphsPinned(t *testing.T) {
	for _, g := range []struct {
		name string
		got  string
		want rune
	}{
		{"gSuccess", gSuccess, 0xF05E1},
		{"gNote", gNote, 0xF449},
		{"gAnnotation", gAnnotation, 0xEB26},
		{"gTip", gTip, 0xF400},
		{"gImportant", gImportant, 0xF50A},
		{"gWarning", gWarning, 0xF421},
		{"gCaution", gCaution, 0xF46E},
		{"gFailure", gFailure, 0xF015A},
		{"gCanceled", gCanceled, 0xF073A},
		{"gPending", gPending, 0xF0996},
		{"gConflict", gConflict, 0xEC6E},
		{"gDraft", gDraft, 0xF4DD},
		{"gChanges", gChanges, 0xF03EB},
		{"gDiscard", gDiscard, 0xF0187},
		{"gThinking", gThinking, 0xF09D1},
		{"gPrompt", gPrompt, 0xF0757},
		{"gBotReviewing", gBotReviewing, 0xF477},
		{"gApproved", gApproved, 0xF0514},
		{"gSpecMode", gSpecMode, 0xF122C},
		{"gNoiseHidden", gNoiseHidden, 0xF0613},
		{"gViewed", gViewed, 0xF0D05},
		{"gNextFile", gNextFile, 0xF090},
		{"gHunk", gHunk, 0xF0DA},
		{"gReviewRequired", gReviewRequired, 0xF06D0},
		{"gCodeOwner", gCodeOwner, 0xF0A12},
		{"gReviewChanged", gReviewChanged, 0xF197D},
		{"gReviewTeam", gReviewTeam, 0xF000E},
		{"gNoTeam", gNoTeam, 0xF0B59},
		{"gNoPR", gNoPR, 0xEBBC},
		{"gNoReviewer", gNoReviewer, 0xF06D1},
		{"gUnknown", gUnknown, 0xF051F},
		{"gQueued", gQueued, 0xF4DB},
		{"gMerged", gMerged, 0xF419},
		{"gUnassigned", gUnassigned, 0xF0B55},
		{"gArchive", gArchive, 0xF003C},
		{"gPinned", gPinned, 0xEBA0},
		{"gPullRequest", gPullRequest, 0xF407},
		{"gPullClosed", gPullClosed, 0xF4DC},
		{"gDeploying", gDeploying, 0xF14DE},
		{"gDeployed", gDeployed, 0xF0160},
		{"gAuto", gAuto, 0xF062C},
		{"gQueuePos", gQueuePos, 0xEA90},
		{"gThread", gThread, 0xEC37},
		{"gStack", gStack, 0xF0328},
		{"gComment", gComment, 0xEA6B},
		{"gPaperclip", gPaperclip, 0xF03E2},
		{"gReply", gReply, 0xF0F20},
		{"gDraftComment", gDraftComment, 0xEA73},
		{"gMain", gMain, 0xEC43},
		{"gUnpushed", gUnpushed, 0xF011D},
		{"gChangesLocal", gChangesLocal, 0xF0D13},
		{"gAgentRunning", gAgentRunning, 0xF16A3},
		{"gAgentDone", gAgentDone, 0xF1719},
		{"gAgentAttention", gAgentAttention, 0xF169F},
		{"gAgentSpawning", gAgentSpawning, 0xF13F2},
		{"gLevel", gLevel, 0xE89F},
		{"gNew", gNew, 0xEB9A},
		{"gRegressed", gRegressed, 0xF02DA},
		{"gEscalating", gEscalating, 0xF0535},
		{"gOngoing", gOngoing, 0xF0150},
		{"gEvents", gEvents, 0xF0430},
		{"gUsers", gUsers, 0xF0004},
		{"gInbox", gInbox, 0xF0120},
		{"gDeck", gDeck, 0xF0031},
		{"gAgents", gAgents, 0xF167A},
		{"gNext", gNext, 0xF08C9},
		{"gProjects", gProjects, 0xEABE},
		{"gTeam", gTeam, 0xF0849},
		{"gAssignee", gAssignee, 0xF0009},
		{"gLabel", gLabel, 0xF04F9},
		{"gChecked", gChecked, 0xF0132},
		{"gUnchecked", gUnchecked, 0xF0131},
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
		{"gUrgent", gUrgent, 0xF0027},
		{"gHigh", gHigh, 0xF08BE},
		{"gMedium", gMedium, 0xF08BD},
		{"gLow", gLow, 0xF08BC},
		{"gNoPriority", gNoPriority, 0xF0374},
		{"gDue", gDue, 0xF00F0},
		{"gProject", gProject, 0xF0256},
		{"gProgress", gProgress, 0xF0995},
		{"gCapLeft", gCapLeft, 0xE0B6},
		{"gCapRight", gCapRight, 0xE0B4},
		{"gFilter", gFilter, 0xF0233},
		{"gCursor", gCursor, 0xF0AC8},
		{"gCursorOff", gCursorOff, 0xF02D9},
		{"sizeGlyphs[XS]", sizeGlyphs["XS"], 0xF13A3},
		{"sizeGlyphs[S]", sizeGlyphs["S"], 0xF13A4},
		{"sizeGlyphs[M]", sizeGlyphs["M"], 0xF13A5},
		{"sizeGlyphs[L]", sizeGlyphs["L"], 0xF13A6},
		{"sizeGlyphs[XL]", sizeGlyphs["XL"], 0xF13A7},
		{"gBench", gBench, 0xF0CBD},
		{"gAudit", gAudit, 0xF08A8},
		{"gLoupe", gLoupe, 0xF1276},
		{"gOutbox", gOutbox, 0xF011D},
		{"gTick", gTick, 0x25B0},
		{"gTickEmpty", gTickEmpty, 0x25B1},
	} {
		if r := []rune(g.got); len(r) != 1 || r[0] != g.want {
			t.Errorf("%s: %q, want U+%X", g.name, g.got, g.want)
		}
	}
}

// The loading bar fills up a tick at a time, then starts over empty
func TestSpinFrames(t *testing.T) {
	want := []string{"▰▱▱▱▱", "▰▰▱▱▱", "▰▰▰▱▱", "▰▰▰▰▱", "▰▰▰▰▰", "▱▱▱▱▱"}
	if strings.Join(spinFrames, "|") != strings.Join(want, "|") {
		t.Fatalf("frames %q, want %q", spinFrames, want)
	}
	for _, f := range spinFrames {
		if w(f) != barCells {
			t.Errorf("%q: %d cells, want %d", f, w(f), barCells)
		}
	}
	if got := wideBar("▰▰▱▱▱"); got != "▰▰▰▰▱▱▱▱▱▱" {
		t.Errorf("wide: %q", got)
	}
}

// cut, cutLeft: within the width, an ellipsis for what's left out, each
// style closed (what follows not in it); a long line at once
func TestCut(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(was)
	s := cyan.Render("someone-with-a-long-name") + dim.Render(" · 2h ago")
	for name, got := range map[string]string{"cut": cut(s, 20), "cutLeft": cutLeft(s, 20)} {
		if w(got) != 20 || !strings.Contains(got, "…") || !strings.HasSuffix(got, "\x1b[0m") {
			t.Errorf("%s: %q, width %d", name, got, w(got))
		}
	}
	if got := ansi.Strip(cutLeft("app/models/money.rb", 10)); got != "…/money.rb" {
		t.Errorf("cutLeft: %q", got)
	}
	if cut("short", 10) != "short" || cut("x", 0) != "" {
		t.Error("cut: short, or no room")
	}
	start := time.Now()
	cut(strings.Repeat("x", 80000), 70)
	cutLeft(strings.Repeat("x", 80000), 70)
	if took := time.Since(start); took > 100*time.Millisecond {
		t.Errorf("80 KB cut in %s", took)
	}
}
