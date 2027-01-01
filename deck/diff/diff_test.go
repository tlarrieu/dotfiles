package diff

import (
	"deck/ui"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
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
	d := Parse(sampleDiff)
	if len(d.Files) != 4 || d.Left != 0 {
		t.Fatalf("files: %+v", d.Files)
	}
	inv, ren, spec, logo := d.Files[0], d.Files[1], d.Files[2], d.Files[3]
	if inv.Path != "app/models/invoice.rb" || inv.Add != 2 || inv.Del != 1 || len(inv.Hunks) != 1 || inv.Hunks[0].In != "class Invoice" {
		t.Errorf("invoice.rb: %+v", inv)
	}
	want := []ui.DiffLine{{Sign: ' ', Num: 10, Text: "  def total", Mark: false, Show: 0, Local: false}, {Sign: '-', Num: 11, Text: "    lines.sum(&:amount)", Mark: false, Show: 0, Local: false},
		{Sign: '+', Num: 11, Text: "    amount = lines.sum(&:amount)", Mark: false, Show: 0, Local: false}, {Sign: '+', Num: 12, Text: "    [amount, 0].max", Mark: false, Show: 0, Local: false}, {Sign: ' ', Num: 13, Text: "  end", Mark: false, Show: 0, Local: false}}
	if fmt.Sprint(inv.Hunks[0].Lines) != fmt.Sprint(want) {
		t.Errorf("lines:\n%v\nwant\n%v", inv.Hunks[0].Lines, want)
	}
	if ren.Path != "new_name.rb" || ren.From != "old_name.rb" || len(ren.Hunks) != 0 {
		t.Errorf("renamed: %+v", ren)
	}
	if spec.Note != "new" || spec.Add != 2 || len(spec.Hunks[0].Lines) != 2 { // no "\ No newline" line
		t.Errorf("new: %+v", spec)
	}
	if logo.Note != "binary" {
		t.Errorf("binary: %+v", logo)
	}

	// Past the caps: the files left out counted, a file cut still counted
	// whole
	var big strings.Builder
	for i := range MaxFiles + 3 {
		fmt.Fprintf(&big, "diff --git a/f%d b/f%d\n@@ -1,1 +1,1 @@\n-a\n+b\n", i, i)
	}
	if d := Parse(big.String()); len(d.Files) != MaxFiles || d.Left != 3 {
		t.Errorf("files: %d shown, %d left", len(d.Files), d.Left)
	}
	big.Reset()
	big.WriteString("diff --git a/f b/f\n@@ -1,1 +1,9000 @@\n")
	for range MaxLines + 10 {
		big.WriteString("+x\n")
	}
	if d := Parse(big.String()); d.Files[0].Add != MaxLines+10 || !d.Capped() {
		t.Errorf("lines cut: %d told, capped %v", d.Files[0].Add, d.Capped())
	}
}

// A note: under its line, where Placed says; its side's alone when split;
// one on no line of it, not drawn
func TestDrawNotes(t *testing.T) {
	d := Parse(sampleDiff)
	note := func(side string, line int, text string) Note {
		return Note{Path: "app/models/invoice.rb", Side: side, Line: line, Draw: func(int) []string { return []string{text} }}
	}
	notes := []Note{note("RIGHT", 12, "on the new"), note("LEFT", 11, "on the old"), note("RIGHT", 99, "nowhere")}
	for _, width := range []int{100, SplitMinWidth + 4} {
		lines, placed, _ := d.Draw(notes, width, View{})
		if len(placed) != 2 {
			t.Fatalf("%d wide: placed %+v", width, placed)
		}
		for i, want := range []string{"on the old", "on the new"} {
			p := placed[i]
			l := lines[p.At]
			if got := strings.TrimSpace(ansi.Strip(ansi.Cut(l, p.Left, ui.Width(l)-p.Right))); got != want {
				t.Errorf("%d wide: %q at %+v, want %q", width, got, p, want)
			}
		}
	}
}
