package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// mdCache: markdown's renders, by text, width and style, as View asks each
// frame
var mdCache = map[mdKey][]string{}

type mdKey struct {
	text, style string
	at          codeAt
	width       int
}

const mdCacheMax = 512

func forgetRenders() { clear(mdCache) }

// markdown: a comment's markdown (GitHub's), in the terminal's palette. Line breaks hold, as GitHub keeps them in comments.
// HTML: comments dropped, tags stripped. Styles derive from base (dim, for a
// resolved thread)
// markdownCopied: as markdown, its lines marked for a copy (see copyMark)
func markdownCopied(s string, width int, base lipgloss.Style) []string {
	return markdownIn(s, codeAt{copied: true}, width, base)
}

func markdown(s string, width int, base lipgloss.Style) []string {
	return markdownIn(s, codeAt{}, width, base)
}

// codeAt: a thread's code: its file, and its lines (a suggestion's: those it
// replaces)
type codeAt struct {
	file, lines string
	copied      bool // its lines marked for a copy
	writing     bool // still being written: a fence not closed yet isn't colored, its text another each time
}

func markdownIn(s string, at codeAt, width int, base lipgloss.Style) []string {
	key := mdKey{s, base.Render("x"), at, width} // the style, as it renders
	lines, ok := mdCache[key]
	if !ok {
		if len(mdCache) >= mdCacheMax { // half of them forgotten, at random: the others kept
			n := 0
			for k := range mdCache {
				if n++; n > mdCacheMax/2 {
					break
				}
				delete(mdCache, k)
			}
		}
		lines = renderMarkdown(s, at, width, base)
		mdCache[key] = lines
	}
	return slices.Clone(lines) // callers cut and append to theirs
}

func renderMarkdown(s string, at codeAt, width int, base lipgloss.Style) []string {
	s = jsonImage.ReplaceAllStringFunc(s, imageNode)
	s = fileEmbed.ReplaceAllStringFunc(s, fileNode)
	s = htmlImage.ReplaceAllStringFunc(s, imageTag)
	s = linearMention.ReplaceAllStringFunc(s, mentionTag)
	s = htmlComment.ReplaceAllString(s, "")
	s = breakLines(s)
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\t", "    ")
	return trimBlank(mdBlocks(strings.Split(s, "\n"), at, max(width, 1), base))
}

type alert struct {
	glyph, name string
	style       lipgloss.Style
}

// mdAlert: a quote's first line as GitHub's alert kind; not one: ok false.
func mdAlert(line string) (alert, bool) {
	a, ok := map[string]alert{
		"[!NOTE]":      {gNote, "Note", blue},
		"[!TIP]":       {gTip, "Tip", green},
		"[!IMPORTANT]": {gImportant, "Important", magenta},
		"[!WARNING]":   {gWarning, "Warning", yellow},
		"[!CAUTION]":   {gCaution, "Caution", red},
	}[strings.ToUpper(strings.TrimSpace(line))]
	return a, ok
}

// shieldsBadge: a shields.io badge's label, message and color, from its
// link's (/static/v1?label=…&message=…&color=…,
// /badge/<label>-<message>-<color>); not one: ok false. Shown as text: its
// SVG is a row high and unreadable
func shieldsBadge(link string) (label, msg string, style lipgloss.Style, ok bool) {
	u, err := url.Parse(link)
	if err != nil || u.Host != "img.shields.io" {
		return "", "", style, false
	}
	color := ""
	switch {
	case u.Path == "/static/v1":
		q := u.Query()
		label, msg, color = q.Get("label"), q.Get("message"), q.Get("color")
	case strings.HasPrefix(u.Path, "/badge/"):
		// Its parts apart by single dashes ("--": a dash; "__": an
		// underscore; "_": a space)
		raw := strings.TrimSuffix(strings.TrimPrefix(u.Path, "/badge/"), ".svg")
		raw = strings.NewReplacer("--", "\x00", "__", "\x01", "_", " ").Replace(raw)
		parts := strings.Split(raw, "-")
		for i := range parts {
			parts[i] = strings.NewReplacer("\x00", "-", "\x01", "_").Replace(parts[i])
		}
		switch len(parts) {
		case 2:
			msg, color = parts[0], parts[1]
		case 3:
			label, msg, color = parts[0], parts[1], parts[2]
		default:
			return "", "", style, false
		}
	default:
		return "", "", style, false
	}
	if msg == "" {
		return "", "", style, false
	}
	switch strings.ToLower(color) {
	case "brightgreen", "green", "success":
		style = green
	case "yellowgreen", "yellow":
		style = yellow
	case "orange", "red", "critical", "important":
		style = red
	case "blue", "blueviolet", "informational":
		style = blue
	default:
		style = plain()
	}
	return label, msg, style, true
}

func isBadge(target string) bool { _, _, _, ok := shieldsBadge(linkURL(target)); return ok }

// breakLines: s, its <br>s line breaks, but in a table's rows (a cell's
// lines there)
func breakLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if !strings.HasPrefix(strings.TrimSpace(l), "|") {
			lines[i] = htmlBreak.ReplaceAllString(l, "\n")
		}
	}
	return strings.Join(lines, "\n")
}

// imageNode: an image Linear left as its editor's JSON node, in
// <linear-image> tags, as markdown's: its alt text, else its title (its
// file's name); not one: as is
func imageNode(node string) string {
	var n struct {
		Attrs struct{ Src, Alt, Title string }
	}
	raw := strings.TrimSuffix(node[max(strings.Index(node, "{"), 0):], "</linear-image>")
	if json.Unmarshal([]byte(raw), &n) != nil || n.Attrs.Src == "" {
		return node
	}
	return "![" + cmp.Or(n.Attrs.Alt, n.Attrs.Title) + "](" + n.Attrs.Src + ")"
}

// fileNode: a file, a video Linear embeds (<linear-embed node-type="file">
// around its editor's JSON node), as a link to it, its name, its size: deck can't show
// it, a click opens it; not one: as is
func fileNode(node string) string {
	var f struct {
		Href, Name string // a file's
		Src, Title string // a video's
		Size       int64
	}
	raw := fileEmbed.FindStringSubmatch(node)
	if raw == nil || json.Unmarshal([]byte(raw[1]), &f) != nil || f.Href+f.Src == "" {
		return node
	}
	f.Href, f.Name = cmp.Or(f.Href, f.Src), cmp.Or(f.Name, f.Title)
	name := strings.NewReplacer("[", "(", "]", ")").Replace(cmp.Or(strings.TrimSpace(f.Name), "file"))
	link := gPaperclip + " [" + name + "](<" + f.Href + ">)"
	if f.Size > 0 {
		link += " · " + byteSize(f.Size)
	}
	return link
}

func byteSize(n int64) string {
	if n < 1000 {
		return fmt.Sprintf("%d B", n)
	}
	size, units := float64(n)/1000, "kB"
	for _, u := range []string{"MB", "GB"} {
		if size < 1000 {
			break
		}
		size, units = size/1000, u
	}
	return fmt.Sprintf("%.1f %s", size, units)
}

// mentionTag: a mention as Linear's MCP gives it (<user id=… label="name"
// />, <issue id=… label="SUP-1" href=… />), as markdown's: a user's, @name;
// else its label, linked to its href when it has one; no label: as is
// (stripped, as HTML)
func mentionTag(tag string) string {
	attr := func(re *regexp.Regexp) string { return html.UnescapeString(firstGroup(re, tag)) }
	label, href := attr(mentionLabel), attr(mentionHref)
	switch {
	case label == "":
		return tag
	case strings.HasPrefix(tag, "<user"):
		return "@" + label
	case href != "":
		return "[" + label + "](<" + href + ">)"
	}
	return label
}

// imageTag: an image as HTML (<img src=… alt=…>, GitHub's editor's), as
// markdown's; no src: as is
func imageTag(tag string) string {
	if src := firstGroup(imageSrc, tag); src != "" {
		return "![" + firstGroup(imageAlt, tag) + "](" + src + ")"
	}
	return tag
}

var (
	imageSrc      = regexp.MustCompile(`\bsrc\s*=\s*"([^"]*)"`)
	imageAlt      = regexp.MustCompile(`\balt\s*=\s*"([^"]*)"`)
	htmlImage     = regexp.MustCompile(`(?i)<img\b[^<>]*>`)
	jsonImage     = regexp.MustCompile(`(?:<linear-image\b[^<>]*>)?\{"type":\s*"image",\s*"attrs":\s*\{[^{}]*\}\}(?:</linear-image>)?`)
	fileEmbed     = regexp.MustCompile(`(?s)<linear-embed\b[^<>]*\bnode-type\s*=\s*"(?:file|video)"[^<>]*>(.*?)</linear-embed>`)
	mentionLabel  = regexp.MustCompile(`\blabel\s*=\s*"([^"]*)"`)
	mentionHref   = regexp.MustCompile(`\bhref\s*=\s*"([^"]*)"`)
	linearMention = regexp.MustCompile(`<[a-z]+\b[^<>]*\blabel\s*=\s*"[^"]*"[^<>]*/>`)
	htmlComment   = regexp.MustCompile(`(?s)<!--.*?-->`)
	htmlBreak     = regexp.MustCompile(`(?i)<br\s*/?>`)
	htmlTag       = regexp.MustCompile(`^</?[a-zA-Z][^<>]*>`)
	mdHeading     = regexp.MustCompile(`^#{1,6}\s+(.*?)\s*#*\s*$`)
	mdRule        = regexp.MustCompile(`^(\*\s*){3,}$|^(-\s*){3,}$|^(_\s*){3,}$`)
	mdItem        = regexp.MustCompile(`^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$`)
	mdTask        = regexp.MustCompile(`^\[([ xX])\]\s+`)
	mdTableRule   = regexp.MustCompile(`^\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?$`)
	mdFence       = regexp.MustCompile("^\\s*(```+|~~~+)\\s*([^`\\s]*)")
)

func mdBlocks(lines []string, at codeAt, width int, base lipgloss.Style) []string {
	var out []string
	blank := func() {
		if len(out) > 0 && out[len(out)-1] != "" {
			out = append(out, "")
		}
	}
	// flow: spans wrapped; said: what stands for first in a copy
	flow := func(spans []span, first, rest, said string) {
		wrapped, gaps := mdWrapped(spans, width, first, rest)
		for i, l := range wrapped {
			switch {
			case !at.copied:
			case i == 0:
				l = first + markCopy(copyStart, said) + l[len(first):]
			default:
				l = rest + markCopy(copyMore, gaps[i]) + l[len(rest):]
			}
			out = append(out, l)
		}
	}
	// codeMark: line k of a block; whole: its text when cut
	codeMark := func(k int, whole string) string {
		switch {
		case !at.copied:
			return ""
		case k == 0:
			return markCopy(copyHead, whole)
		}
		return markCopy(copyCode, whole)
	}
	code := codeBack.Inherit(base)
	for i := 0; i < len(lines); i++ {
		l := strings.TrimRight(lines[i], " ")
		t := strings.TrimSpace(l)
		switch m := mdFence.FindStringSubmatch(l); {
		case m != nil:
			// Fenced code, to its closing fence (else the end): each line
			// cut to the width, colored as neovim colors its language (the
			// fence's, else the file's). A suggestion: as a diff, the lines
			// it'd replace (those told), then those it'd put there
			mark, prefix, style, lang := m[1], dim.Inherit(base).Render("│ "), code, m[2]
			// Under a list's item: its indent is the fence's, not the code's (a
			// diff's signs come first)
			indent := len(l) - len(strings.TrimLeft(l, " \t"))
			under := strings.Repeat(" ", min(indent, width/2))
			width := width - len(under)
			var block []string
			closed := false
			for i++; i < len(lines); i++ {
				if c := strings.TrimSpace(lines[i]); strings.HasPrefix(c, mark[:3]) && strings.Trim(c, mark[:1]) == "" {
					closed = true
					break
				}
				own := 0
				for own < min(indent, len(lines[i])) && strings.IndexByte(" \t", lines[i][own]) >= 0 {
					own++
				}
				block = append(block, lines[i][own:])
			}
			colors := closed || !at.writing
			if lang == "suggestion" {
				var diff []diffLine
				if at.lines != "" {
					for _, l := range strings.Split(at.lines, "\n") {
						diff = append(diff, diffLine{sign: '-', text: l})
					}
				}
				for _, l := range block {
					diff = append(diff, diffLine{sign: '+', text: l})
				}
				out = append(out, under+green.Inherit(base).Bold(true).Render("Suggested change"))
				for _, l := range diffBlock(diff, at.file, width, base) {
					out = append(out, under+l)
				}
				continue
			}
			if lang == "diff" || lang == "patch" {
				diff, file := fencedDiff(block)
				if !colors {
					file = ""
				}
				texts, margin := lineTexts(diff), b2i(codeCols(diff, false).margin)
				for k, l := range diffBlock(diff, cmp.Or(file, at.file), width, base) {
					if at.copied {
						whole := string(diff[k].sign) + " " + texts[k]
						if w(whole)+margin <= width {
							whole = ""
						}
						l = ansi.Cut(l, 0, margin) + codeMark(k, whole) + ansi.Cut(l, margin, width)
					}
					out = append(out, under+l)
				}
				continue
			}
			// On code's background: no bar before it, a cell's margin in it
			// instead
			room, margin := max(width-2, 1), ""
			if sgrOf(codeBack) != "" {
				prefix, margin, room = "", " ", max(width-1, 1)
			}
			prefix = under + prefix
			fill := func(k int, shown string) string {
				whole := ""
				if w(block[k]) > room {
					whole = block[k]
				}
				return onBack(codeBack, margin+codeMark(k, whole)+shown, w(margin)+room)
			}
			var colored []string
			if colors {
				colored = codeColored(cmp.Or(lang, at.file), strings.Join(block, "\n"))
			}
			for k, l := range block {
				if colored != nil {
					out = append(out, prefix+fill(k, cut(colored[k], room)))
					continue
				}
				out = append(out, prefix+fill(k, style.Render(cut(l, room))))
			}
		case t == "":
			blank()
		case mdHeading.MatchString(t):
			flow(mdInline(mdHeading.FindStringSubmatch(t)[1], base.Bold(true)), "", "", "")
		case strings.HasPrefix(t, "|"):
			var rows []string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|"); i++ {
				rows = append(rows, strings.TrimSpace(lines[i]))
			}
			i--
			out = append(out, mdTable(rows, width, base, at.copied)...)
		case mdRule.MatchString(t):
			out = append(out, dim.Inherit(base).Render(strings.Repeat("─", width)))
		case strings.HasPrefix(t, ">>>"):
			// A toggle, as Linear writes it: >>> its title, its body, >>>
			// alone closing it; toggles in it closed first
			title, depth, base := strings.TrimSpace(t[3:]), 1, muted.Inherit(base)
			var body []string
			for i++; i < len(lines); i++ {
				switch c := strings.TrimSpace(lines[i]); {
				case c == ">>>":
					depth--
				case strings.HasPrefix(c, ">>>"):
					depth++
				}
				if depth == 0 {
					break
				}
				body = append(body, lines[i])
			}
			if title == "" && len(body) == 0 {
				break
			}
			lead := dim.Inherit(base).Render("▾ ")
			flow(mdInline(title, base.Bold(true)), lead, "  ", "")
			for _, l := range trimBlank(mdBlocks(body, at, max(width-2, 1), base)) {
				if l != "" {
					l = "  " + l
				}
				out = append(out, l)
			}
			blank()
		case strings.HasPrefix(t, ">"):
			// A quote's lines: their content as markdown of its own, behind
			// a bar
			var inner []string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">"); i++ {
				q := strings.TrimPrefix(strings.TrimSpace(lines[i]), ">")
				inner = append(inner, strings.TrimPrefix(q, " "))
			}
			i--
			if a, ok := mdAlert(inner[0]); ok {
				bar := a.style.Inherit(base).Render("▎ ")
				out = append(out, bar+a.style.Inherit(base).Bold(true).Render(a.glyph+"  "+a.name))
				for _, q := range trimBlank(mdBlocks(inner[1:], at, max(width-2, 1), base)) {
					out = append(out, bar+q)
				}
				break
			}
			bar := dim.Inherit(base).Render("▎ ")
			for _, q := range trimBlank(mdBlocks(inner, at, max(width-2, 1), base.Faint(true))) {
				out = append(out, bar+q)
			}
		case mdItem.MatchString(l):
			m := mdItem.FindStringSubmatch(l)
			indent := strings.Repeat(" ", min(len(m[1])/2*2, width/2))
			marker, text := m[2]+" ", m[3]
			said := marker // copied
			if strings.ContainsAny(m[2], "-*+") {
				marker, said = "• ", "- "
			}
			if tm := mdTask.FindStringSubmatch(text); tm != nil {
				said += tm[0]
				marker, text = "☐ ", text[len(tm[0]):]
				if tm[1] != " " {
					marker = green.Inherit(base).Render("☑") + " "
				}
			}
			first := indent + dim.Inherit(base).Render(marker)
			flow(mdInline(text, base), first, strings.Repeat(" ", w(first)), indent+said)
		case mdImageLine(t) != nil && !isBadge(mdImageLine(t)[1]) && picLines(linkURL(mdImageLine(t)[1]), width) != nil:
			url := linkURL(mdImageLine(t)[1])
			for _, l := range picLines(url, width) {
				out = append(out, picMark(url, w(l))+l)
			}
		default:
			indent := strings.Repeat(" ", min(len(l)-len(strings.TrimLeft(l, " ")), width/2))
			flow(mdInline(t, base), indent, indent, indent)
		}
	}
	return out
}

// fencedDiff: a diff fence's lines, headers and @@ hunks as they are. Its
// file: its +++ header's, if any
func fencedDiff(block []string) (diff []diffLine, file string) {
	for len(block) > 0 && strings.TrimSpace(block[len(block)-1]) == "" {
		block = block[:len(block)-1] // a blank line before its fence: none of it
	}
	diff = make([]diffLine, 0, len(block))
	for _, l := range block {
		switch {
		case strings.HasPrefix(l, "+++ "):
			if file == "" {
				file = strings.TrimPrefix(strings.TrimSpace(l[4:]), "b/")
			}
			diff = append(diff, diffLine{sign: ' ', text: l})
		case strings.HasPrefix(l, "--- "), l == "":
			diff = append(diff, diffLine{sign: ' ', text: l})
		case l[0] == '+' || l[0] == '-' || l[0] == ' ':
			diff = append(diff, diffLine{sign: l[0], text: l[1:]})
		default:
			diff = append(diff, diffLine{sign: ' ', text: l})
		}
	}
	return diff, file
}

// mdTable: a table's rows, columns aligned, their cells cut to fit width
// (the widest first)
func mdTable(rows []string, width int, base lipgloss.Style, copied bool) []string {
	// A cell's lines: its <br>s break them (GitHub's), each as inline
	// markdown
	header := len(rows) > 1 && mdTableRule.MatchString(rows[1])
	var cells [][][]string
	for _, r := range rows {
		if mdTableRule.MatchString(r) {
			continue
		}
		st := base
		if header && len(cells) == 0 {
			st = base.Bold(true)
		}
		var row [][]string
		for _, c := range splitCells(r) {
			var lines []string
			for _, part := range htmlBreak.Split(c, -1) {
				var b strings.Builder
				for _, sp := range mdInline(strings.TrimSpace(part), st) {
					b.WriteString(hyperlink(sp.style.Render(sp.text), sp.url))
				}
				lines = append(lines, b.String())
			}
			row = append(row, lines)
		}
		cells = append(cells, row)
	}
	var cols []int
	for _, row := range cells {
		for j, c := range row {
			if j == len(cols) {
				cols = append(cols, 0)
			}
			for _, l := range c {
				cols[j] = max(cols[j], w(l))
			}
		}
	}
	sep := dim.Inherit(base).Render(" │ ")
	for total := func() int {
		n := 3 * max(len(cols)-1, 0)
		for _, c := range cols {
			n += c
		}
		return n
	}; total() > width; {
		widest := 0
		for j, c := range cols {
			if c > cols[widest] {
				widest = j
			}
		}
		if cols[widest] <= 3 {
			break
		}
		cols[widest]--
	}
	// Rows over lines of their own: apart, by a rule (as the header's)
	tall := false
	for _, row := range cells {
		for _, c := range row {
			tall = tall || len(c) > 1
		}
	}
	rule := func(line, cross string) string {
		var parts []string
		for _, c := range cols {
			parts = append(parts, strings.Repeat(line, c))
		}
		return dim.Inherit(base).Render(strings.Join(parts, line+cross+line))
	}
	var out []string
	for i, row := range cells {
		if tall && i > 0 && (i > 1 || !header) {
			out = append(out, rule("─", "┼"))
		}
		height := 1
		for _, c := range row {
			height = max(height, len(c))
		}
		for k := range height {
			var parts []string
			for j, c := range cols {
				cell := ""
				if j < len(row) && k < len(row[j]) {
					cell = ansi.Truncate(row[j][k], c, "…")
					if strings.Contains(cell, "\x1b]8;") { // its link's end cut off, maybe: closed
						cell += "\x1b]8;;\x1b\\"
					}
				}
				parts = append(parts, pad(cell, c))
			}
			line := strings.TrimRight(strings.Join(parts, sep), " ")
			if copied {
				whole := ""
				if strings.Contains(line, "…") {
					var all []string
					for _, c := range row {
						if k < len(c) {
							all = append(all, ansi.Strip(c[k]))
						} else {
							all = append(all, "")
						}
					}
					whole = strings.Join(all, " │ ")
				}
				line = markCopy(copyRow, whole) + line
			}
			out = append(out, line)
		}
		if i == 0 && header {
			out = append(out, rule("─", "┼"))
		}
	}
	return out
}

func splitCells(row string) []string {
	row = strings.TrimSuffix(strings.TrimPrefix(row, "|"), "|")
	var cells []string
	var b strings.Builder
	code := false
	for i := 0; i < len(row); i++ {
		switch c := row[i]; {
		case c == '\\' && i+1 < len(row) && row[i+1] == '|':
			b.WriteByte('|')
			i++
		case c == '`':
			code = !code
			b.WriteByte(c)
		case c == '|' && !code:
			cells, b = append(cells, b.String()), strings.Builder{}
		default:
			b.WriteByte(c)
		}
	}
	return append(cells, b.String())
}

func mdCode(base lipgloss.Style) lipgloss.Style { return codeInline.Inherit(base) }

func trimBlank(lines []string) []string {
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

type span struct {
	text  string
	style lipgloss.Style
	url   string // a link's: its text a hyperlink there (OSC 8)
}

// hyperlink: s a link to url, as kitty shows them (shift+click: deck holds
// the mouse)
func hyperlink(s, url string) string {
	if url == "" {
		return s
	}
	return "\x1b]8;;" + url + "\x1b\\" + s + "\x1b]8;;\x1b\\"
}

func mdInline(s string, st lipgloss.Style) []span {
	var out []span
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			out = append(out, span{text.String(), st, ""})
			text.Reset()
		}
	}
	emit := func(spans ...span) {
		flush()
		out = append(out, spans...)
	}
	for i := 0; i < len(s); {
		rest := s[i:]
		switch c := s[i]; {
		case c == '\\' && i+1 < len(s) && strings.IndexByte("\\`*_{}[]()#+-.!~|<>", s[i+1]) >= 0:
			text.WriteByte(s[i+1])
			i += 2
			continue
		case c == '`':
			// As many backticks close it as opened it
			n := len(rest) - len(strings.TrimLeft(rest, "`"))
			if end := strings.Index(rest[n:], rest[:n]); end >= 0 {
				emit(span{strings.TrimSpace(rest[n : n+end]), mdCode(st), ""})
				i += 2*n + end
				continue
			}
		case strings.HasPrefix(rest, "**") || strings.HasPrefix(rest, "__"):
			if end := mdClose(rest, rest[:2]); end > 0 {
				emit(mdInline(rest[2:end], st.Bold(true))...)
				i += end + 2
				continue
			}
		case strings.HasPrefix(rest, "~~"):
			if end := mdClose(rest, "~~"); end > 0 {
				emit(mdInline(rest[2:end], st.Strikethrough(true))...)
				i += end + 2
				continue
			}
		case c == '*' || c == '_':
			// _ only at a word's edge: snake_case stays
			if c == '_' && i > 0 && isWordByte(s[i-1]) {
				break
			}
			if end := mdClose(rest, rest[:1]); end > 0 && (c == '*' || end+1 >= len(rest) || !isWordByte(rest[end+1])) {
				emit(mdInline(rest[1:end], st.Italic(true))...)
				i += end + 1
				continue
			}
		case c == '!' && strings.HasPrefix(rest, "!["):
			if alt, url, n := mdLink(rest[1:]); n > 0 { // its alt text (else image), a link to it; a badge, as text
				if label, msg, style, ok := shieldsBadge(linkURL(url)); ok {
					if label != "" {
						emit(span{label + " ", dim.Inherit(st), linkURL(url)})
					}
					emit(span{msg, style.Inherit(st).Bold(true), linkURL(url)})
					next := strings.TrimLeft(rest[1+n:], " ")
					if _, target, m := mdLink(strings.TrimPrefix(next, "!")); strings.HasPrefix(next, "![") && m > 0 && isBadge(target) {
						emit(span{" · ", dim.Inherit(st), ""})
						i += len(rest[1+n:]) - len(next)
					}
				} else {
					emit(span{cmp.Or(alt, "image"), blue.Inherit(st).Underline(true), linkURL(url)})
				}
				i += 1 + n
				continue
			}
		case c == '[':
			if label, url, n := mdLink(rest); n > 0 {
				spans := mdInline(label, blue.Inherit(st).Underline(true))
				for k := range spans {
					spans[k].url = linkURL(url)
				}
				emit(spans...)
				i += n
				continue
			}
		case c == ':':
			var before byte
			if i > 0 {
				before = s[i-1]
			}
			if glyph, n := emojiCode(rest, before); n > 0 { // as GitHub shows it
				text.WriteString(glyph)
				i += n
				continue
			}
		case c == 'h' && (i == 0 || !isWordByte(s[i-1])) && (strings.HasPrefix(rest, "https://") || strings.HasPrefix(rest, "http://")):
			if url := bareURL(rest); url != "" { // as GitHub links it: a link, its peek a click away
				emit(span{url, blue.Inherit(st).Underline(true), url})
				i += len(url)
				continue
			}
		case c == '<':
			if tag := htmlTag.FindString(rest); tag != "" {
				i += len(tag)
				continue
			}
			if end := strings.IndexByte(rest, '>'); end > 0 && strings.HasPrefix(rest, "<http") && !strings.ContainsAny(rest[:end], " <") {
				emit(span{rest[1:end], blue.Inherit(st).Underline(true), rest[1:end]})
				i += end + 1
				continue
			}
		}
		text.WriteByte(s[i])
		i++
	}
	flush()
	return out
}

// bareURL: the URL at s's start, as GitHub's autolinks take it: up to a
// space or <, its trailing punctuation left out (a closing parenthesis
// too, unless it closes one in it); "": none past its scheme
func bareURL(s string) string {
	end := strings.IndexAny(s, " \t\n<")
	if end < 0 {
		end = len(s)
	}
	url := s[:end]
	for len(url) > 0 {
		switch last := url[len(url)-1]; {
		case strings.IndexByte(".,:;!?*_~'\"", last) >= 0:
			url = url[:len(url)-1]
			continue
		case last == ')' && strings.Count(url, ")") > strings.Count(url, "("):
			url = url[:len(url)-1]
			continue
		}
		break
	}
	if strings.TrimPrefix(strings.TrimPrefix(url, "https://"), "http://") == "" {
		return ""
	}
	return url
}

// mdClose: where in s (opening with delim) the delimiter closing it is, 0 if
// none. Neither may have a space on its inner side
func mdClose(s, delim string) int {
	n := len(delim)
	if len(s) <= n || s[n] == ' ' {
		return 0
	}
	for j := n + 1; j+n <= len(s); j++ {
		if s[j] == '`' { // code inside: its delimiters don't count
			if k := strings.IndexByte(s[j+1:], '`'); k >= 0 {
				j += k + 1
				continue
			}
		}
		if s[j:j+n] == delim && s[j-1] != ' ' && s[j-1] != '\\' {
			return j
		}
	}
	return 0
}

// linkURL: a link's target without its title ([a](url "title")); "" but for
// the web's (a relative one: nowhere to open)
func linkURL(target string) string {
	url, _, _ := strings.Cut(strings.TrimSpace(target), " ")
	url = strings.Trim(url, "<>")
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return ""
	}
	return url
}

// mdLink: a [label](url) at s's start; n its length (0: none)
func mdLink(s string) (label, url string, n int) {
	depth := 0
	for j := 0; j < len(s); j++ {
		switch s[j] {
		case '[':
			depth++
		case ']':
			if depth--; depth == 0 {
				if j+1 >= len(s) || s[j+1] != '(' {
					return "", "", 0
				}
				end := strings.IndexByte(s[j+2:], ')')
				if end < 0 {
					return "", "", 0
				}
				return s[1:j], s[j+2 : j+2+end], j + 3 + end
			}
		}
	}
	return "", "", 0
}

// mdImageLine: when line t is only an image, its alt text and target; else
// nil
func mdImageLine(t string) []string {
	if !strings.HasPrefix(t, "![") {
		return nil
	}
	if alt, url, n := mdLink(t[1:]); n > 0 && 1+n == len(t) {
		return []string{alt, url}
	}
	return nil
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// mdWrap: spans word-wrapped to width. A span's text rendered once a line:
// no style runs past a line's end
func mdWrap(spans []span, width int, first, rest string) []string {
	lines, _ := mdWrapped(spans, width, first, rest)
	return lines
}

// mdWrapped: as mdWrap; gaps: what each line's wrapping took from before it: a
// space, "" within a word
func mdWrapped(spans []span, width int, first, rest string) (lines, gaps []string) {
	gaps = []string{""}
	line, lineW, lead := first, w(first), w(first)
	var run strings.Builder
	space := false // a space before the next word: lines break there only
	for _, sp := range spans {
		own := false // the space came from this span: in its style
		flush := func() {
			if run.Len() > 0 {
				line += hyperlink(sp.style.Render(run.String()), sp.url)
				run.Reset()
			}
		}
		newLine := func(gap string) {
			flush()
			lines, gaps = append(lines, line), append(gaps, gap)
			line, lineW, lead, space = rest, w(rest), w(rest), false
		}
		for _, tok := range splitSpaces(sp.text) {
			if tok[0] == ' ' {
				space, own = lineW > lead, true
				continue
			}
			tw := w(tok)
			if space && lineW+1+tw > width {
				newLine(" ")
			}
			if space {
				if own {
					run.WriteByte(' ')
				} else {
					line += " "
				}
				lineW++
				space = false
			}
			for tw > max(width-lineW, 1) {
				head := cutRunes(tok, max(width-lineW, 1))
				run.WriteString(head)
				newLine("")
				tok = tok[len(head):]
				tw = w(tok)
			}
			run.WriteString(tok)
			lineW += tw
		}
		flush()
	}
	if lineW > lead || len(lines) == 0 {
		lines = append(lines, line)
	}
	return lines, gaps
}

func cutRunes(s string, n int) string {
	width := 0
	for i, r := range s {
		if width += w(string(r)); width > n {
			if i == 0 { // a rune wider than n: it, still
				return string(r)
			}
			return s[:i]
		}
	}
	return s
}

func splitSpaces(s string) []string {
	var out []string
	for s != "" {
		j := 0
		sp := s[0] == ' '
		for j < len(s) && (s[j] == ' ') == sp {
			j++
		}
		out, s = append(out, s[:j]), s[j:]
	}
	return out
}

func firstGroup(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}
