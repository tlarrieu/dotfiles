package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A file's last lines, however long they or the file are: as read whole
func TestLastLines(t *testing.T) {
	file := filepath.Join(t.TempDir(), "t.jsonl")
	for name, c := range map[string]struct{ lines, wide int }{
		"short": {3, 10}, "none": {0, 0}, "long": {5000, 300}, "wide": {60, 200_000}, "one wider than what's read first": {2, 2 * tailFirst},
	} {
		var b strings.Builder
		for i := range c.lines {
			fmt.Fprintf(&b, "{\"n\":%d,\"s\":%q}\n", i, strings.Repeat("x", c.wide))
		}
		for _, end := range []string{"", "{\"half"} {
			_ = os.WriteFile(file, []byte(b.String()+end), 0o600)
			want := min(c.lines, 50)
			if end != "" && c.lines >= 50 { // (one of the 50 the half line)
				want = 49
			}
			got := lastLines(file, 50)
			if len(got) != want {
				t.Errorf("%s, %q: %d lines, want %d", name, end, len(got), want)
				continue
			}
			for i, m := range got {
				if m["n"] != float64(c.lines-want+i) {
					t.Errorf("%s: line %d is %v", name, i, m["n"])
					break
				}
			}
		}
	}
	if lastLines(file+".none", 5) != nil {
		t.Error("no file")
	}
}

// A title set, then another, its line half written, the file rewritten
func TestTitleAsItGrows(t *testing.T) {
	file := filepath.Join(t.TempDir(), "t.jsonl")
	add := func(s string) {
		f, _ := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		_, _ = f.WriteString(s)
		f.Close()
	}
	want := func(s string) {
		t.Helper()
		if got := claudeTitle(file); got != s {
			t.Errorf("title %q, want %q", got, s)
		}
	}
	want("")
	add(`{"type":"ai-title","aiTitle":"First"}` + "\n" + `{"type":"user"}` + "\n")
	want("First")
	want("First")
	add(`{"type":"ai-title","aiTi`)
	want("First")
	add(`tle":"Second"}`)
	want("Second")
	add("\n" + `{"type":"custom-title","customTitle":"Mine"}` + "\n")
	want("Mine")
	add(`{"type":"custom-title","customTitle":null}` + "\n")
	want("Second")
	_ = os.WriteFile(file, []byte(`{"type":"ai-title","aiTitle":"Anew"}`+"\n"), 0o600)
	want("Anew")
}
