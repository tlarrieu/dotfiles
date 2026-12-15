package main

import (
	"strings"
	"testing"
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
