package main

import (
	"slices"

	"deck/board"
)

// The detail pane's tabs, in the order the task at hand wants them: a row
// lands on its first (moved to: whatever was looked at before, see
// landTab), ctrl+n walks them. The tab chosen holds on that row, its
// pills reordering under it as it changes, until the cursor leaves it

// tabOrder: r's tabs, in order. Its Agent tab first (when it has something
// to show), its Pending tab (something in it, see pending.go), then:
//   - my pull request's (Iterate, Shipping): Checks, Discussion, Code,
//     Description, those needing me first (see checksNeedMe, talkWaits)
//   - one I review: Description, Discussion, Code, Checks; Discussion
//     first when a thread of mine waits on me; a bot's: Checks, Code,
//     Description, Discussion
//   - a ticket's: Ticket, Discussion (first when a comment waits on me),
//     its agent's Code; an issue's: Issue, its agent's Code
//   - local work's: its Code
func (m *model) tabOrder(r *board.Row) []int {
	if r == nil {
		return nil
	}
	var out []int
	if m.agentTabShown(r) {
		out = append(out, tabAgent)
	}
	if m.pendingShown(r) { // (right after its agent's: its work, not pushed yet)
		out = append(out, tabPending)
	}
	code := func() []int { // (its agent's work: something in it, see codeShown)
		if m.codeShown(r) {
			return []int{tabDiff}
		}
		return nil
	}
	switch p := detailRow(r); {
	case r.Issue != nil: // (its Issue tab: tabChecks, see issuePane)
		return append(append(out, tabChecks), code()...)
	case r.Ticket != nil: // (its Ticket tab: tabChecks, see ticketPane)
		talk := []int{tabChecks, tabDiscussion}
		if d := m.tickets[r.Ticket.ID]; d != nil && ticketTalkWaits(d) {
			talk = []int{tabDiscussion, tabChecks}
		}
		return append(append(out, talk...), code()...)
	case noPR(r):
		return append(out, code()...)
	case p.Group == board.Review && p.Bot:
		return append(out, tabChecks, tabDiff, tabDescription, tabDiscussion)
	case p.Group == board.Review:
		if d := m.details[detailKey(r)]; d != nil && talkWaits(d, true) {
			return append(out, tabDiscussion, tabDescription, tabDiff, tabChecks)
		}
		return append(out, tabDescription, tabDiscussion, tabDiff, tabChecks)
	}
	// Mine: those needing me first (failing checks first), the rest after
	order := []int{tabChecks, tabDiscussion, tabDiff, tabDescription}
	var first []int
	if checksNeedMe(detailRow(r)) {
		first = append(first, tabChecks)
	}
	if d := m.details[detailKey(r)]; d != nil && talkWaits(d, false) {
		first = append(first, tabDiscussion)
	}
	out = append(out, first...)
	for _, t := range order {
		if !slices.Contains(first, t) {
			out = append(out, t)
		}
	}
	return out
}

// landTab: the tab r opens on, moved to: its first (an agent on it: its
// Agent tab, see tabOrder). -1: no tab at all
func (m *model) landTab(r *board.Row) int {
	if order := m.tabOrder(r); len(order) > 0 {
		return order[0]
	}
	return -1
}

// checksNeedMe: whether my pull request's checks need me: one failed (its
// merge queue's too), or a conflict holds its merge
func checksNeedMe(r *board.Row) bool {
	return slices.ContainsFunc(r.Reasons, func(s string) bool { return s == "ci" || s == "conflict" || s == "queue" })
}

// talkWaits: whether a pull request's discussion waits on me: a thread
// unresolved, its last word not mine (one I review: a thread I took part
// in); mine, a comment on it too, past my last (acknowledged: not)
func talkWaits(d *detail, review bool) bool {
	for _, t := range d.Threads {
		if t.Resolved {
			continue
		}
		mine, last := t.Mine, t.Mine
		for _, c := range t.Comments {
			mine, last = mine || c.Mine, c.Mine
		}
		if !last && (!review || mine) {
			return true
		}
	}
	if review {
		return false
	}
	for _, c := range slices.Backward(d.Comments) {
		if c.Mine {
			break
		}
		if !c.Acked {
			return true
		}
	}
	return false
}

// ticketTalkWaits: whether a ticket's discussion waits on me: a thread
// unresolved, its last word not mine
func ticketTalkWaits(d *ticketDetail) bool {
	last := map[string]ticketComment{} // by thread (its first comment's id)
	resolved := map[string]bool{}
	for _, c := range d.Comments {
		id := c.ID
		if c.ParentID != "" {
			id = c.ParentID
		} else {
			resolved[id] = c.ResolvedAt != nil
		}
		if l, ok := last[id]; !ok || !c.CreatedAt.Before(l.CreatedAt) {
			last[id] = c
		}
	}
	for id, c := range last {
		if !resolved[id] && !c.Mine {
			return true
		}
	}
	return false
}
