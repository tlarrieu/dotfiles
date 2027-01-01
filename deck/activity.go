package main

import (
	"cmp"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// The Activity tab: what was said on a pull request, as cards, oldest
// first. Resolved threads, hidden comments and quiet ones are folded to a line.

type card struct {
	at    time.Time
	lines []string
	mine  bool
	ok    bool // an approval: its border green
	stops []stop
	dash  bool       // mine, awaiting GitHub's answer: dashed
	bare  bool       // no box around it
	mark  string     // tied: its glyph, over two cells, in line with the comments'
	runs  [][]pushed // its commits, a force-push's left out: joined to the next one's, by the same author
	tied  bool       // bare, a dot after its mark, its line joining the next one tied, right under
}

// activityStops: the tab's stops, one per comment. seen: my last look at
// the row, what came after it is new. open: the id of the resolved thread or
// hidden comment shown in full.
func activityStops(d *detail, width int, now, seen time.Time, open string) ([]string, []stop) {
	inner := max(width-4, 1)
	group := 0
	threads := unfolded(d.Threads, open)
	withThread := func(lines []string, stops []stop, t thread) ([]string, []stop) {
		at, s := threadLinesStops(t, inner, now, seen)
		return append(lines, at...), append(stops, grouped(shifted(s, len(lines)), &group)...)
	}
	byReview := map[string][]thread{}
	for _, t := range threads {
		byReview[t.Review] = append(byReview[t.Review], t)
	}
	var cards []card
	known := map[string]bool{}
	for _, r := range d.Reviews {
		known[r.ID] = true
		threads := byReview[r.ID]
		body := cleanBody(r.Body)
		if len(threads) == 0 && body == "" && r.State == "COMMENTED" {
			continue
		}
		lines := []string{ui.Cut(ackedHead(headReactions(saidHead(r.Author, r.Bot, r.State, r.At, now, inner), r.Reactions), r.Acked, inner)+newSince(r.At, seen, r.Mine), inner)}
		if body != "" {
			lines = append(append(lines, cardRule), ui.Markdown(body, inner, theme.Plain())...)
		}
		// A stop on it even with no body: still one to hide, react to or
		// acknowledge.
		stops := grouped([]stop{saidStop(r.ID, r.Author, r.State, r.Body, r.URL, r.Bot, r.Mine, r.At, 0, len(lines))}, &group)
		for _, t := range openFirst(threads) {
			lines, stops = withThread(append(lines, cardRule), stops, t)
		}
		cards = append(cards, card{at: r.At, lines: lines, stops: stops, ok: r.State == "APPROVED"})
	}
	// mine: my pending review, not listed, its threads in one card.
	var mine []thread
	for id, threads := range byReview {
		if !known[id] && len(threads) > 0 && threads[0].Draft {
			known[id] = true
			mine = append(mine, threads...)
		}
	}
	if len(mine) > 0 {
		slices.SortStableFunc(mine, func(a, b thread) int { return a.At.Compare(b.At) })
		lines := []string{ui.Cut(theme.Accent.Render(glyphs.DraftComment+" ")+" "+authorName(mine[0].Author, false)+" "+
			theme.Accent.Render("pending review")+theme.Dim.Render(" · only you see it, until submitted on GitHub"), inner)}
		var stops []stop
		for _, t := range mine {
			lines, stops = withThread(append(lines, cardRule), stops, t)
		}
		cards = append(cards, card{at: now, lines: lines, mine: true, stops: stops})
	}
	for id, threads := range byReview {
		if known[id] {
			continue
		}
		for _, t := range threads {
			lines, stops := withThread(nil, nil, t)
			cards = append(cards, card{at: t.At, lines: lines, stops: stops})
		}
	}
	for _, h := range d.Hidden {
		if h.Quiet && h.Hidden == "" && cleanBody(h.Body) == "" {
			continue
		}
		lines := hiddenLines(h, h.ID != "" && h.ID == open, now, inner)
		at := hiddenStop(h)
		at.to = len(lines)
		cards = append(cards, card{at: h.At, lines: lines, stops: grouped([]stop{at}, &group), ok: h.State == "APPROVED"})
	}
	for _, c := range d.Comments {
		body := cleanBody(c.Body)
		if body == "" {
			continue
		}
		lines := saidLines(said{c.Author, "", body, c.Bot, c.At}, inner, now, math.MaxInt)
		lines[0] = ui.Cut(ackedHead(headReactions(lines[0], c.Reactions), c.Acked, inner)+newSince(c.At, seen, c.Mine), inner)
		if c.Sending {
			lines = append([]string{theme.Dim.Render(glyphs.Sending + " sending…")}, allDimmed(lines[1:])...)
		}
		lines = slices.Insert(lines, 1, cardRule)
		at := saidStop(c.ID, c.Author, "", c.Body, c.URL, c.Bot, c.Mine, c.At, 0, len(lines))
		cards = append(cards, card{at: c.At, lines: lines, stops: grouped([]stop{at}, &group), dash: c.Sending})
	}
	cards = append(cards, pushCards(d.History, inner, now)...)
	slices.SortStableFunc(cards, func(a, b card) int {
		if a.mine != b.mine {
			return b2i(a.mine) - b2i(b.mine)
		}
		return a.at.Compare(b.at)
	})
	cards = joinPushes(cards, inner, now)
	if len(cards) == 0 {
		return emptyCard(glyphs.Comment, "No comments", width), nil
	}
	return drawnCards(cards, width)
}

func drawnCards(cards []card, width int) (out []string, stops []stop) {
	for i, c := range cards {
		if c.bare {
			after, before := c.tied && i > 0 && cards[i-1].tied, c.tied && i+1 < len(cards) && cards[i+1].tied
			if !after && i > 0 && cards[i-1].bare { // no borders to part them
				out = append(out, "")
			}
			lead := "  " // in line with the boxes' text
			if c.tied {
				dot := map[[2]bool]string{{false, false}: glyphs.Bullet, {false, true}: glyphs.BulletTie, {true, false}: glyphs.BulletLast, {true, true}: glyphs.BulletOn}
				lead += c.mark + " " + theme.CardLine.Render(dot[[2]bool{after, before}]) + " "
			}
			for _, l := range c.lines {
				out = append(out, lead+l)
			}
			continue
		}
		stops = append(stops, boxed(c.stops, len(out))...)
		line := theme.CardLine
		if c.ok {
			line = theme.Green.Faint(true)
		}
		box := cardBoxIn(c.lines, width, line)
		if c.dash {
			box = dashedBox(box)
		}
		out = append(out, box...)
	}
	if n := len(cards); n > 0 && cards[n-1].bare { // no border to part it from what's under the pane
		out = append(out, "")
	}
	return out, stops
}

func dashedBox(box []string) []string {
	out := make([]string, len(box))
	dash := strings.NewReplacer("─", "┄", "│", "┆")
	for i, l := range box {
		width := ui.Width(l)
		if plain := ansi.Strip(l); strings.HasPrefix(plain, "╭") || strings.HasPrefix(plain, "╰") || isRule(plain) {
			out[i] = dash.Replace(l)
			continue
		}
		out[i] = dash.Replace(ansi.Cut(l, 0, 1)) + ansi.Cut(l, 1, width-1) + dash.Replace(ansi.Cut(l, width-1, width))
	}
	return out
}

// eventCard: what happened, not said: a line, unboxed, what it's made of as
// branches under its mark (a glyph or a dot, the space after it too)
func eventCard(mark, said string, at time.Time, under []string, inner int, now time.Time) card {
	c := card{at: at, bare: true, lines: []string{ui.Cut(mark+said+theme.Dim.Render(since(at, now)), inner)}}
	for i, l := range under {
		mark := glyphs.LinkTee
		if i == len(under)-1 {
			mark = glyphs.LinkLast
		}
		c.lines = append(c.lines, ui.Cut(theme.CardLine.Render(mark+glyphs.BulletEnd)+" "+l, inner))
	}
	return c
}

// pushGap: commits further apart than this are told apart. GitHub tells no
// push's time, only the commits'.
const pushGap = 10 * time.Minute

// pushCards: no stops: nothing to answer.
func pushCards(history []pushed, inner int, now time.Time) []card {
	var cards []card
	var run []pushed
	flush := func() {
		if len(run) == 0 {
			return
		}
		cards = append(cards, runsCard([][]pushed{run}, inner, now))
		run = nil
	}
	for i := 0; i < len(history); i++ {
		if end := forcedBy(history, i); end >= 0 {
			flush()
			h := history[end]
			cards = append(cards, pushCard(h.Author, theme.Dim.Render("force-pushed ")+h.Before+theme.Dim.Render(" → ")+h.Oid, h.At, history[i:end], false, inner, now))
			i = end
			continue
		}
		h := history[i]
		if len(run) > 0 && (run[0].Author != h.Author || h.At.Sub(run[len(run)-1].At) > pushGap) {
			flush()
		}
		run = append(run, h)
	}
	flush()
	return cards
}

// joinPushes: one event for an author's pushes with nothing between them
func joinPushes(cards []card, inner int, now time.Time) []card {
	var out []card
	for _, c := range cards {
		if n := len(out) - 1; n >= 0 && c.runs != nil && out[n].runs != nil && out[n].runs[0][0].Author == c.runs[0][0].Author {
			out[n] = runsCard(append(out[n].runs, c.runs...), inner, now)
			continue
		}
		out = append(out, c)
	}
	return out
}

// runsCard: a single push's time in its head, several ones' on each commit
func runsCard(runs [][]pushed, inner int, now time.Time) card {
	commits := slices.Concat(runs...)
	said := "pushed a commit"
	if len(commits) > 1 {
		said = fmt.Sprintf("pushed %d commits", len(commits))
	}
	last := commits[len(commits)-1]
	c := pushCard(last.Author, theme.Dim.Render(said), last.At, commits, len(runs) > 1, inner, now)
	c.runs = runs
	return c
}

// pushCard: spread: when on each commit, its title cut before that
func pushCard(author, said string, at time.Time, commits []pushed, spread bool, inner int, now time.Time) card {
	room := inner - ui.Width(glyphs.LinkTee+glyphs.BulletEnd+" ")
	var under []string
	for _, p := range commits {
		line := theme.Dim.Render(p.Oid) + " " + theme.Past.Render(p.Headline)
		if spread {
			when := theme.Dim.Render(since(p.At, now))
			line = ui.Cut(line, room-ui.Width(when)) + when
		}
		under = append(under, line)
	}
	dot, told := glyphs.Bullet, at
	if len(under) > 0 {
		dot = glyphs.BulletTie
	}
	if spread {
		told = time.Time{}
	}
	c := eventCard(theme.CardLine.Render(dot+" "), authorName(author, false)+" "+said, told, under, inner, now)
	c.at = at
	return c
}

// forcedBy: the force-push that brought the commits from history[from] on,
// itself if it's one; -1: none. GitHub lists them before it, the last its new
// head, and drops those a later one replaced. Whoever their authors: a rebase
// keeps them, but commits anew, all at once.
func forcedBy(history []pushed, from int) int {
	for i := from; i < len(history); i++ {
		switch h := history[i]; {
		case h.Kind == "force" && (i == from || history[i-1].Oid == h.Oid):
			return i
		case h.Kind == "force", i > from && h.At.Sub(history[i-1].At) > pushGap:
			return -1
		}
	}
	return -1
}

// beginsMin: a first line shorter than this (a bot's "Suggestion [Backend
// Testing]") tells too little: the next one with it
const beginsMin = 40

// begins: how a folded comment begins, after what's told of it: " · <its first
// line>"; "" nothing said
func begins(body string) string {
	said := ""
	for _, l := range ui.Markdown(cleanBody(body), 1000, theme.Plain()) { // unwrapped: cut by who shows it
		if l = strings.TrimSpace(ansi.Strip(l)); l == "" || strings.Trim(l, "─") == "" {
			continue
		}
		if said = strings.TrimSpace(said + " " + l); ui.Width(said) >= beginsMin {
			break
		}
	}
	if said == "" {
		return ""
	}
	return " · " + said
}

// hiddenHead: a hidden or quiet review or comment's head, dimmed, with why
// it's hidden; folded, with how it begins, but for what's hidden not to be
// read. An approval still tells whose at a glance: its glyph and name lit
func hiddenHead(h review, open bool, now time.Time, width int) string {
	head := ansi.Strip(saidHead(h.Author, h.Bot, h.State, h.At, now, width))
	if h.Hidden != "" {
		head += " · hidden (" + h.Hidden + ")"
	}
	if !open && h.Hidden != "spam" && h.Hidden != "abuse" {
		head += begins(h.Body)
	}
	if h.State == "APPROVED" {
		f := reviewFaces[h.State]
		name := cmp.Or(h.Author, "someone")
		if _, rest, ok := strings.Cut(head, name); ok {
			return ui.Cut(f.style.Render(f.glyph+" ")+" "+authorName(name, h.Bot)+theme.Dim.Render(rest), width)
		}
	}
	return ui.Cut(theme.Dim.Render(head), width)
}

func hiddenLines(h review, open bool, now time.Time, width int) []string {
	lines := []string{hiddenHead(h, open, now, width)}
	if body := cleanBody(h.Body); open && body != "" {
		lines = append(append(lines, cardRule), ui.Markdown(body, width, theme.Plain())...)
	}
	return lines
}

func openFirst(threads []thread) []thread {
	out := slices.Clone(threads)
	slices.SortStableFunc(out, func(a, b thread) int { return b2i(a.Resolved) - b2i(b.Resolved) })
	return out
}

// said: a review's summary or a comment (State ""), shown as a card here and
// in the merge queue's dialog.
type said struct {
	Author, State, Body string
	Bot                 bool
	At                  time.Time
}

func saidLines(s said, width int, now time.Time, n int) []string {
	lines := []string{saidHead(s.Author, s.Bot, s.State, s.At, now, width)}
	if body := cleanBody(s.Body); body != "" {
		lines = append(lines, clipped(ui.Markdown(body, width, theme.Plain()), n)...)
	}
	return lines
}

// saidHead: a review's first line; a comment's state "" reads "commented".
func saidHead(author string, bot bool, state string, at, now time.Time, width int) string {
	f, ok := reviewFaces[state]
	switch {
	case state == "":
		f = face{glyphs.Comment, theme.Dim, "commented"}
	case !ok:
		f = face{glyphs.Comment, theme.Dim, lower(state)}
	case state == "COMMENTED":
		f.word = "reviewed"
	}
	head := f.style.Render(f.glyph+" ") + " " + authorName(author, bot) + " " + f.style.Render(f.word) + theme.Dim.Render(since(at, now))
	return ui.Cut(head, width)
}

func ackedHead(head string, acked bool, width int) string {
	if !acked {
		return head
	}
	return ui.Cut(head+theme.Dim.Render(" · "+glyphs.Checked+" acknowledged"), width)
}

// threadLinesStops: a resolved thread is one line; an open one shows its
// code and comments in full, a stop on each.
func threadLinesStops(t thread, width int, now, seen time.Time) ([]string, []stop) {
	where := threadWhere(t)
	if t.Resolved && !t.Unfolded {
		state := "resolved"
		if t.Outdated {
			state += " · outdated"
		}
		if n := t.Replies + 1; n > 1 {
			state += fmt.Sprintf(" · %d comments", n)
		}
		at := threadStop(t, 0, 0, 1, 0, 0)
		at.full = true
		said, room := begins(t.Body), width-ui.Width(state)-2
		if said != "" { // a long path leaves it half the line
			room = min(room, max(width/2-ui.Width(state)-2, room-ui.Width(said)))
		}
		return []string{ui.Cut(theme.Dim.Render(ui.CutLeft(where, max(room, 1))+"  "+state+said), width)}, []stop{at}
	}
	return threadWithCodeStops(t, width, now, seen)
}

// remark: a thread's comment, ruled apart in its card. A first comment's
// head is "": the thread's state is told instead.
type remark struct {
	head  string
	lines []string
}

// threadTalk: a remark per comment of t, its first and its replies. more:
// the replies left on GitHub, "" for none.
func threadTalk(t thread, code []ui.DiffLine, width int, now, seen time.Time) (talk []remark, more string) {
	at := ui.CodeAt{File: t.Path}
	if t.Side != "LEFT" {
		var commented []string
		for _, l := range code {
			if l.Mark && l.Sign != '-' {
				commented = append(commented, l.Text)
			}
		}
		at.Lines = strings.Join(commented, "\n")
	}
	talk = append(talk, remark{lines: ui.MarkdownIn(cleanBody(t.Body), at, width, theme.Plain())})
	for _, c := range t.Comments {
		head := headReactions(theme.Dim.Render(glyphs.Reply+" ")+authorName(c.Author, c.Bot)+theme.Dim.Render(since(c.At, now)), c.Reactions) + newSince(c.At, seen, c.Mine)
		said := ui.MarkdownIn(cleanBody(c.Body), at, width, theme.Plain())
		switch {
		case c.Sending:
			head, said = theme.Dim.Render(glyphs.Sending+" sending…"), allDimmed(said)
		case c.Draft:
			head += theme.Dim.Render(" · ") + theme.Accent.Render(glyphs.DraftComment+" draft")
		}
		talk = append(talk, remark{head, said})
	}
	if n := t.Replies - len(t.Comments); n > 0 {
		more = theme.Dim.Render(fmt.Sprintf("↳ %d more on GitHub", n))
	}
	return talk, more
}

// hunkLines: the thread's code as diff lines, numbered in its side's file,
// the commented ones marked.
func hunkLines(t thread) []ui.DiffLine {
	const before = 5
	left := t.Side == "LEFT"
	side := func(sign byte) bool { return sign != '+' && left || sign != '-' && !left }
	old, next := t.HunkOld, t.HunkNew
	var lines []ui.DiffLine
	for _, l := range t.Hunk {
		if strings.HasPrefix(l, "@@") || strings.HasPrefix(l, "\\") {
			continue
		}
		d := ui.DiffLine{Sign: ' ', Text: l}
		if l != "" && strings.ContainsRune("+- ", rune(l[0])) {
			d.Sign, d.Text = l[0], l[1:]
		}
		switch {
		case side(d.Sign) && left:
			d.Num = old
		case side(d.Sign):
			d.Num = next
		}
		if d.Sign != '+' && old > 0 {
			old++
		}
		if d.Sign != '-' && next > 0 {
			next++
		}
		lines = append(lines, d)
	}
	span := 1
	if t.Start > 0 && t.Start < t.Line {
		span = t.Line - t.Start + 1
	}
	first := len(lines)
	for i, n := len(lines)-1, 0; i >= 0 && n < span; i-- {
		lines[i].Mark, first = true, i
		if side(lines[i].Sign) {
			n++
		}
	}
	return lines[max(first-before, 0):]
}

func authorName(login string, bot bool) string {
	login = cmp.Or(login, "someone")
	if bot {
		return theme.Dim.Render(login)
	}
	return theme.Cyan.Render(login)
}

// since: " · <how long> ago", "" not known
func since(at, now time.Time) string {
	if at.IsZero() {
		return ""
	}
	return " · " + ago(at, now)
}

func clipped(lines []string, n int) []string {
	if len(lines) <= n {
		return lines
	}
	return append(lines[:n:n], theme.Dim.Render("…"))
}

// cleanBody: the body without HTML comments (bots' markers), or a bot's
// footer.
func cleanBody(s string) string {
	s = strings.TrimSpace(ui.HtmlComment.ReplaceAllString(s, ""))
	if i := strings.LastIndex(s, "\n---\n"); i >= 0 {
		tail := strings.TrimSpace(s[i+5:])
		if !strings.Contains(tail, "\n") && (strings.HasPrefix(tail, "_") || strings.HasPrefix(tail, "*")) {
			s = strings.TrimSpace(s[:i])
		}
	}
	return s
}
