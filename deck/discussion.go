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
// the pull request, each a card. Those holding an open thread first, then
// the latest first. Those acknowledged (e, see acknowledge): marked. A resolved thread: on a line. What rows don't count
// isn't there either (see github_heard_jq: those muted, a bot's "No
// issues found"), but for the reviews and comments hidden on GitHub:
// folded, on a line, why they are (see hiddenHead)

// card: one of the tab's, what sorts it
type card struct {
	open  bool // an open thread in it
	at    time.Time
	lines []string
	mine  bool // my pending review's: first
}

// (seen: my previous look at its row, what came after it marked new, see
// newSince)
func discussionTab(d *detail, width int, now, seen time.Time) []string {
	inner := max(width-4, 1) // (see cardBox)
	byReview := map[string][]thread{}
	for _, t := range d.Threads {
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
		lines := []string{cut(ackedHead(saidHead(r.Author, r.Bot, r.State, r.At, now, inner), r.Acked, inner)+newSince(r.At, seen, r.Mine), inner)}
		if body != "" { // (its head ruled off, as a comment's)
			lines = append(append(lines, cardRule), markdown(body, inner, plain())...)
		}
		open := false
		for _, t := range openFirst(threads) { // each apart, by a rule across the card
			open = open || !t.Resolved
			lines = append(lines, cardRule)
			lines = append(lines, threadLines(t, inner, now, seen)...)
		}
		cards = append(cards, card{open, r.At, lines, false})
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
		for _, t := range mine {
			lines = append(lines, cardRule)
			lines = append(lines, threadLines(t, inner, now, seen)...)
		}
		cards = append(cards, card{true, now, lines, true})
	}
	for id, threads := range byReview { // (of a review not listed: on their own)
		if known[id] {
			continue
		}
		for _, t := range threads {
			cards = append(cards, card{!t.Resolved, t.At, threadLines(t, inner, now, seen), false})
		}
	}
	for _, h := range d.Hidden { // folded: its head, why it's hidden (its threads: on their own, as of a review not listed)
		cards = append(cards, card{false, h.At, []string{hiddenHead(h, now, inner)}, false})
	}
	for _, c := range d.Comments {
		body := cleanBody(c.Body)
		if body == "" {
			continue
		}
		lines := saidLines(said{c.Author, "", body, c.Bot, c.At}, inner, now, math.MaxInt)
		lines[0] = cut(ackedHead(lines[0], c.Acked, inner)+newSince(c.At, seen, c.Mine), inner)
		lines = slices.Insert(lines, 1, cardRule) // (its head ruled off, as a review thread's, see threadInline)
		cards = append(cards, card{false, c.At, lines, false})
	}
	slices.SortStableFunc(cards, func(a, b card) int {
		if a.mine != b.mine {
			return boolInt(b.mine) - boolInt(a.mine)
		}
		if a.open != b.open {
			return boolInt(b.open) - boolInt(a.open)
		}
		return b.at.Compare(a.at)
	})
	var out []string
	for _, c := range cards {
		out = append(out, cardBox(c.lines, width)...)
	}
	if len(out) == 0 {
		return emptyCard(gComment, "No comments", width)
	}
	return out
}

// hiddenHead: a review or comment hidden on GitHub, folded: its head
// dimmed, why it's hidden after it (its body not shown)
func hiddenHead(h review, now time.Time, width int) string {
	head := ansi.Strip(saidHead(h.Author, h.Bot, h.State, h.At, now, width))
	return cut(dim.Render(head+" · hidden ("+h.Hidden+")"), width)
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

// threadLines: a thread, resolved on a line (where, resolved, how many
// comments); open: as the Code tab shows it (see threadWithCode): where,
// the code it's on (see hunkLines), its state and author, its comments in
// full (a suggestion's as a diff of the lines commented), a bar along it
func threadLines(t thread, width int, now, seen time.Time) []string {
	where := threadWhere(t)
	if t.Resolved {
		state := "resolved"
		if t.Outdated {
			state += " · outdated"
		}
		if n := t.Replies + 1; n > 1 {
			state += fmt.Sprintf(" · %d comments", n)
		}
		return []string{dim.Render(cutLeft(where, max(width-w(state)-2, 1)) + "  " + state)}
	}
	return threadWithCode(t, width, now, seen) // (as the Code tab shows those its cards can't place)
}

// remark: a comment of a thread, as threadInline draws it, ruled apart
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
	talk = append(talk, remark{lines: markdownIn(cleanBody(t.Body), at, width, plain())})
	for _, c := range t.Comments {
		head := dim.Render(gReply+" ") + authorName(c.Author, c.Bot) + dim.Render(since(c.At, now)) + newSince(c.At, seen, c.Mine)
		if c.Draft {
			head += dim.Render(" · ") + accent.Render(gDraftComment+" draft")
		}
		talk = append(talk, remark{head, markdownIn(cleanBody(c.Body), at, width, plain())})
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
