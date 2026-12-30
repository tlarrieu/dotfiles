package main

import (
	"strings"
	"testing"
	"time"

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

// Each glyph pinned to its code point: style.go writes them as themselves,
// and an edit could drop or swap one silently, so they're numbers here.
func TestGlyphsPinned(t *testing.T) {
	for _, g := range []struct {
		name string
		got  string
		want rune
	}{
		{"gSuccess", gSuccess, 0xF05E1},
		{"gNvim", gNvim, 0xF36F},
		{"gBullet", gBullet, 0xF5EE},
		{"gBulletTie", gBulletTie, 0xF5F6},
		{"gBulletEnd", gBulletEnd, 0xF5F2},
		{"gBulletBend", gBulletBend, 0xF5FE},
		{"gBulletLast", gBulletLast, 0xF5F8},
		{"gBulletOn", gBulletOn, 0xF5FA},
		{"gSearch", gSearch, 0xF0349},
		{"gMention", gMention, 0xF0065},
		{"gLeaving", gLeaving, 0xF051B},
		{"gSnooze", gSnooze, 0xF068E},
		{"gHealth", gHealth, 0xF05F6},
		{"gPaused", gPaused, 0xF03E4},
		{"gSending", gSending, 0xF1165},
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
		{"gPromptQueued", gPromptQueued, 0xEBD2},
		{"gThinking", gThinking, 0xF09D1},
		{"gPrompt", gPrompt, 0xF0757},
		{"gPromptUnsent", gPromptUnsent, 0xF060E},
		{"gBotReviewing", gBotReviewing, 0xF477},
		{"gApproved", gApproved, 0xF0514},
		{"gBotFailed", gBotFailed, 0xF16A2},
		{"gApprovedElse", gApprovedElse, 0xF1914},
		{"gSpecMode", gSpecMode, 0xF122C},
		{"gNoiseHidden", gNoiseHidden, 0xF0613},
		{"gViewed", gViewed, 0xF0D05},
		{"gNextFile", gNextFile, 0xF090},
		{"gHexagonChecked", gHexagonChecked, 0xF0058},
		{"gTelescope", gTelescope, 0xE209},
		{"gWorktree", gWorktree, 0xEC7E},
		{"gModeNormal", gModeNormal, 0xF0E7B},
		{"gModeInsert", gModeInsert, 0xF03EA},
		{"gModeVisual", gModeVisual, 0xF0A6D},
		{"gModeCommand", gModeCommand, 0xF07B7},
		{"gModeLines", gModeLines, 0xF0AD9},
		{"gRepo", gRepo, 0xEA62},
		{"gGitHub", gGitHub, 0xF02A4},
		{"gBranch", gBranch, 0xE725},
		{"gUpdated", gUpdated, 0xF06B0},
		{"gDuty", gDuty, 0xF087E},
		{"gIncident", gIncident, 0xF09E0},
		{"gLocal", gLocal, 0xF062C},
		{"sepRight", sepRight, 0xE0BC},
		{"sepLeft", sepLeft, 0xE0BE},
		{"sepThinRight", sepThinRight, 0xE0BF},
		{"sepThin", sepThin, 0xE0BD},
		{"gHexagon", gHexagon, 0xF02D9},
		{"gHexagonOn", gHexagonOn, 0xF0AC8},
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
		{"gArchive", gArchive, 0xEA98},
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
		{"gAgents", gAgents, 0xF167A},
		{"gShell", gShell, 0xF1183},
		{"gTeam", gTeam, 0xF4FD},
		{"gAssignee", gAssignee, 0xF0009},
		{"gLabel", gLabel, 0xF04F9},
		{"gChecked", gChecked, 0xF0132},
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
		{"gDollar", gDollar, 0xF01C1},
		{"gNinePlus", gNinePlus, 0xF0FEE},
		{"gZero", gZero, 0xF0B39},
	} {
		if r := []rune(g.got); len(r) != 1 || r[0] != g.want {
			t.Errorf("%s: %q, want U+%X", g.name, g.got, g.want)
		}
	}
	for tab, want := range map[int]rune{tabMain: 0xF0CA0, tabActivity: 0xF0CA2, tabDiff: 0xF0CA4, tabPending: 0xF0CA6, tabAgent: 0xF01C1} { // the tabs' keys: md numeric 1 circle on
		if r := []rune(tabKeys[tab].glyph); len(r) != 1 || r[0] != want {
			t.Errorf("tabKeys[%d]: %q, want U+%X", tab, tabKeys[tab].glyph, want)
		}
	}
	for i, d := range pickDigits { // a small picker's numbers: md numeric 1 on
		if want := rune(0xF0B3A + i); []rune(d.glyph)[0] != want {
			t.Errorf("pickDigits[%d]: %U, want %U", i, []rune(d.glyph)[0], want)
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
	for cells, want := range map[int]string{10: "▰▰▰▰▱▱▱▱▱▱", 9: "▰▰▰▰▱▱▱▱▱"} {
		if got := wideBar("▰▰▱▱▱", cells); got != want {
			t.Errorf("wide, %d cells: %q, want %q", cells, got, want)
		}
	}
	if got := wideBar("▰▰▰▰▰", 9); got != strings.Repeat("▰", 9) {
		t.Errorf("full, 9 cells: %q", got)
	}
}

// cut and cutLeft stay within the width, an ellipsis for what's left out,
// each style closed so what follows isn't in it; a long line at once.
func TestCut(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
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

func TestFileIconsPinned(t *testing.T) {
	for _, f := range []struct {
		key  string
		want rune
	}{
		{".rb", 0xF0D2D},
		{"gemfile", 0xF0D2D},
		{".gemspec", 0xF0D2D},
		{".ru", 0xF0D2D},
		{"config.ru", 0xF0D2D},
		{".jbuilder", 0xF0D2D},
		{".irbrc", 0xF0D2D},
		{".irbrc.local", 0xF0D2D},
		{".pryrc", 0xF0D2D},
		{".pryrc.local", 0xF0D2D},
		{".rake", 0xF08D6},
		{"rakefile", 0xF08D6},
		{".erb", 0xF0174},
		{"routes.rb", 0xF046A},
		{"seeds.rb", 0xF0E62},
		{"database.yml", 0xF164B},
		{".ruby-version", 0xF03A0},
		{".ruby-gemset", 0xF0E62},
		{".rubocop.yml", 0xE64F},
		{".html", 0xF05C0},
		{".templ", 0xF05C0},
		{".gotmpl", 0xF05C0},
		{".mjml", 0xF0174},
		{".css", 0xF0423},
		{".scss", 0xF0423},
		{".js", 0xE60C},
		{".mjs", 0xE60C},
		{".ts", 0xE628},
		{".tsx", 0xE628},
		{".jsx", 0xF0708},
		{".test.jsx", 0xF0708},
		{".spec.jsx", 0xF0708},
		{".test.tsx", 0xF0708},
		{".spec.tsx", 0xF0708},
		{"tailwind.config.js", 0xF13FF},
		{"package.json", 0xEB29},
		{"robots.txt", 0xF169D},
		{"favicon.ico", 0xF005},
		{"favicon_dev.ico", 0xF005},
		{"favicon_staging.ico", 0xF005},
		{".go", 0xF07D3},
		{"go.mod", 0xF0431},
		{"go.sum", 0xF03A0},
		{".mod", 0xE65E},
		{".lua", 0xF08B1},
		{".sh", 0xF1183},
		{".bash", 0xF1183},
		{".bashrc", 0xF1183},
		{".zsh", 0xE795},
		{".fish", 0xF023A},
		{".py", 0xE606},
		{".sql", 0xE706},
		{".ml", 0xE67A},
		{".mli", 0xE67A},
		{"dune", 0xE2A6},
		{"dune-project", 0xE2A6},
		{".c", 0xE61E},
		{".cpp", 0xE61D},
		{".hs", 0xF0C92},
		{".rs", 0xE68B},
		{".lisp", 0xE6B0},
		{".java", 0xF0F4},
		{".jar", 0xF0F4},
		{".pl", 0xE67E},
		{".vim", 0xE7C5},
		{".tex", 0xE69B},
		{".typ", 0xF37F},
		{".gabc", 0xF0F72},
		{".md", 0xF48A},
		{".txt", 0xF15C},
		{".log", 0xF18D},
		{".json", 0xF0169},
		{".yml", 0xF0DD0},
		{".yaml", 0xF0DD0},
		{".toml", 0xE6B2},
		{".edi", 0xF1860},
		{".edifact", 0xF1860},
		{".ledger", 0xF0B63},
		{"license", 0xF0FC3},
		{".exe", 0xEAE8},
		{".lock", 0xF0221},
		{"package-lock.json", 0xF0221},
		{".png", 0xE60D},
		{".jpg", 0xE60D},
		{".jpeg", 0xE60D},
		{".gif", 0xE60D},
		{".svg", 0xE60D},
		{".ico", 0xE60D},
		{"makefile", 0xF1323},
		{".mk", 0xF1323},
		{"justfile", 0xF0AD},
		{"dockerfile", 0xE650},
		{"docker-compose.yml", 0xE650},
		{".dockerignore", 0xE650},
		{".gitignore", 0xE668},
		{".gitconfig", 0xE65D},
		{".gitmodules", 0xE65D},
		{".gitattributes", 0xE65D},
		{".keep", 0xF417},
		{".ignore", 0xE668},
		{".rgignore", 0xE668},
		{".fdignore", 0xE668},
		{".conf", 0xE615},
		{".ini", 0xE615},
		{".kitty", 0xF011B},
		{".desktop", 0xF1577},
		{".dircolors", 0xF0301},
		{".dir_colors", 0xF0301},
		{"xorg.conf", 0xF369},
		{".xresources", 0xF369},
		{".xdefaults", 0xF369},
		{".xprofile", 0xF369},
		{".neomuttrc", 0xE615},
		{"neomuttrc", 0xE615},
		{"mailcap", 0xE615},
		{"zathurarc", 0xE615},
	} {
		if r := []rune(fileKinds[f.key].glyph); len(r) != 1 || r[0] != f.want {
			t.Errorf("%s: %q, want %U", f.key, fileKinds[f.key].glyph, f.want)
		}
	}
	if r := []rune(gFile); len(r) != 1 || r[0] != 0xF15C {
		t.Errorf("gFile: %q", gFile)
	}
	if len(fileKinds) != 116 {
		t.Errorf("%d icons, some not pinned", len(fileKinds))
	}
	for path, want := range map[string]string{"app/models/invoice.rb": fileKinds[".rb"].glyph, "Gemfile.lock": fileKinds[".lock"].glyph,
		"Gemfile": fileKinds[".rb"].glyph, "README.MD": fileKinds[".md"].glyph, "bin/setup": gFile, "config/routes.rb": "󰑪",
		"web/App.test.tsx": "󰜈", "web/App.tsx": "", "show.html.erb": "󰅴", "deck/go.mod": "󰐱"} {
		if got := ansi.Strip(fileIcon(path)); got != want+" " {
			t.Errorf("%s: %q, want %q", path, got, want+" ")
		}
	}
}

// The files' filetypes, as nvim names them; an unknown one falls back to the
// extension.
func TestFileType(t *testing.T) {
	for path, want := range map[string]string{"app/models/invoice.rb": "ruby", "Gemfile": "ruby", "web/App.tsx": "typescriptreact",
		"go.mod": "gomod", "app/views/show.html.erb": "eruby", "logo.png": "png", "Gemfile.lock": "lock", "bin/setup": "text", "LICENSE": "text", "web/App.test.tsx": "typescriptreact"} {
		if got := fileKindOf(path).filetype; got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}

// A turn of the bar, a turn of the dots: each frame its own, a cell wide
func TestTightSpin(t *testing.T) {
	seen := map[string]bool{}
	for _, f := range spinFrames {
		dots := tightSpin(f)
		if w(dots) != 1 || seen[dots] {
			t.Errorf("%q: %q", f, dots)
		}
		seen[dots] = true
	}
}
