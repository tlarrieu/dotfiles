package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestMarkdown(t *testing.T) {
	body := "<!-- bot metadata -->\n## Why\nThis is **bold**, *it*, `my_var` and [a link](https://x.y).\n" +
		"snake_case_name stays\n\n> quoted **here**\n\n- one\n- [x] done\n  1. nested\n\n---\n" +
		"```ruby\nputs 1\n```\n```suggestion\nfoo\n```"
	got := markdown(body, 40, plain())
	plainText := ansi.Strip(strings.Join(got, "\n"))
	want := "Why\nThis is bold, it, my_var and a link.\nsnake_case_name stays\n\n▎ quoted here\n\n" +
		"• one\n☑ done\n  1. nested\n\n" + strings.Repeat("─", 40) + "\n│ puts 1\nSuggested change\n+ foo"
	if plainText != want {
		t.Errorf("got:\n%s\nwant:\n%s", plainText, want)
	}
	for _, l := range got {
		if w(l) > 40 {
			t.Errorf("wider than 40: %q", l)
		}
	}
}

// Wrapped: words kept whole, a list item's hanging indent, a word longer
// than a line cut; every line its own styles
func TestMarkdownWraps(t *testing.T) {
	got := markdown("- **alpha beta gamma** delta\n"+strings.Repeat("x", 25), 12, plain())
	var stripped []string
	for _, l := range got {
		stripped = append(stripped, ansi.Strip(l))
		if w(l) > 12 {
			t.Errorf("wider than 12: %q", l)
		}
		if strings.Count(l, "\x1b[") > 0 && !strings.HasSuffix(l, "m") {
			t.Errorf("a style runs past its line: %q", l)
		}
	}
	want := []string{"• alpha beta", "  gamma", "  delta", strings.Repeat("x", 12), strings.Repeat("x", 12), "x"}
	if strings.Join(stripped, "|") != strings.Join(want, "|") {
		t.Errorf("got %q, want %q", stripped, want)
	}
}

// Lines break at spaces only: what follows a span glued to it stays on its
// line; the space between two spans in neither's style
func TestMarkdownBreaksAtSpaces(t *testing.T) {
	got := markdown("aaaa **bbbb**, cc", 10, plain())
	if s := ansi.Strip(strings.Join(got, "|")); s != "aaaa bbbb,|cc" {
		t.Errorf("got %q", s)
	}
}

// A table: its columns aligned, a rule under its header, cut to fit
func TestMarkdownTable(t *testing.T) {
	body := "| Option | Cost |\n|---|:-:|\n| Wait on `ready` | a helper |\n| a \\| b | x |"
	got := ansi.Strip(strings.Join(markdown(body, 40, plain()), "\n"))
	want := "Option        │ Cost\n──────────────┼─────────\nWait on ready │ a helper\na | b         │ x"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	for _, l := range markdown(body, 14, plain()) {
		if w(l) > 14 {
			t.Errorf("wider than 14: %q", ansi.Strip(l))
		}
	}
}
