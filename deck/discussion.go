package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

// The Discussion tab: what was said on a pull request, as cards, so that
// GitHub is needed only for the full context around it. Each review
// submitted, its summary, then its threads (the code each is on, every
// comment); the threads of no review listed, each a card; the comments on
// the pull request, each a card. Those holding an open thread first, then
// the latest first. Those acknowledged (e, see acknowledge): marked. A resolved thread: on a line. What rows don't count
// isn't there either (see github_heard_jq: those muted, hidden, a bot's
// "No issues found")

// Body lines shown at most: a review's summary, a comment's
const (
	summaryLines = 8
	commentLines = 6
)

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
		lines := []string{cut(ackedHead(saidHead(r.Author, r.Bot, r.State, r.At, now, inner), r.Acked, inner)+newSince(r.At, seen), inner)}
		if body != "" {
			lines = append(lines, clipped(markdown(body, inner, plain()), summaryLines)...)
		}
		open := false
		for _, t := range openFirst(threads) { // each apart, by a rule across the card
			open = open || !t.Resolved
			lines = append(lines, cardRule)
			lines = append(lines, threadLines(t, r.Author, inner, now, seen)...)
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
			lines = append(lines, threadLines(t, t.Author, inner, now, seen)...)
		}
		cards = append(cards, card{true, now, lines, true})
	}
	for id, threads := range byReview { // (of a review not listed: on their own)
		if known[id] {
			continue
		}
		for _, t := range threads {
			cards = append(cards, card{!t.Resolved, t.At, threadLines(t, "", inner, now, seen), false})
		}
	}
	for _, c := range d.Comments {
		body := cleanBody(c.Body)
		if body == "" {
			continue
		}
		lines := saidLines(said{c.Author, "", body, c.Bot, c.At}, inner, now, summaryLines)
		lines[0] = cut(ackedHead(lines[0], c.Acked, inner)+newSince(c.At, seen), inner)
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
		return []string{dim.Render("Nothing said yet")}
	}
	return out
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
// comments); open: where, the code it's on, its comments (its first one's
// author left out when the review's, by)
func threadLines(t thread, by string, width int, now, seen time.Time) []string {
	return threadLinesN(t, by, width, now, seen, commentLines)
}

// threadLinesN: as threadLines, each comment n lines at most (a reply's
// prompt: math.MaxInt, in full)
func threadLinesN(t thread, by string, width int, now, seen time.Time, n int) []string {
	where := t.Path
	if t.Line > 0 {
		where = fmt.Sprintf("%s:%d", t.Path, t.Line)
	}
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
	state := yellow.Render(gThread + " open")
	if t.Draft {
		state = accent.Render(gDraftComment + " draft")
	}
	if t.Outdated {
		state += dim.Render(" · outdated")
	}
	out := []string{plain().Render(cutLeft(where, max(width-w(state)-2, 1))) + "  " + state}
	for _, l := range t.Hunk {
		style := dim
		switch {
		case strings.HasPrefix(l, "+"):
			style = green
		case strings.HasPrefix(l, "-"):
			style = red
		}
		out = append(out, style.Render(cut(strings.ReplaceAll(l, "\t", "  "), width)))
	}
	if t.Author != by {
		out = append(out, authorName(t.Author, false)+dim.Render(since(t.At, now))+newSince(t.At, seen))
	}
	out = append(out, clipped(markdown(cleanBody(t.Body), width, plain()), n)...)
	for _, c := range t.Comments {
		head := dim.Render("↳ ") + authorName(c.Author, c.Bot) + dim.Render(since(c.At, now)) + newSince(c.At, seen)
		if c.Draft {
			head += dim.Render(" · ") + accent.Render(gDraftComment+" draft")
		}
		out = append(out, head)
		for _, l := range clipped(markdown(cleanBody(c.Body), width-2, plain()), n) {
			out = append(out, "  "+l)
		}
	}
	if more := t.Replies - len(t.Comments); more > 0 {
		out = append(out, dim.Render(fmt.Sprintf("↳ %d more on GitHub", more)))
	}
	return out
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
