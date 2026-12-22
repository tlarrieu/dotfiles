package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/settings"
)

// focusModel: the demo, its pull request's Code tab full screen on diff
func focusModel(t *testing.T, diff string) (*model, *stubs) {
	t.Helper()
	m, s := demoModel(t)
	m.width, m.height = 150, 40
	m.specs = settings.DefaultSpecs
	m.focusFiles.file = filepath.Join(t.TempDir(), "code-focus")
	s.replies["github_pr_diff"] = diff
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiff)
	press(m, "tab")
	_ = m.View()
	return m, s
}

// drawn: each key pressed, the pane drawn after it (as bubbletea does)
func drawn(m *model, ks ...string) {
	for _, k := range ks {
		press(m, k)
		_ = m.View()
	}
}

// shownFile: the file the pane shows (its card's head), as drawn
func shownFile(t *testing.T, m *model) string {
	t.Helper()
	v := ansi.Strip(m.View())
	if len(m.paneFiles) != 1 {
		t.Fatalf("not a file alone (%d):\n%s", len(m.paneFiles), v)
	}
	return m.paneFiles[0].path
}

// Full screen: a file at a time, the next one, its place told at the
// pane's bottom; ctrl+n ctrl+p from file to file (none further: as it was); kept
// by pull request, across runs
func TestFocusFiles(t *testing.T) {
	m, _ := focusModel(t, longDiff(3, 3))
	v := ansi.Strip(m.View())
	if shownFile(t, m) != "f1.rb" || strings.Contains(v, "f2 starts") || strings.Count(v, "1/3 │") != 1 ||
		paneFoot(v) != gNextFile+" f2.rb | 1/3" {
		t.Errorf("not f1 alone, its place, the next one at the bottom:\n%s", v)
	}
	press(m, "ctrl+p")
	if shownFile(t, m) != "f1.rb" {
		t.Error("before the first: moved")
	}
	drawn(m, "ctrl+n", "ctrl+n")
	if v := ansi.Strip(m.View()); shownFile(t, m) != "f3.rb" || paneFoot(v) != gNextFile+" The last file | 3/3" {
		t.Errorf("not on f3, the last:\n%s", v)
	}
	press(m, "ctrl+n")
	press(m, "ctrl+p")
	if shownFile(t, m) != "f2.rb" {
		t.Errorf("back: %s", shownFile(t, m))
	}
	if got := loadFocusMarks(m.focusFiles.file).get("pr:acme/api#4127"); got != "f2.rb" {
		t.Errorf("not kept: %q", got)
	}
	// Beside the list: all of them, as ever
	press(m, "tab")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "f1.rb") || !strings.Contains(v, "f3.rb") || strings.Contains(v, "│ 1/3 │") {
		t.Errorf("beside the list, not all of them:\n%s", v)
	}
}

// paneFoot: the card at the pane's bottom (over the key hints), its
// line, its cells' edges as " | ", trimmed
func paneFoot(view string) string {
	lines := strings.Split(strings.TrimRight(view, "\n"), "\n")
	if n := len(lines); n < 4 || !strings.Contains(lines[n-4], "╭") || !strings.Contains(lines[n-2], "╰") {
		return ""
	}
	line := strings.Trim(strings.TrimSpace(lines[len(lines)-3]), "│")
	return strings.Join(strings.Fields(strings.ReplaceAll(line, "│", "|")), " ")
}

// twoHunks: f1 with two hunks far apart (each its first line "f1 at N"),
// then f2 and f3, a hunk each
func twoHunks() string {
	var b strings.Builder
	b.WriteString("diff --git a/f1.rb b/f1.rb\n--- a/f1.rb\n+++ b/f1.rb\n")
	for _, at := range []int{1, 100} {
		fmt.Fprintf(&b, "@@ -%d,30 +%d,30 @@\n+f1 at %d\n", at, at, at)
		for i := 1; i < 30; i++ {
			fmt.Fprintf(&b, " line %d\n", at+i)
		}
	}
	b.WriteString("diff --git a/f2.rb b/f2.rb\n--- a/f2.rb\n+++ b/f2.rb\n@@ -1,1 +1,1 @@\n+f2 starts\n")
	b.WriteString("diff --git a/f3.bin b/f3.bin\nBinary files a/f3.bin and b/f3.bin differ\n")
	return b.String()
}

// þ ß: within the file only: past its last hunk, before its first,
// nothing (ctrl+n, ctrl+p go file to file)
func TestFocusHunksStay(t *testing.T) {
	m, _ := focusModel(t, twoHunks())
	press(m, "þ")
	if v := ansi.Strip(m.View()); shownFile(t, m) != "f1.rb" || !strings.Contains(v, gHunk+" 100 │ + f1 at 100") {
		t.Errorf("not its second hunk:\n%s", v)
	}
	press(m, "þ")
	if v := ansi.Strip(m.View()); shownFile(t, m) != "f1.rb" || !strings.Contains(v, gHunk+" 100 │ + f1 at 100") {
		t.Errorf("past its last: moved:\n%s", v)
	}
	press(m, "ß")
	if shownFile(t, m) != "f1.rb" || m.scroll != 0 {
		t.Errorf("not f1's first: %d", m.scroll)
	}
	press(m, "ß")
	if shownFile(t, m) != "f1.rb" || m.scroll != 0 {
		t.Errorf("before its first: moved (%s, %d)", shownFile(t, m), m.scroll)
	}
}

// atTopLine: whether the line with text is the first under the file's
// head pinned atop the window (its border, its name, its rule)
func atTopLine(view, text string) bool {
	lines := strings.Split(ansi.Strip(view), "\n")
	for i, l := range lines {
		if strings.Contains(l, text) && i >= 3 {
			return strings.Contains(lines[i-3], "╭") && strings.Contains(lines[i-2], ".rb") && strings.Contains(lines[i-1], "├")
		}
	}
	return false
}

// ctrl+k: from code to its spec, back; its specs, the code a spec tests,
// told on its head. Several: ctrl+n through them, as they follow it. None:
// said so
func TestFocusSpecs(t *testing.T) {
	d := specsDiff("app/controllers/returns_controller.rb", "spec/requests/returns_controller_spec.rb",
		"spec/controllers/returns_controller_spec.rb", "+lib/rate.rb", "lib/money.rb", "spec/models/invoice/total_spec.rb")
	var b strings.Builder
	for _, f := range d.files {
		fmt.Fprintf(&b, "diff --git a/%s b/%s\n", f.path, f.path)
		if f.note == "new" {
			b.WriteString("new file mode 100644\n")
		}
		fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n@@ -1,1 +1,2 @@\n x\n+y\n", f.path, f.path)
	}
	m, _ := focusModel(t, b.String())
	if v := ansi.Strip(m.View()); shownFile(t, m) != "app/controllers/returns_controller.rb" || !strings.Contains(v, "2 specs · +1 −0") {
		t.Errorf("its specs not told:\n%s", v)
	}
	press(m, "ctrl+k")
	if v := ansi.Strip(m.View()); shownFile(t, m) != "spec/requests/returns_controller_spec.rb" || !strings.Contains(v, "tests returns_controller.rb") {
		t.Errorf("not on its spec, told:\n%s", v)
	}
	press(m, "ctrl+n")
	if shownFile(t, m) != "spec/controllers/returns_controller_spec.rb" {
		t.Errorf("ctrl+n: not its other spec: %s", shownFile(t, m))
	}
	press(m, "ctrl+k")
	if shownFile(t, m) != "app/controllers/returns_controller.rb" {
		t.Errorf("not back to its code: %s", shownFile(t, m))
	}
	drawn(m, "ctrl+n", "ctrl+n", "ctrl+n")
	if v := ansi.Strip(m.View()); shownFile(t, m) != "lib/rate.rb" || !strings.Contains(v, "untested") {
		t.Errorf("not lib/rate.rb, untested:\n%s", v)
	}
	press(m, "ctrl+k")
	if shownFile(t, m) != "lib/rate.rb" || !strings.Contains(m.note, "No spec for rate.rb: untested") {
		t.Errorf("moved, or not told: %q", m.note)
	}
	press(m, "ctrl+n")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "no spec · ") {
		t.Errorf("code there before, its spec not told:\n%s", v)
	}
	press(m, "ctrl+k")
	if !strings.Contains(m.note, "No spec for money.rb in this pull request") {
		t.Errorf("not told: %q", m.note)
	}
	drawn(m, "ctrl+n", "ctrl+k")
	if shownFile(t, m) != "spec/models/invoice/total_spec.rb" || !strings.Contains(m.note, "tests code not in this pull request") {
		t.Errorf("a spec alone: %q", m.note)
	}
	// Beside the list: nothing
	drawn(m, "tab", "ctrl+k")
	if !strings.Contains(m.note, "full screen") {
		t.Errorf("not told: %q", m.note)
	}
}

// w: the file shown viewed, the next one shown, ctrl+n ctrl+p past it; none left,
// a card saying so, ctrl+p back to the last, w there no more
func TestFocusViewed(t *testing.T) {
	m, s := focusModel(t, longDiff(3, 3))
	press(m, "w")
	if v := ansi.Strip(m.View()); shownFile(t, m) != "f2.rb" || !strings.Contains(v, "2/3 · 1 viewed") || s.viewed[len(s.viewed)-1] != "github_mark_viewed PR_1 f1.rb on" {
		t.Errorf("not on to f2, told:\n%s\n%q", v, s.viewed)
	}
	press(m, "ctrl+p")
	if shownFile(t, m) != "f2.rb" {
		t.Error("ctrl+p: not past f1, viewed")
	}
	drawn(m, "ctrl+n", "w")
	if shownFile(t, m) != "f2.rb" {
		t.Errorf("f3 viewed: not back to f2, the one left: %s", shownFile(t, m))
	}
	press(m, "w")
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "All 3 files viewed") || m.focusAt != -1 {
		t.Fatalf("no card:\n%s", v)
	}
	press(m, "ctrl+p")
	if v := ansi.Strip(m.View()); shownFile(t, m) != "f3.rb" || !strings.Contains(v, gViewed+" 3/3") || !strings.Contains(v, "f3 starts") {
		t.Errorf("not back to the last, in full, marked:\n%s", v)
	}
	press(m, "w")
	if shownFile(t, m) != "f3.rb" || s.viewed[len(s.viewed)-1] != "github_mark_viewed PR_1 f3.rb off" {
		t.Errorf("no more viewed: %q", s.viewed)
	}
}

// Full screen from beside the list, scrolled: the file atop it, its hunk;
// back: the window on the file shown, its hunk in sight
func TestFocusSwitch(t *testing.T) {
	m, s := demoModel(t)
	m.width, m.height = 260, 40
	m.focusFiles.file = filepath.Join(t.TempDir(), "code-focus")
	s.replies["github_pr_diff"] = twoHunks()
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiff)
	_ = m.View()
	m.scroll = m.paneHunks[1] - hunkTop // (f1 at 100, atop)
	_ = m.View()
	press(m, "tab")
	if v := m.View(); shownFile(t, m) != "f1.rb" || !atTopLine(v, "f1 at 100") {
		t.Errorf("full screen: not f1 at 100:\n%s", ansi.Strip(v))
	}
	drawn(m, "ctrl+n") // (f2.rb)
	press(m, "tab")
	_ = m.View()
	if f := m.paneFiles[1]; f.path != "f2.rb" || f.top < m.scroll || f.bottom >= m.paneTo { // (near the end: the window at it)
		t.Errorf("beside the list: f2.rb not in sight (%d to %d): %+v", m.scroll, m.paneTo, m.paneFiles)
	}
	// From the top beside the list: the file kept
	m.scroll = 0
	_ = m.View()
	press(m, "tab")
	kept := m.focusFiles.get("pr:acme/api#4127")
	if shownFile(t, m) != kept {
		t.Errorf("not the one kept (%s): %s", kept, shownFile(t, m))
	}
}

// Full screen, the stops of the file shown alone; no comment mode there
func TestFocusComments(t *testing.T) {
	diff := "diff --git a/lib/a.rb b/lib/a.rb\n--- a/lib/a.rb\n+++ b/lib/a.rb\n@@ -1,1 +1,1 @@\n+a\n" +
		"diff --git a/app/models/money.rb b/app/models/money.rb\n--- a/app/models/money.rb\n+++ b/app/models/money.rb\n@@ -28,5 +28,5 @@\n"
	for i := 28; i <= 32; i++ {
		diff += fmt.Sprintf("+line %d\n", i)
	}
	m, _ := focusModel(t, diff)
	if len(m.paneStops) != 0 {
		t.Errorf("lib/a.rb: stops of another file: %d", len(m.paneStops))
	}
	press(m, "ctrl+n")
	v := ansi.Strip(m.View())
	if shownFile(t, m) != "app/models/money.rb" || len(m.paneStops) == 0 || !strings.Contains(v, "currency") {
		t.Fatalf("its thread not shown, no stops (%d):\n%s", len(m.paneStops), v)
	}
	for _, s := range m.paneStops {
		if s.from < 0 || s.from > m.paneFiles[0].bottom {
			t.Errorf("a stop out of its card: %+v", s)
		}
	}
	press(m, "enter")
	if m.talkOn() {
		t.Error("comment mode on the Code tab (line mode's there, see lines.go)")
	}
}

// ctrl+t: any file picked, shown; noise hidden among them, shown again
func TestFocusPicker(t *testing.T) {
	m, _ := focusModel(t, longDiff(3, 3)+"diff --git a/logo.png b/logo.png\nBinary files a/logo.png and b/logo.png differ\n")
	r := m.selected()
	m.noise = map[string][]string{r.Repo: {"*.png"}}
	m.noiseHidden.file = filepath.Join(t.TempDir(), "noise-hidden")
	m.noiseHidden.toggle(detailKey(r), m.now)
	m.gen++
	_ = m.View()
	press(m, "ctrl+t")
	if m.picker == nil || len(m.picker.items) != 4 || !strings.Contains(m.picker.items[3].glyph, "(noise)") {
		t.Fatalf("no picker of all of them: %+v", m.picker)
	}
	typed(m, "f3")
	press(m, "enter")
	if shownFile(t, m) != "f3.rb" {
		t.Errorf("not f3: %s", shownFile(t, m))
	}
	press(m, "ctrl+t")
	typed(m, "logo")
	press(m, "enter")
	if shownFile(t, m) != "logo.png" || m.noiseHidden.on(detailKey(r)) {
		t.Errorf("hidden noise: not shown again (%s)", shownFile(t, m))
	}
	// Their paths alone: to read first, then viewed, then noise, each
	// marked so; on the file shown
	drawn(m, "ctrl+p", "w") // (f3 viewed: on to the next not viewed)
	press(m, "ctrl+t")
	var got []string
	for _, it := range m.picker.items {
		got = append(got, strings.TrimSpace(ansi.Strip(it.glyph)+it.label+" "+it.note))
	}
	rb, png := fileKinds[".rb"].glyph+" ", fileKinds[".png"].glyph+" "
	want := []string{rb + "f1.rb", rb + "f2.rb", rb + "(viewed) f3.rb", png + "(noise) logo.png"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("items %q, want %q", got, want)
	}
	if sel := m.picker.items[m.picker.sel].value; sel != shownFile(t, m) {
		t.Errorf("not on the file shown (%s): %s", shownFile(t, m), sel)
	}
}

// Local work, its Pending tab full screen: a file at a time too
func TestFocusPending(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	s.replies["work_diff"] = longDiff(2, 3)
	s.replies["work_pending"] = "# base pushed\n" + longDiff(2, 3)
	pick(t, m, "web")
	r := m.selected()
	r.Session, r.Dir = "1", t.TempDir()
	drain(m, m.fetchDetails())
	showTab(m, tabPending)
	press(m, "tab")
	if shownFile(t, m) != "f1.rb" {
		t.Fatalf("not f1: %s", shownFile(t, m))
	}
	press(m, "ctrl+n")
	if shownFile(t, m) != "f2.rb" {
		t.Errorf("not on to f2: %s", shownFile(t, m))
	}
}

// ctrl+k on local work, its Code tab, its Pending one: from code to its
// test and back, its files in their order still; none: said so
func TestFocusLocalSpecs(t *testing.T) {
	var b strings.Builder
	for _, p := range []string{"store/ledger.go", "store/rate.go", "store/ledger_test.go", "main_test.go"} {
		fmt.Fprintf(&b, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1,1 +1,2 @@\n x\n+y\n", p, p, p, p)
	}
	for _, tab := range []int{tabDiff, tabPending} {
		m, s := demoModel(t)
		m.specs = settings.DefaultSpecs
		m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
		s.replies["work_diff"] = b.String()
		s.replies["work_pending"] = "# base pushed\n" + b.String()
		pick(t, m, "web")
		r := m.selected()
		r.Session, r.Dir = "1", t.TempDir()
		drain(m, m.fetchDetails())
		showTab(m, tab)
		press(m, "tab")
		for _, step := range [][2]string{{"", "store/ledger.go"}, {"ctrl+k", "store/ledger_test.go"}, {"ctrl+k", "store/ledger.go"},
			{"ctrl+k", "store/ledger_test.go"}, {"ctrl+p", "store/rate.go"}} {
			if step[0] != "" {
				press(m, step[0])
			}
			if got := shownFile(t, m); got != step[1] {
				t.Fatalf("tab %d, %q: on %s, want %s", tab, step[0], got, step[1])
			}
		}
		press(m, "ctrl+k")
		if !strings.Contains(m.note, "No spec for rate.go in these changes") {
			t.Errorf("not told: %q", m.note)
		}
		drawn(m, "ctrl+n", "ctrl+n", "ctrl+k")
		if shownFile(t, m) != "main_test.go" || !strings.Contains(m.note, "tests code not in these changes") {
			t.Errorf("a test alone: %q", m.note)
		}
	}
}

// ctrl+t's rows: a hexagon (filled: the cursor's, on the file shown), its
// icon, its name, its directory; viewed ones last, told so (before its
// name)
func TestFocusPickerRows(t *testing.T) {
	var b strings.Builder
	for _, p := range []string{"app/models/invoice.rb", "README.md", "lib/rate.rb"} {
		fmt.Fprintf(&b, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1,1 +1,2 @@\n x\n+y\n", p, p, p, p)
	}
	m, _ := focusModel(t, b.String())
	drawn(m, "w")
	press(m, "ctrl+t")
	view := ansi.Strip(m.viewPicker(150))
	rb, md := fileKinds[".rb"].glyph, fileKinds[".md"].glyph
	for _, row := range []string{gHexagonOn + " " + md + " README.md\n", gHexagon + " " + rb + " rate.rb lib\n", gHexagon + " " + rb + " (viewed) invoice.rb app/models"} {
		if !strings.Contains(strings.ReplaceAll(view, " \n", "\n"), strings.TrimSuffix(row, "\n")) {
			t.Errorf("no %q:\n%s", row, view)
		}
	}
	if strings.Contains(view, "/ 3") {
		t.Errorf("a count, all of them in sight:\n%s", view)
	}
}

// ctrl+t beside the list: the window on the file picked, atop, the one
// atop to start on; off a diff (the Overview tab): on to Code, the picker
// open once it's drawn
func TestPickFileBeside(t *testing.T) {
	m, s := demoModel(t)
	m.width, m.height = 150, 40
	s.replies["github_pr_diff"] = longDiff(3, 3)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabMain)
	_ = m.View()
	press(m, "ctrl+t")
	if m.shownTab() != tabDiff {
		t.Fatalf("not on to Code: tab %d", m.shownTab())
	}
	drain(m, m.fetchDetails())
	_ = m.View()
	if m.picker == nil || len(m.picker.items) != 3 {
		t.Fatalf("no picker once drawn: %+v (%q)", m.picker, m.note)
	}
	typed(m, "f3")
	press(m, "enter")
	_ = m.View()
	if at := m.fileAtop(); at < 0 || m.paneFiles[at].path != "f3.rb" || m.full() {
		t.Fatalf("not on f3, beside the list (atop %d, full %v)", at, m.full())
	}
	press(m, "ctrl+t")
	if m.picker == nil || m.picker.items[m.picker.sel].value != "f3.rb" {
		t.Errorf("not on the file atop: %+v", m.picker)
	}
}

// A file picked beside the list, the last (the window at the end, another
// one atop): its first hunk marked, full screen on it
func TestPickFileFull(t *testing.T) {
	m, s := demoModel(t)
	m.width, m.height = 150, 40
	s.replies["github_pr_diff"] = longDiff(3, 3) + "diff --git a/z.rb b/z.rb\n--- a/z.rb\n+++ b/z.rb\n@@ -1 +1 @@\n-a\n+b\n"
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiff)
	_ = m.View()
	press(m, "ctrl+t")
	typed(m, "z.rb")
	press(m, "enter")
	_ = m.View()
	if f := m.paneFiles[len(m.paneFiles)-1]; f.path != "z.rb" || m.scroll >= f.top {
		t.Fatalf("z.rb atop: no test of a file at the bottom")
	}
	if m.hunkAt() < 0 {
		t.Fatal("no hunk marked")
	}
	press(m, "tab")
	if got := shownFile(t, m); got != "z.rb" {
		t.Errorf("full screen on %s, not z.rb", got)
	}
}

// Full screen, a file at a time: the bottom line's right block its
// filetype (as nvim's statusline), the row's kind once beside the list
func TestFocusFiletype(t *testing.T) {
	var b strings.Builder
	for _, p := range []string{"app/models/invoice.rb", "web/App.tsx"} {
		fmt.Fprintf(&b, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1,1 +1,2 @@\n x\n+y\n", p, p, p, p)
	}
	m, _ := focusModel(t, b.String())
	bottom := func() string { return strings.TrimSpace(ansi.Strip(m.viewBottom())) }
	if b := bottom(); !strings.HasSuffix(b, sepLeft+" "+fileKinds[".rb"].glyph+" ruby") {
		t.Errorf("invoice.rb: %q", b)
	}
	drawn(m, "ctrl+n")
	if b := bottom(); shownFile(t, m) != "web/App.tsx" || !strings.HasSuffix(b, sepLeft+" "+fileKinds[".tsx"].glyph+" typescriptreact") {
		t.Errorf("App.tsx (%s): %q", shownFile(t, m), b)
	}
	drawn(m, "tab")
	if b := bottom(); !strings.HasSuffix(b, sepLeft+" "+gGitHub+" github") {
		t.Errorf("beside the list: %q", b)
	}
}
