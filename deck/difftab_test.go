package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/pullrequest"
	"deck/theme"
	"deck/ui"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

const sampleDiff = `diff --git a/app/models/invoice.rb b/app/models/invoice.rb
index 1111111..2222222 100644
--- a/app/models/invoice.rb
+++ b/app/models/invoice.rb
@@ -10,4 +10,5 @@ class Invoice
   def total
-    lines.sum(&:amount)
+    amount = lines.sum(&:amount)
+    [amount, 0].max
   end
diff --git a/old_name.rb b/new_name.rb
similarity index 90%
rename from old_name.rb
rename to new_name.rb
diff --git a/spec/invoice_spec.rb b/spec/invoice_spec.rb
new file mode 100644
--- /dev/null
+++ b/spec/invoice_spec.rb
@@ -0,0 +1,2 @@
+describe Invoice do
+end
\ No newline at end of file
diff --git a/logo.png b/logo.png
Binary files a/logo.png and b/logo.png differ
`

// a unified diff's files: renamed, new, binary; hunk lines numbered by the
// old code on removed lines, the new's on others.
func TestParseDiff(t *testing.T) {
	d := parseDiff(sampleDiff)
	if len(d.files) != 4 || d.left != 0 {
		t.Fatalf("files: %+v", d.files)
	}
	inv, ren, spec, logo := d.files[0], d.files[1], d.files[2], d.files[3]
	if inv.path != "app/models/invoice.rb" || inv.add != 2 || inv.del != 1 || len(inv.hunks) != 1 || inv.hunks[0].in != "class Invoice" {
		t.Errorf("invoice.rb: %+v", inv)
	}
	want := []ui.DiffLine{{Sign: ' ', Num: 10, Text: "  def total", Mark: false, Show: 0, Local: false}, {Sign: '-', Num: 11, Text: "    lines.sum(&:amount)", Mark: false, Show: 0, Local: false},
		{Sign: '+', Num: 11, Text: "    amount = lines.sum(&:amount)", Mark: false, Show: 0, Local: false}, {Sign: '+', Num: 12, Text: "    [amount, 0].max", Mark: false, Show: 0, Local: false}, {Sign: ' ', Num: 13, Text: "  end", Mark: false, Show: 0, Local: false}}
	if fmt.Sprint(inv.hunks[0].lines) != fmt.Sprint(want) {
		t.Errorf("lines:\n%v\nwant\n%v", inv.hunks[0].lines, want)
	}
	if ren.path != "new_name.rb" || ren.from != "old_name.rb" || len(ren.hunks) != 0 {
		t.Errorf("renamed: %+v", ren)
	}
	if spec.note != "new" || spec.add != 2 || len(spec.hunks[0].lines) != 2 { // no "\ No newline" line
		t.Errorf("new: %+v", spec)
	}
	if logo.note != "binary" {
		t.Errorf("binary: %+v", logo)
	}

	// Past the caps: the files left out counted, a file cut still counted
	// whole
	var big strings.Builder
	for i := range diffMaxFiles + 3 {
		fmt.Fprintf(&big, "diff --git a/f%d b/f%d\n@@ -1,1 +1,1 @@\n-a\n+b\n", i, i)
	}
	if d := parseDiff(big.String()); len(d.files) != diffMaxFiles || d.left != 3 {
		t.Errorf("files: %d shown, %d left", len(d.files), d.left)
	}
	big.Reset()
	big.WriteString("diff --git a/f b/f\n@@ -1,1 +1,9000 @@\n")
	for range diffMaxLines + 10 {
		big.WriteString("+x\n")
	}
	if d := parseDiff(big.String()); d.files[0].add != diffMaxLines+10 || !diffCapped(d) ||
		!strings.Contains(plainText(diffTab(d, nil, 80, time.Time{}, time.Time{})), "too long to show here") {
		t.Errorf("lines cut: %d told, capped %v", d.files[0].add, diffCapped(d))
	}
}

func TestDiffTabPR(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_pr_diff"] = sampleDiff
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabActivity)
	if s.last(s.diffs) != "github_pr_diff acme/api 4127" || m.shownTab() == tabDiff {
		t.Fatalf("not fetched before its tab's shown: %q", s.diffs)
	}
	showTab(m, tabDiff)
	view := screen(m)
	wantIn(t, view, "Code │ "+ui.PickDigits[3].Glyph, "app/models/invoice.rb", "│ +2 −1 │", "⋯ class Invoice", "[amount, 0].max",
		"old_name.rb → new_name.rb", "spec/invoice_spec.rb", "│ new · +2 −0 │", "logo.png", "│ binary · +0 −0 │")
	// A card a file; a rule over each hunk, none for the renamed and binary
	// files.
	tab := plainText(diffTab(parseDiff(sampleDiff), nil, 80, time.Time{}, time.Time{}))
	if strings.Count(tab, "╭") != 4 || strings.Count(tab, "╰") != 4 || strings.Count(tab, "├") != 2 ||
		strings.Index(tab, "├") > strings.Index(tab, "⋯ class Invoice") {
		t.Errorf("not a card a file, a rule a hunk:\n%s", tab)
	}
	// Fresh: not fetched again; its row changed: at once
	n := len(s.diffs)
	drain(m, m.fetchDetails())
	if len(s.diffs) != n {
		t.Error("fetched again, fresh")
	}
	m.diffs[diffKey(m.selected())].stale()
	drain(m, m.fetchDetails())
	if len(s.diffs) == n {
		t.Error("not fetched again, stale")
	}
	// Failing: the error shows, unless an earlier fetch is kept.
	s.replies["github_pr_diff"] = "!HTTP 502"
	m.diffs[diffKey(m.selected())].stale()
	drain(m, m.fetchDetails())
	if v := screen(m); !strings.Contains(v, "invoice.rb") {
		t.Errorf("what was fetched lost:\n%s", v)
	}
	delete(m.diffs, diffKey(m.selected()))
	drain(m, m.fetchDetails())
	if v := screen(m); !strings.Contains(v, "Could not fetch it from GitHub: HTTP 502") {
		t.Errorf("not why:\n%s", v)
	}
}

// No pull request: its branch against its base, and what's uncommitted
func TestDiffTabWork(t *testing.T) {
	m, s := demoModel(t)
	s.replies["work_code"] = codeReply(sampleDiff, "")
	pick(t, m, "web")
	r := m.selected()
	r.Session, r.Dir = "", t.TempDir()
	if !workDiff(r) {
		t.Fatal("no diff to show")
	}
	drain(m, m.fetchDetails())
	if s.lastOf("work_code") != "work_code "+r.Dir+"   " {
		t.Fatalf("called %q", s.called)
	}
	if v := screen(m); strings.Contains(v, "No pull request") || !strings.Contains(v, "Code │ "+ui.PickDigits[3].Glyph) ||
		!strings.Contains(v, "app/models/invoice.rb") || strings.Contains(v, "Checks") {
		t.Fatalf("its Code tab:\n%s", v)
	}
	r.Session = "1"
	showTab(m, tabAgent)
	if m.shownTab() != tabAgent {
		t.Fatalf("tab %d, want its Agent tab", m.shownTab())
	}
	press(m, "ctrl+tab")
	if m.shownTab() != tabDiff {
		t.Fatalf("ctrl+tab: tab %d, want Code", m.shownTab())
	}
	press(m, "ctrl+tab")
	if m.shownTab() != tabAgent {
		t.Fatalf("ctrl+tab again: tab %d, want Agent", m.shownTab())
	}
	r.Session, r.Dir = "", ""
	if workDiff(r) || !shown(m, "No pull request") {
		t.Error("a diff with nothing checked out")
	}
}

// Code background only on added and removed lines. A long path is cut from
// the left
func TestDiffTabCards(t *testing.T) {
	d := parseDiff(sampleDiff)
	tab := plainText(diffTab(d, nil, 80, time.Time{}, time.Time{}))
	if !strings.Contains(tab, "10 │   def total") || !strings.Contains(tab, "12 │ +   [amount, 0].max") {
		t.Errorf("no rule between numbers and code:\n%s", tab)
	}
	if strings.Contains(plainText(ui.DiffBlock(d.files[0].hunks[0].lines, "x.rb", 80, theme.Plain())), "│") {
		t.Error("a rule in a thread's code too")
	}
	if back := ui.SGR(theme.CodeBack); back != "" {
		context := ui.DiffLines(d.files[0].hunks[0].lines[:1], "x.rb", 80, theme.Plain(), true, nil)[0]
		if strings.Contains(context, back) {
			t.Errorf("code's background on an unchanged line: %q", context)
		}
	}
	d.files[0].path = strings.Repeat("deep/", 30) + "invoice.rb"
	card := strings.Split(plainText(diffTab(d, nil, 60, time.Time{}, time.Time{})), "\n")
	if title := card[1]; !strings.Contains(title, "…") || !strings.HasSuffix(title, "/invoice.rb │ +2 −1 │") {
		t.Errorf("not cut from the left, its counts not in a cell at its end: %q", title)
	}
	at := len([]rune(card[1][:strings.LastIndex(card[1], "│ +2")])) // by cell: its lines' box drawing is multibyte
	if top, rule := []rune(card[0]), []rune(card[2]); at >= len(top) || at >= len(rule) || top[at] != '┬' || rule[at] != '┴' {
		t.Errorf("its cell's edge not joined:\n%s", strings.Join(card[:3], "\n"))
	}
}

// Under the last line it's on (LEFT: the old code's numbers). Outdated, or
// on lines not shown: on the Activity tab alone
func TestDiffTabThreads(t *testing.T) {
	now := time.Now()
	threads := []pullrequest.Thread{
		{Path: "app/models/invoice.rb", Line: 12, Start: 11, Side: "RIGHT", Author: "bob", Body: "Clamp it in the model?", At: now,
			Replies: 1, Comments: []pullrequest.Comment{{Author: "me", Body: "Done", At: now}}},
		{Path: "app/models/invoice.rb", Line: 13, Side: "RIGHT", Author: "carol", Body: "ok", Resolved: true, Replies: 2},
		{Path: "app/models/invoice.rb", Line: 11, Side: "LEFT", Author: "dave", Body: "Why not keep sum?", At: now},
		{Path: "app/models/invoice.rb", Line: 40, Side: "RIGHT", Author: "erin", Body: "Old remark", At: now, Outdated: true,
			Hunk: []string{"@@ -40,1 +40,1 @@", "-a", "+b"}, HunkOld: 40, HunkNew: 40},
		{Path: "elsewhere.rb", Line: 1, Side: "RIGHT", Author: "fred", Body: "Not in this diff", At: now},
	}
	tab := plainText(diffTab(parseDiff(sampleDiff), threads, 90, now, time.Time{}))
	rows := strings.Split(tab, "\n")
	findFrom := func(from int, s string) int {
		for i := from; i < len(rows); i++ {
			if strings.Contains(rows[i], s) {
				return i
			}
		}
		t.Fatalf("no %q in:\n%s", s, tab)
		return -1
	}
	find := func(s string) int { return findFrom(0, s) }
	removed, line12 := find("11 │ -"), find("12 │ +")
	open, said, reply := findFrom(line12, glyphs.GitHub+" open"), find("Clamp it in the model?"), find("Done")
	closed := findFrom(reply, "▎ ╰─")
	if !(line12 < open && open < said && said < reply && reply < closed) || !strings.Contains(rows[open], "▎ │ "+glyphs.GitHub) ||
		!strings.HasSuffix(strings.TrimRight(rows[open-1], " │"), "╮") || !strings.Contains(rows[open+1], "▎ ├─") || !strings.Contains(rows[reply-2], "▎ │ "+glyphs.Reply+" me") ||
		!strings.Contains(rows[reply-3], "▎ ├─") || !strings.Contains(rows[reply-1], "▎ ├─") || !strings.Contains(rows[said], "▎ │ Clamp") ||
		!strings.HasSuffix(strings.TrimRight(rows[closed], " │"), "╯") {
		t.Errorf("bob's thread not under line 12, a bar along it, a card beside it (its state atop, ruled off, replies' authors ruled off):\n%s", tab)
	}
	if !strings.Contains(rows[line12], "▎ 12") || !strings.Contains(rows[find("11 │ +")], "▎ 11") || strings.Contains(rows[find("10 │")], "▎") ||
		strings.Contains(tab, "▌") {
		t.Errorf("not its lines alone marked (11, 12 new), as its bar:\n%s", tab)
	}
	// A line two threads are on takes the most pressing one's color: open, a
	// draft, resolved.
	open1, draft, done := thread{}, thread{Thread: pullrequest.Thread{Draft: true}}, thread{Thread: pullrequest.Thread{Resolved: true}}
	if !(threadRank(open1) > threadRank(draft) && threadRank(draft) > threadRank(done)) ||
		threadBar(open1).GetForeground() != theme.Cyan.GetForeground() || threadBar(done).GetForeground() != theme.Dim.GetForeground() || threadBar(draft).GetForeground() != theme.Cyan.GetForeground() {
		t.Error("not open first, then drafts, then resolved")
	}
	if !strings.Contains(rows[open], glyphs.GitHub+" open · bob · 0m ago") {
		t.Errorf("its state not before its author: %q", rows[open])
	}
	if left := find("Why not keep sum?"); left != removed+4 {
		t.Errorf("dave's (LEFT) not under the removed line 11:\n%s", tab)
	}
	if r := find("resolved · carol · 3 comments"); r != find("13 │")+2 || !strings.Contains(rows[r-1], "▎ ╭─") || !strings.Contains(rows[r+1], "▎ ╰─") {
		t.Errorf("carol's resolved one not a card of a line under 13:\n%s", tab)
	}
	if strings.Contains(tab, "Not on these lines") || strings.Contains(tab, "Old remark") {
		t.Errorf("the outdated one shown:\n%s", tab)
	}
	if strings.Contains(tab, "Not in this diff") {
		t.Error("another file's thread shown")
	}
}

// Where the background shows added and removed lines (neovim's), no sign
// before them; without it, signs.
func TestDiffTabNoSigns(t *testing.T) {
	added, removed := ui.Codes.Added, ui.Codes.Removed
	defer func() { ui.Codes.Added, ui.Codes.Removed = added, removed }()
	colorsOn(t, termenv.TrueColor)
	ui.Codes.Added = lipgloss.NewStyle().Background(lipgloss.Color("#203020"))
	ui.Codes.Removed = lipgloss.NewStyle().Background(lipgloss.Color("#302020"))
	lines := parseDiff(sampleDiff).files[0].hunks[0].lines
	bare := plainText(ui.DiffLines(lines, "x.rb", 80, theme.Plain(), true, nil))
	if !strings.Contains(bare, "12 │   [amount, 0].max") || !strings.Contains(bare, "11 │   lines.sum") || strings.Contains(bare, "│ +") || strings.Contains(bare, "│ -") {
		t.Errorf("signs on their backgrounds:\n%s", bare)
	}
	// The background across the line, its number too; the rule on it takes
	// the line's color.
	rule := theme.Green.Render("│")
	for k, row := range ui.DiffLines(lines, "x.rb", 80, theme.Plain(), true, nil) {
		back := strings.Index(row, ui.SGR(ui.Codes.Added))
		switch {
		case lines[k].Sign == '+' && (back < 0 || back > strings.Index(row, "│") || !strings.Contains(row, rule)):
			t.Errorf("an added line's band not across, or its rule not green: %q", row)
		case lines[k].Sign == '-' && !strings.Contains(row, theme.Red.Render("│")):
			t.Errorf("a removed line's rule not red: %q", row)
		case lines[k].Sign == ' ' && (back >= 0 || !strings.Contains(row, theme.CardLine.Render("│"))):
			t.Errorf("an unchanged line's rule not the cards': %q", row)
		}
	}
	if block := plainText(ui.DiffBlock(lines, "x.rb", 80, theme.Plain())); !strings.Contains(block, "+ ") {
		t.Errorf("a thread's code lost its signs:\n%s", block)
	}
	ui.Codes.Added = lipgloss.NewStyle()
	if bare := plainText(ui.DiffLines(lines, "x.rb", 80, theme.Plain(), true, nil)); !strings.Contains(bare, "│ +") {
		t.Errorf("no background, no sign either:\n%s", bare)
	}
}

// After their own, once fetched
func TestDiffTabTicketWork(t *testing.T) {
	m, s := demoModel(t)
	s.replies["work_code"] = codeReply(sampleDiff, "")
	pick(t, m, "web")
	r := m.selected()
	r.Number, r.Repo, r.Ticket = 0, "", &board.Ticket{ID: "X-1", Title: r.Title}
	r.Session, r.Dir = "1", t.TempDir()
	if m.codeShown(r) {
		t.Fatal("a Code tab before its diff")
	}
	showTab(m, tabAgent)
	drain(m, m.fetchDetails())
	if !slices.ContainsFunc(s.called, func(c string) bool { return strings.HasPrefix(c, "work_code "+r.Dir) }) {
		t.Fatalf("called %q", s.called)
	}
	for _, want := range []int{tabMain, tabActivity, tabDiff, tabAgent} {
		press(m, "ctrl+tab")
		if m.shownTab() != want {
			t.Fatalf("ctrl+tab: tab %d, want %d", m.shownTab(), want)
		}
	}
	showTab(m, tabDiff)
	if v := screen(m); !strings.Contains(v, "Ticket") || !strings.Contains(v, "Code │ "+ui.PickDigits[3].Glyph) ||
		!strings.Contains(v, "app/models/invoice.rb") {
		t.Fatalf("its Code tab:\n%s", v)
	}
	// Nothing changed: no Code tab; the Agent tab shown instead.
	s.replies["work_code"] = codeReply("", "")
	m.diffs[diffKey(r)].stale()
	drain(m, m.fetchDetails())
	if m.codeShown(r) || m.shownTab() != tabAgent || shown(m, "Code") {
		t.Errorf("a Code tab with nothing in it: tab %d", m.shownTab())
	}
	r.Dir = ""
	if workDiff(r) || m.codeShown(r) {
		t.Error("a diff with nothing checked out")
	}
}

// a Code tab chosen (deck --detail code) before its diff is fetched lands on
// the Code tab once there.
func TestDiffTabChosenEarly(t *testing.T) {
	m, s := demoModel(t)
	s.replies["work_code"] = codeReply(sampleDiff, "")
	pick(t, m, "web")
	r := m.selected()
	r.Number, r.Repo, r.Ticket = 0, "", &board.Ticket{ID: "X-1", Title: r.Title}
	r.Session, r.Dir = "1", t.TempDir()
	m.tab, m.tabRow = tabDiff, r.Key
	if m.shownTab() != m.landTab(r) || m.tab != tabDiff {
		t.Fatalf("before its diff: tab %d (chosen %d)", m.shownTab(), m.tab)
	}
	drain(m, m.fetchDetails())
	if m.shownTab() != tabDiff {
		t.Errorf("its diff fetched: tab %d", m.shownTab())
	}
}

// A file too short for its head and a line is snapped past
func TestStickyFileHead(t *testing.T) {
	const width = 60
	full := diffTab(parseDiff(sampleDiff), nil, width, time.Time{}, time.Time{})
	plain := make([]string, len(full))
	for i, l := range full {
		plain[i] = ansi.Strip(l)
	}
	head := func(top int) string {
		return strings.TrimSpace(strings.Trim(plain[top+1], "│"))
	}
	pinnedOnce, snappedOnce := false, false
	for _, n := range []int{6, 8, 10} {
		for start := 1; start+n <= len(full); start++ {
			for _, down := range []bool{true, false} {
				at := ui.SnapSticky(full, start, n, down)
				if at+n > len(full) {
					continue
				}
				if again := ui.SnapSticky(full, at, n, down); again != at {
					t.Errorf("n %d start %d down %v: snapped to %d, then %d", n, start, down, at, again)
				}
				if at != start {
					snappedOnce = true
					switch {
					case down && !strings.HasPrefix(plain[at], "╭"):
						t.Errorf("n %d start %d: snapped down to %d, not a file's top: %q", n, start, at, plain[at])
					case at > start == !down:
						t.Errorf("n %d start %d down %v: snapped the other way, to %d", n, start, down, at)
					}
				}
				end := at + n
				lines := stickyHead(full, at, ui.Torn(full[at:end], at, len(full)-end, width), width)
				top, bottom, inside := ui.StickyCard(full, at)
				content := false
				for i, l := range lines {
					if a := at + i; inside && a > top+1 && a < bottom && l == full[a] {
						content = true
					}
				}
				pinned := inside && strings.Contains(ansi.Strip(lines[1]), head(top))
				switch {
				case inside && !pinned:
					t.Errorf("n %d at %d: inside %q, not pinned:\n%s", n, at, head(top), plainText(lines))
				case pinned && !content:
					t.Errorf("n %d at %d: %q pinned over nothing of it", n, at, head(top))
				case pinned && (!strings.Contains(ansi.Strip(lines[0]), "↑") || !strings.HasPrefix(ansi.Strip(lines[2]), "├")):
					t.Errorf("n %d at %d: not its card's top, what's hidden on its border:\n%s", n, at, plainText(lines))
				}
				pinnedOnce = pinnedOnce || pinned
			}
		}
	}
	if !pinnedOnce || !snappedOnce {
		t.Errorf("not both seen: pinned %v, snapped %v", pinnedOnce, snappedOnce)
	}
}

// Every window starts on a file's top, its own or pinned, never on what's
// left of one
func TestStickySnapsInPane(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_pr_diff"] = sampleDiff
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiff)
	m.height = 14
	var seen []string
	for range 40 {
		lines := strings.Split(ansi.Strip(m.viewDetail(80)), "\n")
		first := strings.TrimSpace(lines[4])
		if !strings.HasPrefix(first, "╭") {
			t.Fatalf("scroll %d: not a file's top first:\n%s", m.scroll, strings.Join(lines, "\n"))
		}
		name := strings.Join(strings.Fields(strings.Trim(strings.TrimSpace(lines[5]), "│")), " ")
		// Its counts' cell joined to its borders: ┬, unless the top's label
		// is where it'd go.
		head, top, rule := []rune(lines[5]), []rune(lines[4]), []rune(lines[6])
		var bars []int
		for i, r := range head {
			if r == '│' {
				bars = append(bars, i)
			}
		}
		if under := strings.TrimSpace(lines[6]); len(bars) == 3 && (strings.HasPrefix(under, "├") || strings.HasPrefix(under, "╰")) {
			at := bars[1]
			if rule[at] != '┴' || top[at] != '┬' && top[at] != ' ' && !strings.ContainsRune("0123456789lines↑", top[at]) {
				t.Errorf("scroll %d: its cell's edge not joined:\n%s", m.scroll, strings.Join(lines[4:7], "\n"))
			}
		}
		if len(seen) == 0 || seen[len(seen)-1] != name {
			seen = append(seen, name)
		}
		m.scroll++
	}
	want := []string{"app/models/invoice.rb │ +2 −1", "old_name.rb → new_name.rb │ +0 −0", "spec/invoice_spec.rb │ new · +2 −0"}
	if len(seen) < len(want) || strings.Join(seen[:len(want)], "|") != strings.Join(want, "|") {
		t.Errorf("files at the top, in turn: %q", seen)
	}
}

// One with the card it heads: what's hidden above told on its top border
func TestStickyFileHeadInPane(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_pr_diff"] = sampleDiff
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiff)
	m.height = 14
	m.scroll = 2
	lines := strings.Split(ansi.Strip(m.viewDetail(64)), "\n")
	at := -1
	for i, l := range lines {
		if strings.Contains(l, "app/models/invoice.rb") {
			at = i
		}
	}
	if at < 1 || !strings.Contains(lines[at-1], "↑") || !strings.HasPrefix(strings.TrimSpace(lines[at-1]), "╭") ||
		!strings.HasPrefix(strings.TrimSpace(lines[at+1]), "├") || strings.Contains(lines[at+2], "↑") {
		t.Errorf("not its card's top, what's hidden on its border:\n%s", strings.Join(lines, "\n"))
	}
}

// GitHub's until its diff is fetched (or cut short, or empty), then a cell
// each for code, specs and noise
func TestDiffSize(t *testing.T) {
	m, _ := demoModel(t)
	m.specs = []string{"spec/**"}
	r := m.visible[pickKey(t, m, "pr:acme/api#4127")]
	m.noise = map[string][]string{r.Repo: {"*.de.yml"}}
	r.Add, r.Del = 12, 3
	delete(m.diffs, diffKey(r))
	showTab(m, tabMain)
	head := headOf(t, screen(m), "#4127")
	if !strings.HasSuffix(strings.TrimRight(head[1], " "), "│ +12 −3 │") || strings.Count(head[0], "┬") != 2 || strings.Count(head[2], "┴") != 2 {
		t.Errorf("a pull request's, not in its cell:\n%s", strings.Join(head, "\n"))
	}
	cells := func(r *board.Row) string { return ansi.Strip(strings.Join(m.diffSize(r), " | ")) }
	size := func(files ...diffFile) string {
		m.diffs[diffKey(r)] = &rowDiff{files: files, fetched: fetched{at: m.now}}
		return cells(r)
	}
	code := diffFile{path: "app/models/invoice.rb", add: 8, del: 2}
	spec := diffFile{path: "spec/invoice_spec.rb", add: 4, del: 1}
	noise := diffFile{path: "config/locales/invoices.de.yml", add: 30}
	for _, c := range []struct {
		files []diffFile
		want  string
	}{
		{[]diffFile{code, spec, noise}, "+8 −2 | " + gSpecMode + " +4 −1 | " + gNoiseHidden + " +30 −0"},
		{[]diffFile{code, noise}, "+8 −2 | " + gNoiseHidden + " +30 −0"},
		{[]diffFile{code}, "+8 −2"},
		{[]diffFile{spec}, gSpecMode + " +4 −1"},
		{nil, "+12 −3"}, // empty: GitHub's
	} {
		if got := size(c.files...); got != c.want {
			t.Errorf("%v: %q, want %q", c.files, got, c.want)
		}
	}
	size(code, spec)
	head = headOf(t, screen(m), "#4127")
	if !strings.HasSuffix(strings.TrimRight(head[1], " "), "│ +8 −2 │ "+gSpecMode+" +4 −1 │") || strings.Count(head[0], "┬") != 3 || strings.Count(head[2], "┴") != 3 {
		t.Errorf("not a cell each:\n%s", strings.Join(head, "\n"))
	}
	m.diffs[diffKey(r)].left = 3 // cut short: GitHub's
	if got := cells(r); got != "+12 −3" {
		t.Errorf("cut short: %q, want GitHub's", got)
	}
	w := &board.Row{Key: "work:api-9", Dir: t.TempDir(), Title: "Try a fix"}
	if got := cells(w); got != "" {
		t.Errorf("local work, its diff not fetched: %q", got)
	}
	m.diffs[diffKey(w)] = &rowDiff{files: []diffFile{{path: "a.rb", add: 4, del: 1}, {path: "b.rb", add: 2}, spec}, fetched: fetched{at: m.now}}
	if got := cells(w); got != "+6 −1 | "+gSpecMode+" +4 −1" {
		t.Errorf("local work: %q, want its files' sums", got)
	}
	if got := cells(&board.Row{Key: "linear:T-1", Ticket: &board.Ticket{ID: "T-1"}}); got != "" {
		t.Errorf("a ticket: %q", got)
	}
}

// Dimmed while the Code tab doesn't show their files. Local work's: all
// shown
func TestDiffSizeShown(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	m, _ := demoModel(t)
	m.specs = []string{"spec/**"}
	r := m.visible[pickKey(t, m, "pr:acme/api#4127")]
	m.noise = map[string][]string{r.Repo: {"*.de.yml"}}
	m.noiseHidden.file = filepath.Join(t.TempDir(), "noise-hidden")
	if m.diffs == nil {
		m.diffs = map[string]*rowDiff{}
	}
	m.diffs[diffKey(r)] = &rowDiff{files: []diffFile{
		{path: "app/models/invoice.rb", add: 8, del: 2},
		{path: "spec/invoice_spec.rb", add: 4, del: 1},
		{path: "config/locales/invoices.de.yml", add: 30},
	}, fetched: fetched{at: m.now}}
	shown := func(glyph, n string) string {
		g, c, _ := strings.Cut(n, " ")
		return theme.Dim.Render(glyph+" ") + theme.Green.Render(g) + " " + theme.Red.Render(c)
	}
	hidden := func(glyph, n string) string { return theme.Dim.Render(glyph + " " + n) }
	check := func(name string, specs, noise string) {
		t.Helper()
		got := m.diffSize(r)
		if len(got) != 3 || got[1] != specs || got[2] != noise {
			t.Errorf("%s: %q", name, got)
		}
	}
	check("at first", hidden(gSpecMode, "+4 −1"), shown(gNoiseHidden, "+30 −0"))
	m.noiseHidden.toggle(detailKey(r), m.now)
	check("noise hidden", hidden(gSpecMode, "+4 −1"), hidden(gNoiseHidden, "+30 −0"))
	m.noiseHidden.toggle(detailKey(r), m.now)
	m.detailFull = true
	check("full screen", shown(gSpecMode, "+4 −1"), shown(gNoiseHidden, "+30 −0"))
	m.detailFull = false

	w := &board.Row{Key: "work:api-9", Dir: t.TempDir(), Title: "Try a fix"}
	m.diffs[diffKey(w)] = &rowDiff{files: []diffFile{{path: "a.rb", add: 2}, {path: "spec/a_spec.rb", add: 4, del: 1}}, fetched: fetched{at: m.now}}
	if got := m.diffSize(w); len(got) != 2 || got[1] != shown(gSpecMode, "+4 −1") {
		t.Errorf("local work: %q", got)
	}
}

// Beside the title when it fits a line, else under it. My note goes under
// them
func TestDiffSizeBelow(t *testing.T) {
	sizes := []string{"+170 −44", gSpecMode + " +419 −0", gNoiseHidden + " +0 −2"}
	head := func(title, note string) []string {
		return strings.Split(plainText(paneHeadBadge(gAudit, "#1", title, "me", note, sizes, 60)), "\n")
	}
	if got := head("Short", ""); len(got) != 2 || !strings.HasSuffix(got[1], "│ +170 −44 │ "+gSpecMode+" +419 −0 │ "+gNoiseHidden+" +0 −2 │") {
		t.Errorf("short: not beside its title:\n%s", strings.Join(got, "\n"))
	}
	got := head("Sync Teledec tax return statuses on All Declarations", "check it")
	want := []string{"╭───┬────", "│ " + gAudit + " │ #1 Sync Teledec tax return statuses on All", "│   │ Declarations (me)", "├───┼────", "│   │      ", "├───┼────", "│ " + gAnnotation + " │ check it"}
	if len(got) != len(want) {
		t.Fatalf("long: %d lines, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
	}
	for i, l := range got {
		if !strings.HasPrefix(l, want[i]) {
			t.Errorf("long, line %d: %q, want %q…", i, l, want[i])
		}
	}
	if !strings.HasSuffix(got[4], "│ +170 −44 │ "+gSpecMode+" +419 −0 │ "+gNoiseHidden+" +0 −2 │") || strings.Count(got[3], "┬") != 3 || strings.Count(got[5], "┴") != 3 {
		t.Errorf("long: its sizes not in their cells, joined:\n%s", strings.Join(got, "\n"))
	}
}
