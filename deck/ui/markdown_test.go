package ui

import (
	"deck/glyphs"
	"deck/theme"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestMarkdown(t *testing.T) {
	body := "<!-- bot metadata -->\n## Why\nThis is **bold**, *it*, `my_var` and [a link](https://x.y).\n" +
		"snake_case_name stays\n\n> quoted **here**\n\n- one\n- [x] done\n  1. nested\n\n---\n" +
		"```ruby\nputs 1\n```\n```suggestion\nfoo\n```"
	got := Markdown(body, 40, theme.Plain())
	plainText := plainText(got)
	want := "Why\nThis is bold, it, my_var and a link.\nsnake_case_name stays\n\n▎ quoted here\n\n" +
		"• one\n☑ done\n  1. nested\n\n" + strings.Repeat("─", 40) + "\n│ puts 1\nSuggested change\n+ foo"
	if plainText != want {
		t.Errorf("got:\n%s\nwant:\n%s", plainText, want)
	}
	fitsWidth(t, got, 40)
}

// A diff fence is coloured by each line's first character; headers, hunks
// and elisions stay as they are.
func TestMarkdownDiffFence(t *testing.T) {
	got := Markdown("```diff\n+++ b/app/a.rb\n@@ -1,3 +1,3 @@\n   def x\n-    old\n+    new\n …\n\n```", 40, theme.Plain())
	want := "  +++ b/app/a.rb\n  @@ -1,3 +1,3 @@\n    def x\n-     old\n+     new\n  …"
	if plainText := plainText(got); plainText != want {
		t.Errorf("got:\n%q\nwant:\n%q", plainText, want)
	}
	diff, file := fencedDiff([]string{"--- a/x.go", "+++ b/x.go", "-a", "+b", " c", "…", "", " "})
	if file != "x.go" {
		t.Errorf("file: %q", file)
	}
	var signs string
	for _, l := range diff {
		signs += string(l.Sign)
	}
	if signs != "  -+  " || diff[2].Text != "a" || diff[5].Text != "…" {
		t.Errorf("signs %q, lines %+v", signs, diff)
	}
}

// Under a list's item: drawn there, its lines read without that indent
func TestMarkdownFenceInList(t *testing.T) {
	back := theme.CodeBack
	theme.CodeBack = lipgloss.NewStyle() // no theme: the bar before fenced code
	t.Cleanup(func() { theme.CodeBack = back; clear(MdCache) })
	clear(MdCache)
	colorsOn(t, termenv.TrueColor)
	got := MarkdownIn("1. Twice:\n   ```diff\n   -    old\n   +    new\n   +\n   ...\n   ```\n   Why\n   ```ruby\n   def x\n     1\n\n  end\n   ```\n"+
		"   ```suggestion\n   y = 2\n   ```", CodeAt{Lines: "y = 1"}, 30, theme.Plain())
	want := "1. Twice:\n   -     old\n   +     new\n   + \n     ...\n   Why\n   │ def x\n   │   1\n   │ \n   │ end\n   Suggested change\n   - y = 1\n   + y = 2"
	if text := plainText(got); text != want {
		t.Errorf("got:\n%s\nwant:\n%s", text, want)
	}
	flat := MarkdownIn("```diff\n-    old\n+    new\n+\n...\n```", CodeAt{}, 27, theme.Plain())
	for i, l := range flat {
		if got[i+1] != "   "+l {
			t.Errorf("line %d: %q, not in a list %q", i, got[i+1], l)
		}
	}
	for _, l := range got {
		if n := Width(l); n > 30 {
			t.Errorf("%d wide: %q", n, l)
		}
	}
}

// Words kept whole, a list item's hanging indent, a word longer than a line
// cut; every line keeps its styles.
func TestMarkdownWraps(t *testing.T) {
	got := Markdown("- **alpha beta gamma** delta\n"+strings.Repeat("x", 25), 12, theme.Plain())
	fitsWidth(t, got, 12)
	var stripped []string
	for _, l := range got {
		stripped = append(stripped, ansi.Strip(l))
		if strings.Count(l, "\x1b[") > 0 && !strings.HasSuffix(l, "m") {
			t.Errorf("a style runs past its line: %q", l)
		}
	}
	want := []string{"• alpha beta", "  gamma", "  delta", strings.Repeat("x", 12), strings.Repeat("x", 12), "x"}
	if strings.Join(stripped, "|") != strings.Join(want, "|") {
		t.Errorf("got %q, want %q", stripped, want)
	}
}

// Lines break at spaces only: text glued to a span stays on its line.
func TestMarkdownBreaksAtSpaces(t *testing.T) {
	got := Markdown("aaaa **bbbb**, cc", 10, theme.Plain())
	if s := ansi.Strip(strings.Join(got, "|")); s != "aaaa bbbb,|cc" {
		t.Errorf("got %q", s)
	}
}

func TestMarkdownTable(t *testing.T) {
	body := "| Option | Cost |\n|---|:-:|\n| Wait on `ready` | a helper |\n| a \\| b | x |"
	got := plainText(Markdown(body, 40, theme.Plain()))
	want := "Option        │ Cost\n──────────────┼─────────\nWait on ready │ a helper\na | b         │ x"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	fitsWidth(t, Markdown(body, 14, theme.Plain()), 14)
}

// Relative links get no hyperlink; an image shows its alt text, else
// "image".
func TestMarkdownLinks(t *testing.T) {
	node := `{"type":"image","attrs":{"src":"https://uploads.linear.app/a/b?signature=x","alt":null}}`
	got := strings.Join(Markdown("See [the long docs page](https://x.y/docs) and [here](/rel).\n\n"+node+"\n\n![chart](https://x.y/c.png)", 16, theme.Plain()), "\n")
	wantIn(t, got, "\x1b]8;;https://x.y/docs\x1b\\", "\x1b]8;;https://uploads.linear.app/a/b?signature=x\x1b\\",
		"\x1b]8;;https://x.y/c.png\x1b\\")
	if n := strings.Count(got, "\x1b]8;;https://x.y/docs\x1b\\"); n < 2 {
		t.Errorf("the link on %d lines, not on each it wraps over: %q", n, got)
	}
	if strings.Contains(got, "/rel") || strings.Contains(got, `"type"`) {
		t.Errorf("a relative link or the node shown: %q", got)
	}
	if text := ansi.Strip(got); text != "See the long\ndocs page and\nhere.\n\nimage\n\nchart" {
		t.Errorf("shown:\n%s", text)
	}
	fitsWidth(t, strings.Split(got, "\n"), 16)
}

// A user mention shows as @name, an issue's as its label, both linked.
func TestMarkdownLinearMentions(t *testing.T) {
	body := `<user id="u-1" label="ada.lovell" />, a question for you (on <issue id="i-1" label="ABC-12" href="https://linear.app/acme/issue/ABC-12/a-title" />, <project id="p-1" label="Q&amp;A" />).`
	got := strings.Join(Markdown(body, 80, theme.Plain()), "\n")
	if text := ansi.Strip(got); text != "@ada.lovell, a question for you (on ABC-12, Q&A)." {
		t.Errorf("shown: %q", text)
	}
	if !strings.Contains(got, "\x1b]8;;https://linear.app/acme/issue/ABC-12/a-title\x1b\\") {
		t.Errorf("the issue not linked: %q", got)
	}
}

// A cell's <br>s (GitHub's) make lines in its column; rows over lines are
// set apart by a rule.
func TestTableBreaks(t *testing.T) {
	md := "| File | Reviewer |\n| --- | --- |\n| [a.rb](https://x.y/a)<br/>a_spec.rb | `@team-a` |\n| b.rb | `@team-b` |"
	got := Markdown(md, 60, theme.Plain())
	want := []string{"File      │ Reviewer", "──────────┼─────────", "a.rb      │ @team-a", "a_spec.rb │", "──────────┼─────────", "b.rb      │ @team-b"}
	text := strings.Split(plainText(got), "\n")
	if strings.Join(text, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(text, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(got[2], "\x1b]8;;https://x.y/a\x1b\\") {
		t.Errorf("its link: %q", got[2])
	}
}

// A shields.io badge: its label dimmed, its message in its color, linked;
// two badges are split by a dot.
func TestBadges(t *testing.T) {
	md := "![badge](https://img.shields.io/static/v1?color=green&label=bundle+size&message=120+MB+%28same+as+prod%29) " +
		"![b](https://img.shields.io/badge/new_JS--chunks-0.00_MiB-yellow.svg) ![x](https://x.y/a.png)"
	got := Markdown(md, 200, theme.Plain())
	if text := ansi.Strip(strings.Join(got, "")); text != "bundle size 120 MB (same as prod) · new JS-chunks 0.00 MiB x" {
		t.Errorf("shown: %q", text)
	}
	if !strings.Contains(got[0], theme.Green.Bold(true).Render("120 MB (same as prod)")) || !strings.Contains(got[0], theme.Yellow.Bold(true).Render("0.00 MiB")) {
		t.Errorf("not in their colors: %q", got[0])
	}
	if strings.Count(got[0], "\x1b]8;;https://img.shields.io") != 4 {
		t.Errorf("not links: %q", got[0])
	}
	picsOn(t)
	if got := Markdown("![badge](https://img.shields.io/badge/a-b-red)", 40, theme.Plain()); len(Pics.wanted) != 0 || ansi.Strip(got[0]) != "a b" {
		t.Errorf("alone: %q, fetched %v", got, Pics.wanted)
	}
}

// A callout (GitHub's alert) has its kind's glyph and name over its text; a
// quote's text is faint.
func TestCallout(t *testing.T) {
	got := Markdown("> [!IMPORTANT]\n> Some reviewers may not be **assigned**.\n> Check them.", 60, theme.Plain())
	if text := plainText(got); text != "▎ "+glyphs.Important+"  Important\n▎ Some reviewers may not be assigned.\n▎ Check them." {
		t.Errorf("shown:\n%s", text)
	}
	if !strings.HasPrefix(got[0], theme.Magenta.Render("▎ ")) || strings.Contains(got[1], "\x1b[2m") {
		t.Errorf("not in its color, or faint: %q", got)
	}
	if got := Markdown("> just a quote", 60, theme.Plain()); ansi.Strip(got[0]) != "▎ just a quote" {
		t.Errorf("a quote: %q", got)
	}
}

// A file Linear embeds shows as a link with its name and size, no JSON; one
// with no href stays as is.
func TestMarkdownLinearFile(t *testing.T) {
	file := `<linear-embed node-type="file">{"uploadState":"finished","href":"https://uploads.example.com/f?signature=x","name":"Receipt - 2025 [final].pdf","size":6256,"mimetype":"application/pdf","contentAttribution":{"userId":"u1"}}</linear-embed>`
	v := plainText(Markdown("Attached:\n\n"+file+"\n\nAfter it.", 80, theme.Plain()))
	if !strings.Contains(v, glyphs.Paperclip+" Receipt - 2025 (final).pdf · 6.3 kB") || strings.Contains(v, "uploadState") || !strings.Contains(v, "After it.") {
		t.Errorf("rendered:\n%s", v)
	}
	if lines := Markdown(file, 80, theme.Plain()); !strings.Contains(strings.Join(lines, ""), "https://uploads.example.com/f?signature=x") {
		t.Errorf("no link: %q", lines)
	}
	if got := fileNode(`<linear-embed node-type="video">{"src":"https://uploads.example.com/v","title":"Demo.webm","size":1500000}</linear-embed>`); got != glyphs.Paperclip+" [Demo.webm](<https://uploads.example.com/v>) · 1.5 MB" {
		t.Errorf("a video: %q", got)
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

// A bare URL is linked, its trailing punctuation and an unmatched ")" left
// out; inside a word, not.
func TestMarkdownBareURL(t *testing.T) {
	for in, want := range map[string]string{
		"Fixes INV-31: https://linear.app/acme/issue/INV-31.": "https://linear.app/acme/issue/INV-31",
		"(see https://example.com/a_(b))":                     "https://example.com/a_(b)",
		"(see https://example.com/x)":                         "https://example.com/x",
		"go https://":                                         "",
		"nohttps://example.com":                               "",
	} {
		var links []string
		for _, sp := range mdInline(in, theme.Plain()) {
			if sp.Url != "" {
				links = append(links, sp.Url)
			}
		}
		if got := strings.Join(links, " "); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// A Linear toggle (>>> title … >>>) shows its title after ▾, its body
// indented, without quote bars.
func TestMarkdownToggle(t *testing.T) {
	got := strings.Join(Markdown("Before\n\n>>> Notes for later\n\n* one\n* two\n\n>>> Inner\nhidden too\n>>>\n\n>>>\nAfter\n\n>>> Last\nend\n>>>", 60, theme.Plain()), "\n")
	got = ansi.Strip(got)
	want := "Before\n\n▾ Notes for later\n  • one\n  • two\n\n  ▾ Inner\n    hidden too\n\nAfter\n\n▾ Last\n  end"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
