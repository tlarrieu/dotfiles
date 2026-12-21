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

// A diff fence (an agent's review quoting the diff): as a diff, signed by its
// lines' first character, the others (headers, hunks, an elision) unchanged
// lines; its file, its +++ header's
func TestMarkdownDiffFence(t *testing.T) {
	got := markdown("```diff\n+++ b/app/a.rb\n@@ -1,3 +1,3 @@\n   def x\n-    old\n+    new\n …\n\n```", 40, plain())
	want := "  +++ b/app/a.rb\n  @@ -1,3 +1,3 @@\n    def x\n-     old\n+     new\n  …"
	if plainText := ansi.Strip(strings.Join(got, "\n")); plainText != want {
		t.Errorf("got:\n%q\nwant:\n%q", plainText, want)
	}
	diff, file := fencedDiff([]string{"--- a/x.go", "+++ b/x.go", "-a", "+b", " c", "…", "", " "})
	if file != "x.go" {
		t.Errorf("file: %q", file)
	}
	var signs string
	for _, l := range diff {
		signs += string(l.sign)
	}
	if signs != "  -+  " || diff[2].text != "a" || diff[5].text != "…" {
		t.Errorf("signs %q, lines %+v", signs, diff)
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

// A link's text a hyperlink to it (on each line it wraps over), relative
// ones none; an image (Linear's editor node, JSON, too) its alt text, else
// image, linked
func TestMarkdownLinks(t *testing.T) {
	node := `{"type":"image","attrs":{"src":"https://uploads.linear.app/a/b?signature=x","alt":null}}`
	got := strings.Join(markdown("See [the long docs page](https://x.y/docs) and [here](/rel).\n\n"+node+"\n\n![chart](https://x.y/c.png)", 16, plain()), "\n")
	for _, want := range []string{"\x1b]8;;https://x.y/docs\x1b\\", "\x1b]8;;https://uploads.linear.app/a/b?signature=x\x1b\\",
		"\x1b]8;;https://x.y/c.png\x1b\\"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	if n := strings.Count(got, "\x1b]8;;https://x.y/docs\x1b\\"); n < 2 {
		t.Errorf("the link on %d lines, not on each it wraps over: %q", n, got)
	}
	if strings.Contains(got, "/rel") || strings.Contains(got, `"type"`) {
		t.Errorf("a relative link or the node shown: %q", got)
	}
	if text := ansi.Strip(got); text != "See the long\ndocs page and\nhere.\n\nimage\n\nchart" {
		t.Errorf("shown:\n%s", text)
	}
	for _, l := range strings.Split(got, "\n") {
		if w(l) > 16 {
			t.Errorf("wider than 16: %q", l)
		}
	}
}

// Mentions as Linear's MCP gives them, tags of their own: a user's as
// @name, an issue's as its label, linked
func TestMarkdownLinearMentions(t *testing.T) {
	body := `<user id="u-1" label="ada.lovell" />, a question for you (on <issue id="i-1" label="ABC-12" href="https://linear.app/acme/issue/ABC-12/a-title" />, <project id="p-1" label="Q&amp;A" />).`
	got := strings.Join(markdown(body, 80, plain()), "\n")
	if text := ansi.Strip(got); text != "@ada.lovell, a question for you (on ABC-12, Q&A)." {
		t.Errorf("shown: %q", text)
	}
	if !strings.Contains(got, "\x1b]8;;https://linear.app/acme/issue/ABC-12/a-title\x1b\\") {
		t.Errorf("the issue not linked: %q", got)
	}
}

// A table's cell broken by <br>s (GitHub's): its lines, in its column,
// the row's other cells on its first; rows over lines apart by a rule;
// its links still links
func TestTableBreaks(t *testing.T) {
	md := "| File | Reviewer |\n| --- | --- |\n| [a.rb](https://x.y/a)<br/>a_spec.rb | `@team-a` |\n| b.rb | `@team-b` |"
	got := markdown(md, 60, plain())
	want := []string{"File      │ Reviewer", "──────────┼─────────", "a.rb      │ @team-a", "a_spec.rb │", "──────────┼─────────", "b.rb      │ @team-b"}
	text := strings.Split(ansi.Strip(strings.Join(got, "\n")), "\n")
	if strings.Join(text, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(text, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(got[2], "\x1b]8;;https://x.y/a\x1b\\") {
		t.Errorf("its link: %q", got[2])
	}
}

// A shields.io badge: its label dimmed, its message in its color, a link
// (another next to it: a dot between them);
// both its links' forms; another image: its alt text, a link
func TestBadges(t *testing.T) {
	md := "![badge](https://img.shields.io/static/v1?color=green&label=bundle+size&message=120+MB+%28same+as+prod%29) " +
		"![b](https://img.shields.io/badge/new_JS--chunks-0.00_MiB-yellow.svg) ![x](https://x.y/a.png)"
	got := markdown(md, 200, plain())
	if text := ansi.Strip(strings.Join(got, "")); text != "bundle size 120 MB (same as prod) · new JS-chunks 0.00 MiB x" {
		t.Errorf("shown: %q", text)
	}
	if !strings.Contains(got[0], green.Bold(true).Render("120 MB (same as prod)")) || !strings.Contains(got[0], yellow.Bold(true).Render("0.00 MiB")) {
		t.Errorf("not in their colors: %q", got[0])
	}
	if strings.Count(got[0], "\x1b]8;;https://img.shields.io") != 4 {
		t.Errorf("not links: %q", got[0])
	}
	picsOn(t)
	if got := markdown("![badge](https://img.shields.io/badge/a-b-red)", 40, plain()); len(pics.wanted) != 0 || ansi.Strip(got[0]) != "a b" {
		t.Errorf("alone: %q, fetched %v", got, pics.wanted)
	}
}

// A callout (GitHub's alert): its kind's glyph and name over its text, its
// bar in its color, its text plain (a quote's: faint); not one: a quote
func TestCallout(t *testing.T) {
	got := markdown("> [!IMPORTANT]\n> Some reviewers may not be **assigned**.\n> Check them.", 60, plain())
	if text := ansi.Strip(strings.Join(got, "\n")); text != "▎ "+gImportant+"  Important\n▎ Some reviewers may not be assigned.\n▎ Check them." {
		t.Errorf("shown:\n%s", text)
	}
	if !strings.HasPrefix(got[0], magenta.Render("▎ ")) || strings.Contains(got[1], "\x1b[2m") {
		t.Errorf("not in its color, or faint: %q", got)
	}
	if got := markdown("> just a quote", 60, plain()); ansi.Strip(got[0]) != "▎ just a quote" {
		t.Errorf("a quote: %q", got)
	}
}

// A file Linear embeds (a PDF): a link to it, its name, its size, deck
// showing no JSON; one with no href: as is
func TestMarkdownLinearFile(t *testing.T) {
	file := `<linear-embed node-type="file">{"uploadState":"finished","href":"https://uploads.example.com/f?signature=x","name":"Receipt - 2025 [final].pdf","size":6256,"mimetype":"application/pdf","contentAttribution":{"userId":"u1"}}</linear-embed>`
	v := ansi.Strip(strings.Join(markdown("Attached:\n\n"+file+"\n\nAfter it.", 80, plain()), "\n"))
	if !strings.Contains(v, gPaperclip+" Receipt - 2025 (final).pdf · 6.3 kB") || strings.Contains(v, "uploadState") || !strings.Contains(v, "After it.") {
		t.Errorf("rendered:\n%s", v)
	}
	if lines := markdown(file, 80, plain()); !strings.Contains(strings.Join(lines, ""), "https://uploads.example.com/f?signature=x") {
		t.Errorf("no link: %q", lines)
	}
	if got := fileNode(`<linear-embed node-type="file">{"name":"x.pdf"}</linear-embed>`); !strings.Contains(got, "x.pdf\"}") {
		t.Errorf("no href: %q", got)
	}
	for n, want := range map[int64]string{999: "999 B", 6256: "6.3 kB", 1_234_567: "1.2 MB"} {
		if got := byteSize(n); got != want {
			t.Errorf("%d: %q", n, got)
		}
	}
}

// A bare URL, as GitHub autolinks it: a link (its trailing punctuation,
// an unmatched closing parenthesis left out), in a word: not
func TestMarkdownBareURL(t *testing.T) {
	for in, want := range map[string]string{
		"Fixes INV-31: https://linear.app/acme/issue/INV-31.": "https://linear.app/acme/issue/INV-31",
		"(see https://example.com/a_(b))":                     "https://example.com/a_(b)",
		"(see https://example.com/x)":                         "https://example.com/x",
		"go https://":                                         "",
		"nohttps://example.com":                               "",
	} {
		var links []string
		for _, sp := range mdInline(in, plain()) {
			if sp.url != "" {
				links = append(links, sp.url)
			}
		}
		if got := strings.Join(links, " "); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// A toggle, as Linear writes it (>>> its title … >>>): its title after
// ▾, its body under it indented, no quote's bars, nothing of its closing
// line; one in it closed first
func TestMarkdownToggle(t *testing.T) {
	got := strings.Join(markdown("Before\n\n>>> Notes for later\n\n* one\n* two\n\n>>> Inner\nhidden too\n>>>\n\n>>>\nAfter\n\n>>> Last\nend\n>>>", 60, plain()), "\n")
	got = ansi.Strip(got)
	want := "Before\n\n▾ Notes for later\n  • one\n  • two\n\n  ▾ Inner\n    hidden too\n\nAfter\n\n▾ Last\n  end"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
