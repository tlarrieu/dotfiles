package main

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"deck/source"
)

// A link anyone wrote (a comment's), clicked: never Lua awesome runs
// (focusPage), else its URL could close focusLua's strings and run code;
// the pages deck opens still focused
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

// Escapes in what others wrote (a pull request's title, a comment, a
// diff's lines), as they come in: dropped, none left to drive the terminal
// (an OSC 52 writing the clipboard, here)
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
	if len(diff.files) != 1 || len(diff.files[0].hunks) != 1 || len(diff.files[0].hunks[0].lines) != 2 {
		t.Fatalf("diff: %+v", diff.files)
	}
	for _, f := range diff.files {
		for _, h := range f.hunks {
			for _, l := range h.lines {
				if strings.ContainsAny(l.text, "\x1b\x07") {
					t.Errorf("diff line: %q", l.text)
				}
			}
		}
	}
}

// An image whose header claims more pixels than any screenshot (a few KB
// of PNG can say 20000×20000): not decoded, so never allocated; one of a
// sane size still is
func TestDecodePicBounded(t *testing.T) {
	encode := func(w, h int) []byte {
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	if img, _, err := decodePic(encode(40, 30)); err != nil || img.Bounds().Dx() != 40 {
		t.Fatalf("a small one: %v", err)
	}
	// A real header claiming 20000×20000, its data cut short: refused on
	// the header alone (decoding would allocate 400M pixels first)
	big := encode(1, 1)
	binary.BigEndian.PutUint32(big[16:], 20000) // (IHDR's width, then height)
	binary.BigEndian.PutUint32(big[20:], 20000)
	crc := crc32.NewIEEE()
	crc.Write(big[12:29])
	binary.BigEndian.PutUint32(big[29:], crc.Sum32())
	if c, _, err := image.DecodeConfig(bytes.NewReader(big)); err != nil || c.Width != 20000 {
		t.Fatalf("the header not as made: %v %+v", err, c)
	}
	if _, _, err := decodePic(big); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("decoded: %v", err)
	}
	if _, _, err := decodePic(encode(picMaxSide+1, 1)); err == nil {
		t.Error("a side too long, decoded")
	}
}
