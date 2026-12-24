package main

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// The Discussion tab: what was said on a pull request, as cards, so that
// GitHub is needed only for the full context around it. Each review
// submitted, its summary, then its threads (the code each is on, every
// comment); the threads of no review listed, each a card; the comments on
// the pull request, each a card; its pushes (see pushCards). Oldest first,
// the latest last (the tab shown from its end, see fromEnd), my pending
// review after all (mine to submit). Those acknowledged (e, see acknowledge): marked. A resolved thread: on a line. What rows don't count
// isn't there either (see kept in deck/github: those muted, a bot's "No
// issues found"), but for the reviews and comments hidden on GitHub:
// folded, on a line, why they are (see hiddenHead)

// card: one of the tab's, what sorts it
type card struct {
	at    time.Time
	lines []string
	mine  bool   // my pending review's: last
	stops []stop // its comments', on its lines (see stop)
	dash  bool   // mine, GitHub's answer awaited: its card dashed (see dashedBox)
}

// discussionStops: the Discussion tab, a stop on each comment (see stop):
// a review's summary, each comment of a thread, a comment, one hidden
// (seen: my previous look at its row, what came after it marked new, see
// newSince; open: a resolved thread, a hidden comment shown in full, by
// its id: comment mode's cursor on it, see talkOpen)
func discussionStops(d *detail, width int, now, seen time.Time, open string) ([]string, []stop) {
	inner := max(width-4, 1) // (see cardBox)
	group := 0
	threads := unfolded(d.Threads, open)
	// withThread: t's lines on lines (its stops on them, its group's)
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
		if len(threads) == 0 && body == "" && r.State == "COMMENTED" { // a reply in a thread, as GitHub makes it
			continue
		}
		lines := []string{cut(ackedHead(headReactions(saidHead(r.Author, r.Bot, r.State, r.At, now, inner), r.Reactions), r.Acked, inner)+newSince(r.At, seen, r.Mine), inner)}
		if body != "" { // (its head ruled off, as a comment's)
			lines = append(append(lines, cardRule), markdown(body, inner, plain())...)
		}
		// a stop on it, its head alone if it says nothing (its threads' aside:
		// still one to hide, react to, acknowledge it by)
		stops := grouped([]stop{saidStop(r.ID, r.Author, r.State, r.Body, r.URL, r.Bot, r.Mine, r.At, 0, len(lines))}, &group)
		for _, t := range openFirst(threads) { // each apart, by a rule across the card
			lines, stops = withThread(append(lines, cardRule), stops, t)
		}
		cards = append(cards, card{at: r.At, lines: lines, stops: stops})
	}
	// My pending review (not listed: only submitted ones are): its threads
	// in one card, first (mine to submit)
	var mine []thread
	for id, threads := range byReview {
		if !known[id] && len(threads) > 0 && threads[0].Draft {
			known[id] = true
			mine = append(mine, threads...)
		}
	}
	if len(mine) > 0 {
		slices.SortStableFunc(mine, func(a, b thread) int { return a.At.Compare(b.At) })
		lines := []string{cut(accent.Render(gDraftComment+" ")+" "+authorName(mine[0].Author, false)+" "+
			accent.Render("pending review")+dim.Render(" · only you see it, until submitted on GitHub"), inner)}
		var stops []stop
		for _, t := range mine {
			lines, stops = withThread(append(lines, cardRule), stops, t)
		}
		cards = append(cards, card{at: now, lines: lines, mine: true, stops: stops})
	}
	for id, threads := range byReview { // (of a review not listed: on their own)
		if known[id] {
			continue
		}
		for _, t := range threads {
			lines, stops := withThread(nil, nil, t)
			cards = append(cards, card{at: t.At, lines: lines, stops: stops})
		}
	}
	for _, h := range d.Hidden { // folded: its head, why it's hidden (its threads: on their own, as of a review not listed)
		lines := hiddenLines(h, h.ID != "" && h.ID == open, now, inner)
		at := hiddenStop(h)
		at.to = len(lines)
		cards = append(cards, card{at: h.At, lines: lines, stops: grouped([]stop{at}, &group)})
	}
	for _, c := range d.Comments {
		body := cleanBody(c.Body)
		if body == "" {
			continue
		}
		lines := saidLines(said{c.Author, "", body, c.Bot, c.At}, inner, now, math.MaxInt)
		lines[0] = cut(ackedHead(headReactions(lines[0], c.Reactions), c.Acked, inner)+newSince(c.At, seen, c.Mine), inner)
		if c.Sending { // (GitHub's answer awaited: its state alone, all of it dimmed, its card dashed, as a thread's, see sending)
			lines = append([]string{dim.Render(gSending + " sending…")}, allDimmed(lines[1:])...)
		}
		lines = slices.Insert(lines, 1, cardRule) // (its head ruled off, as a review thread's, see threadInlineStops)
		at := saidStop(c.ID, c.Author, "", c.Body, c.URL, c.Bot, c.Mine, c.At, 0, len(lines))
		cards = append(cards, card{at: c.At, lines: lines, stops: grouped([]stop{at}, &group), dash: c.Sending})
	}
	cards = append(cards, pushCards(d.History, inner, now)...)
	slices.SortStableFunc(cards, func(a, b card) int {
		if a.mine != b.mine {
			return boolInt(a.mine) - boolInt(b.mine)
		}
		return a.at.Compare(b.at)
	})
	var out []string
	var stops []stop
	for _, c := range cards {
		stops = append(stops, boxed(c.stops, len(out))...)
		box := cardBox(c.lines, width)
		if c.dash {
			box = dashedBox(box)
		}
		out = append(out, box...)
	}
	if len(out) == 0 {
		return emptyCard(gComment, "No comments", width), nil
	}
	return out, stops
}

// dashedBox: a card's lines (see cardBox), its borders dashed: its edges,
// its rules (what's between them as it is)
func dashedBox(box []string) []string {
	out := make([]string, len(box))
	dash := strings.NewReplacer("─", "┄", "│", "┆")
	for i, l := range box {
		width := w(l)
		if plain := ansi.Strip(l); strings.HasPrefix(plain, "╭") || strings.HasPrefix(plain, "╰") || isRule(plain) {
			out[i] = dash.Replace(l)
			continue
		}
		out[i] = dash.Replace(ansi.Cut(l, 0, 1)) + ansi.Cut(l, 1, width-1) + dash.Replace(ansi.Cut(l, width-1, width))
	}
	return out
}

// pushGap: commits further apart than it, by the same author, told
// apart: pushed apart (GitHub tells no push's time, only the commits')
const pushGap = 10 * time.Minute

// pushCards: a pull request's history (oldest first), its pushes as cards
// inner wide: the commits pushed together (by the same author, within
// pushGap of the one before), each on a line under who pushed them; a
// force-push on a line of its own. No stop on them (nothing said to answer)
func pushCards(history []pushed, inner int, now time.Time) []card {
	var cards []card
	var run []pushed
	flush := func() {
		if len(run) == 0 {
			return
		}
		last := run[len(run)-1]
		said := "pushed a commit"
		if len(run) > 1 {
			said = fmt.Sprintf("pushed %d commits", len(run))
		}
		lines := []string{cut(dim.Render(gCommit+" ")+" "+authorName(last.Author, false)+" "+dim.Render(said)+dim.Render(since(last.At, now)), inner), cardRule}
		for _, c := range run {
			lines = append(lines, cut(dim.Render(c.Oid)+"  "+c.Headline, inner))
		}
		cards, run = append(cards, card{at: last.At, lines: lines}), nil
	}
	for _, h := range history {
		if h.Kind == "force" {
			flush()
			line := dim.Render(gForcePush+" ") + " " + authorName(h.Author, false) + " " + dim.Render("force-pushed ") + h.Before + dim.Render(" → ") + h.Oid + dim.Render(since(h.At, now))
			cards = append(cards, card{at: h.At, lines: []string{cut(line, inner)}})
			continue
		}
		if len(run) > 0 && (run[0].Author != h.Author || h.At.Sub(run[len(run)-1].At) > pushGap) {
			flush()
		}
		run = append(run, h)
	}
	flush()
	return cards
}

// hiddenHead: a review or comment hidden on GitHub, folded: its head
// dimmed, why it's hidden after it (its body not shown)
func hiddenHead(h review, now time.Time, width int) string {
	head := ansi.Strip(saidHead(h.Author, h.Bot, h.State, h.At, now, width))
	return cut(dim.Render(head+" · hidden ("+h.Hidden+")"), width)
}

// hiddenLines: h's lines: its head; open (the cursor on it, the search in
// it): its text too
func hiddenLines(h review, open bool, now time.Time, width int) []string {
	lines := []string{hiddenHead(h, now, width)}
	if body := cleanBody(h.Body); open && body != "" {
		lines = append(append(lines, cardRule), markdown(body, width, plain())...)
	}
	return lines
}

// openFirst: threads, the open ones first, as they came otherwise
func openFirst(threads []thread) []thread {
	out := slices.Clone(threads)
	slices.SortStableFunc(out, func(a, b thread) int { return boolInt(a.Resolved) - boolInt(b.Resolved) })
	return out
}

// said: a review's summary or a comment (State ""), as a card tells it
// (see saidLines): here, in the merge queue's dialog (see concerns)
type said struct {
	Author, State, Body string
	Bot                 bool
	At                  time.Time
}

// saidLines: what was said, a card's lines: its head (see saidHead), its
// body (at most n lines)
func saidLines(s said, width int, now time.Time, n int) []string {
	lines := []string{saidHead(s.Author, s.Bot, s.State, s.At, now, width)}
	if body := cleanBody(s.Body); body != "" {
		lines = append(lines, clipped(markdown(body, width, plain()), n)...)
	}
	return lines
}

// saidHead: a review's first line (its state's glyph, who, its state's
// word, how long ago), a comment's (state "": "commented")
func saidHead(author string, bot bool, state string, at, now time.Time, width int) string {
	f, ok := reviewFaces[state]
	switch {
	case state == "":
		f = face{gComment, dim, "commented"}
	case !ok:
		f = face{gComment, dim, lower(state)}
	case state == "COMMENTED":
		f.word = "reviewed"
	}
	head := f.style.Render(f.glyph+" ") + " " + authorName(author, bot) + " " + f.style.Render(f.word) + dim.Render(since(at, now))
	return cut(head, width)
}

// ackedHead: a card's head, " · acknowledged" after it (acked: see
// acknowledge)
func ackedHead(head string, acked bool, width int) string {
	if !acked {
		return head
	}
	return cut(head+dim.Render(" · "+gChecked+" acknowledged"), width)
}

// threadLinesStops: a thread, resolved on a line (where, resolved, how many
// comments); open: as the Code tab shows it (see threadWithCodeStops): where,
// the code it's on (see hunkLines), its state and author, its comments in
// full (a suggestion's as a diff of the lines commented), a bar along it
// A stop on each of its comments (a resolved one's: its line)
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
		return []string{dim.Render(cutLeft(where, max(width-w(state)-2, 1)) + "  " + state)}, []stop{at}
	}
	return threadWithCodeStops(t, width, now, seen) // (as the Code tab shows those its cards can't place)
}

// remark: a comment of a thread, as threadInlineStops draws it, ruled apart
// from the others in its card: its head (its author, when: "" for the first, the thread's state
// told instead), its lines
type remark struct {
	head  string
	lines []string
}

// threadTalk: what's said in t, a remark each: its first comment, its
// replies; those left on GitHub, told (more: "" none); code: the lines it's
// on (its suggestions' code, see markdownIn)
func threadTalk(t thread, code []diffLine, width int, now, seen time.Time) (talk []remark, more string) {
	at := codeAt{file: t.Path}
	if t.Side != "LEFT" { // (a suggestion: of the new file's lines)
		var commented []string
		for _, l := range code {
			if l.mark && l.sign != '-' {
				commented = append(commented, l.text)
			}
		}
		at.lines = strings.Join(commented, "\n")
	}
	talk = append(talk, remark{lines: markdownIn(cleanBody(t.Body), at, width, plain())}) // (its head, its reactions: see threadInlineStops)
	for _, c := range t.Comments {
		head := headReactions(dim.Render(gReply+" ")+authorName(c.Author, c.Bot)+dim.Render(since(c.At, now)), c.Reactions) + newSince(c.At, seen, c.Mine)
		said := markdownIn(cleanBody(c.Body), at, width, plain())
		switch {
		case c.Sending: // (edited here, GitHub's answer awaited: its state alone, as a thread's, all of it dimmed, see sending)
			head, said = dim.Render(gSending+" sending…"), allDimmed(said)
		case c.Draft:
			head += dim.Render(" · ") + accent.Render(gDraftComment+" draft")
		}
		talk = append(talk, remark{head, said})
	}
	if n := t.Replies - len(t.Comments); n > 0 {
		more = dim.Render(fmt.Sprintf("↳ %d more on GitHub", n))
	}
	return talk, more
}

// hunkLines: the code a thread is on, as a diff's lines (see diffBlock):
// numbered as its side's file (the new one's, the old one's on LEFT, see
// HunkNew, HunkOld), those commented marked (its last ones, Start to Line
// on its side); a few before the first of them
func hunkLines(t thread) []diffLine {
	const before = 5
	left := t.Side == "LEFT"
	side := func(sign byte) bool { return sign != '+' && left || sign != '-' && !left } // (a line of its side's file)
	old, next := t.HunkOld, t.HunkNew
	var lines []diffLine
	for _, l := range t.Hunk {
		if strings.HasPrefix(l, "@@") || strings.HasPrefix(l, "\\") { // (its header, "\ No newline at end of file")
			continue
		}
		d := diffLine{sign: ' ', text: l}
		if l != "" && strings.ContainsRune("+- ", rune(l[0])) {
			d.sign, d.text = l[0], l[1:]
		}
		switch {
		case side(d.sign) && left:
			d.num = old
		case side(d.sign):
			d.num = next
		}
		if d.sign != '+' && old > 0 {
			old++
		}
		if d.sign != '-' && next > 0 {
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
		lines[i].mark, first = true, i
		if side(lines[i].sign) {
			n++
		}
	}
	return lines[max(first-before, 0):]
}

// authorName: who, a bot's dimmed
func authorName(login string, bot bool) string {
	login = cmp.Or(login, "someone")
	if bot {
		return dim.Render(login)
	}
	return cyan.Render(login)
}

// since: " · <how long> ago" (see ago), "" not known
func since(at, now time.Time) string {
	if at.IsZero() {
		return ""
	}
	return " · " + ago(at, now)
}

// clipped: lines, at most n, an ellipsis for those left out
func clipped(lines []string, n int) []string {
	if len(lines) <= n {
		return lines
	}
	return append(lines[:n:n], dim.Render("…"))
}

// cleanBody: a body, its HTML comments (bots' markers) left out, and a bot's
// footer (an italic paragraph after a last rule: "Was this review
// helpful?"), trimmed
func cleanBody(s string) string {
	s = strings.TrimSpace(htmlComment.ReplaceAllString(s, ""))
	if i := strings.LastIndex(s, "\n---\n"); i >= 0 {
		tail := strings.TrimSpace(s[i+5:])
		if !strings.Contains(tail, "\n") && (strings.HasPrefix(tail, "_") || strings.HasPrefix(tail, "*")) {
			s = strings.TrimSpace(s[:i])
		}
	}
	return s
}
