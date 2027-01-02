package glyphs

import (
	"slices"
	"testing"
)

func TestCountGlyph(t *testing.T) {
	for n, want := range map[int]rune{0: 0xF0C9E, 1: 0xF0CA0, 3: 0xF0CA4, 9: 0xF0CB0, 10: 0xF0CB2, 42: 0xF0CB2} {
		if got := []rune(Count(n))[0]; got != want {
			t.Errorf("countGlyph(%d) = U+%X, want U+%X", n, got, want)
		}
	}
}

// Each glyph pinned to its code point: they're written as themselves,
// and an edit could drop or swap one silently, so they're numbers here.
func TestGlyphsPinned(t *testing.T) {
	for _, g := range []struct {
		name string
		got  string
		want rune
	}{
		{"Prompt", Prompt, 0xF0757},
		{"PromptQueued", PromptQueued, 0xEBD2},
		{"Success", Success, 0xF05E1},
		{"Nvim", Nvim, 0xF36F},
		{"Bullet", Bullet, 0xF5EE},
		{"BulletTie", BulletTie, 0xF5F6},
		{"BulletEnd", BulletEnd, 0xF5F2},
		{"BulletBend", BulletBend, 0xF5FE},
		{"BulletLast", BulletLast, 0xF5F8},
		{"BulletOn", BulletOn, 0xF5FA},
		{"Search", Search, 0xF0349},
		{"Mention", Mention, 0xF0065},
		{"Snooze", Snooze, 0xF068E},
		{"Sending", Sending, 0xF1165},
		{"Note", Note, 0xF449},
		{"Tip", Tip, 0xF400},
		{"Important", Important, 0xF50A},
		{"Warning", Warning, 0xF421},
		{"Caution", Caution, 0xF46E},
		{"Failure", Failure, 0xF015A},
		{"SignedOut", SignedOut, 0xF0BE7},
		{"Canceled", Canceled, 0xF073A},
		{"Skipped", Skipped, 0xEC6A},
		{"Pending", Pending, 0xF0996},
		{"Conflict", Conflict, 0xEC6E},
		{"Draft", Draft, 0xF4DD},
		{"Changes", Changes, 0xF03EB},
		{"Discard", Discard, 0xF0187},
		{"Delete", Delete, 0xF0683},
		{"Approved", Approved, 0xF0514},
		{"Viewed", Viewed, 0xF0D05},
		{"HexagonChecked", HexagonChecked, 0xF0058},
		{"Telescope", Telescope, 0xE209},
		{"Worktree", Worktree, 0xEC7E},
		{"ModeNormal", ModeNormal, 0xF0E7B},
		{"ModeInsert", ModeInsert, 0xF03EA},
		{"ModeVisual", ModeVisual, 0xF0A6D},
		{"ModeCommand", ModeCommand, 0xF07B7},
		{"ModeLines", ModeLines, 0xF0AD9},
		{"Repo", Repo, 0xEA62},
		{"GitHub", GitHub, 0xF02A4},
		{"Branch", Branch, 0xE725},
		{"Updated", Updated, 0xF06B0},
		{"Local", Local, 0xF062C},
		{"sepRight", SepRight, 0xE0BC},
		{"sepLeft", SepLeft, 0xE0BE},
		{"sepThinRight", SepThinRight, 0xE0BF},
		{"sepThin", SepThin, 0xE0BD},
		{"Hexagon", Hexagon, 0xF02D9},
		{"HexagonOn", HexagonOn, 0xF0AC8},
		{"Hunk", Hunk, 0xF0DA},
		{"ReviewRequired", ReviewRequired, 0xF06D0},
		{"CodeOwner", CodeOwner, 0xF0A12},
		{"Unknown", Unknown, 0xF051F},
		{"Queued", Queued, 0xF4DB},
		{"Merged", Merged, 0xF419},
		{"Unassigned", Unassigned, 0xF2BE},
		{"Project", Project, 0xF01A7},
		{"Archive", Archive, 0xEA98},
		{"Pinned", Pinned, 0xEBA0},
		{"PullRequest", PullRequest, 0xF407},
		{"PullClosed", PullClosed, 0xF4DC},
		{"Deploying", Deploying, 0xF14DE},
		{"Deployed", Deployed, 0xF0160},
		{"Auto", Auto, 0xF062C},
		{"QueuePos", QueuePos, 0xEA90},
		{"Thread", Thread, 0xEC37},
		{"Stack", Stack, 0xF0328},
		{"Comment", Comment, 0xEA6B},
		{"Paperclip", Paperclip, 0xF03E2},
		{"Reply", Reply, 0xF0F20},
		{"DraftComment", DraftComment, 0xEA73},
		{"Main", Main, 0xEC43},
		{"Unpushed", Unpushed, 0xF011D},
		{"ChangesLocal", ChangesLocal, 0xF0D13},
		{"Team", Team, 0xF4FD},
		{"Assignee", Assignee, 0xF0009},
		{"Label", Label, 0xF04F9},
		{"Checked", Checked, 0xF0132},
		{"Urgent", Urgent, 0xF0027},
		{"High", High, 0xF08BE},
		{"Medium", Medium, 0xF08BD},
		{"Low", Low, 0xF08BC},
		{"NoPriority", NoPriority, 0xF0374},
		{"Due", Due, 0xF00F0},
		{"CapLeft", CapLeft, 0xE0B6},
		{"CapRight", CapRight, 0xE0B4},
		{"Filter", Filter, 0xF0233},
		{"sizeGlyphs[XS]", Sizes["XS"], 0xF13A3},
		{"sizeGlyphs[S]", Sizes["S"], 0xF13A4},
		{"sizeGlyphs[M]", Sizes["M"], 0xF13A5},
		{"sizeGlyphs[L]", Sizes["L"], 0xF13A6},
		{"sizeGlyphs[XL]", Sizes["XL"], 0xF13A7},
		{"NinePlus", NinePlus, 0xF0FEE},
		{"Zero", Zero, 0xF0B39},
		{"NoMatch", NoMatch, 0xF0980},
		{"SepRight", SepRight, 0xE0BC},
		{"SepLeft", SepLeft, 0xE0BE},
		{"SepThinRight", SepThinRight, 0xE0BF},
		{"SepThin", SepThin, 0xE0BD},
	} {
		if r := []rune(g.got); len(r) != 1 || r[0] != g.want {
			t.Errorf("%s: %q, want U+%X", g.name, g.got, g.want)
		}
	}
	for i, d := range Digits { // a small picker's numbers: md numeric 1 on
		if want := rune(0xF0B3A + i); []rune(d)[0] != want {
			t.Errorf("Digits[%d]: %U, want %U", i, []rune(d)[0], want)
		}
	}
}

// Loading: a hexagon filling up a slice at a time, two cells wide
func TestSpinFrames(t *testing.T) {
	if want := []string{"󰫃 ", "󰫄 ", "󰫅 ", "󰫆 ", "󰫇 ", "󰫈 "}; !slices.Equal(Spin, want) {
		t.Errorf("frames %q, want %q", Spin, want)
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
		if r := []rune(Files[f.key].Glyph); len(r) != 1 || r[0] != f.want {
			t.Errorf("%s: %q, want %U", f.key, Files[f.key].Glyph, f.want)
		}
	}
	if r := []rune(File); len(r) != 1 || r[0] != 0xF15C {
		t.Errorf("gFile: %q", File)
	}
	if len(Files) != 116 {
		t.Errorf("%d icons, some not pinned", len(Files))
	}
	for path, want := range map[string]string{"app/models/invoice.rb": Files[".rb"].Glyph, "Gemfile.lock": Files[".lock"].Glyph,
		"Gemfile": Files[".rb"].Glyph, "README.MD": Files[".md"].Glyph, "bin/setup": File, "config/routes.rb": "󰑪",
		"web/App.test.tsx": "󰜈", "web/App.tsx": "", "show.html.erb": "󰅴", "deck/go.mod": "󰐱"} {
		if got := OfFile(path).Glyph; got != want {
			t.Errorf("%s: %q, want %q", path, got, want+" ")
		}
	}
}

// The files' filetypes, as nvim names them; an unknown one falls back to the
// extension.
func TestFileType(t *testing.T) {
	for path, want := range map[string]string{"app/models/invoice.rb": "ruby", "Gemfile": "ruby", "web/App.tsx": "typescriptreact",
		"go.mod": "gomod", "app/views/show.html.erb": "eruby", "logo.png": "png", "Gemfile.lock": "lock", "bin/setup": "text", "LICENSE": "text", "web/App.test.tsx": "typescriptreact"} {
		if got := OfFile(path).Filetype; got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}
