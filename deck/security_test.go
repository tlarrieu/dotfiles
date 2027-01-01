package main

import (
	"strings"
	"testing"
	"time"

	"deck/source"
)

// A link clicked is never run as Lua: a URL could close focusLua's strings
// and run code.
func TestFocusLuaRefusesInjection(t *testing.T) {
	for _, url := range []string{
		"https://github.com/acme/api/pull/4127",
		"https://github.com/acme/api/pull/4127/files#diff-abc",
		"https://linear.app/acme/issue/INV-31/credit-notes-cant-take-a-total",
		"https://acme.sentry.io/issues/102/?project=4",
		"https://uploads.linear.app/a/b%20c",
	} {
		if lua, ok := focusLua(url); !ok || lua == "" {
			t.Errorf("%s: not focused", url)
		}
	}
	for _, url := range []string{
		"https://x.example/]==]..io.popen'touch${IFS}x'..[==[",
		"https://x.example/a]]b",
		"https://x.example/a'b",
		"https://x.example/a\"b",
		"https://x.example/a\\b",
		"https://x.example/a\nb",
		"https://x.example/a\x1bb",
		"https://github.com/acme/a]==]b/pull/1",
	} {
		if lua, ok := focusLua(url); ok || strings.Contains(lua, "io.popen") {
			t.Errorf("%q: put in awesome's Lua", url)
		}
	}
}

// Escapes in others' text are dropped as they come in, so none can drive the
// terminal (OSC 52 writes the clipboard).
func TestOthersEscapesDropped(t *testing.T) {
	const osc52 = "\x1b]52;c;cHduZWQ=\x07"
	recs := source.Parse([]byte("#repo\ttitle\nacme/api\tFix it" + osc52 + "\n"))
	if got := recs[0]["title"]; got != "Fix it]52;c;cHduZWQ=" {
		t.Errorf("title: %q", got)
	}
	d, err := parseDetails([]byte(`{"description":"see\u001b]52;c;cHduZWQ=\u0007 this","conversation":[{"author":"eve","body":"hi\u001b[2J"}]}`), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(d.Description, "\x1b\x07") || len(d.Comments) != 1 || strings.Contains(d.Comments[0].Body, "\x1b") {
		t.Errorf("details: %q, %+v", d.Description, d.Comments)
	}
	diff := parseDiff("diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-a\n+b" + osc52 + "\n")
	if len(diff.Files) != 1 || len(diff.Files[0].Hunks) != 1 || len(diff.Files[0].Hunks[0].Lines) != 2 {
		t.Fatalf("diff: %+v", diff.Files)
	}
	for _, f := range diff.Files {
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				if strings.ContainsAny(l.Text, "\x1b\x07") {
					t.Errorf("diff line: %q", l.Text)
				}
			}
		}
	}
}
