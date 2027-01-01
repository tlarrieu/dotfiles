package main

import (
	"deck/pullrequest"
	"deck/ui"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"deck/board"

	tea "github.com/charmbracelet/bubbletea"
)

// On a pull request: whom its review is requested from, among its
// organization's teams and people: my teams, my teammates, the others found
// typing; never me. Those checked are asked on done; the others no more.

// reviewersMsg: partial: my teams and teammates alone, none kept yet, all
// read behind. stale: kept, read again behind.
type reviewersMsg struct {
	row            *board.Row
	org            string
	now, lines     []string
	partial, stale bool
}

const reviewersList = "reviewers"

func prRow(r *board.Row) bool {
	return r.Number != 0 && r.Repo != "" && r.Ticket == nil && r.Issue == nil
}

func prOrg(r *board.Row) string {
	org, _, _ := strings.Cut(r.Repo, "/")
	return org
}

// requestReviews: the picker opens once the requests are known: on the list
// kept, else my teams and teammates alone (all of them: some 20 seconds).
func (m *model) requestReviews(r *board.Row) tea.Cmd {
	repo, number, org := r.Repo, strconv.Itoa(r.Number), prOrg(r)
	lines, fresh := m.cachedList(reviewersList, org)
	return m.workOn(r, func() tea.Msg {
		out, err := m.sh("github_review_requests", repo, number)
		if err != nil {
			return doneMsg{note: "#" + number + ": its reviewers unknown: " + err.Error(), failed: true}
		}
		msg := reviewersMsg{row: r, org: org, now: strings.Fields(out), lines: lines, stale: lines != nil && !fresh}
		if lines == nil {
			out, err := m.sh("github_people", org, "mine")
			if err != nil {
				return doneMsg{note: "No reviewers in " + org + ": " + err.Error(), failed: true}
			}
			msg.lines, msg.partial = strings.Split(strings.TrimSpace(out), "\n"), true
		}
		return msg
	})
}

func (m *model) gotReviewers(msg reviewersMsg) tea.Cmd {
	m.release(syncKey(msg.row))
	if !m.dialogOpen(msg.row.Label() + "'s reviewers") {
		m.openReviewers(msg.row, msg.lines, msg.now)
		if msg.partial || msg.stale {
			row, now := msg.row, msg.now
			m.refillOn(reviewersList, msg.org, func(lines []string) { m.openReviewers(row, lines, now) })
		}
	}
	if msg.partial || msg.stale {
		return m.readBehind(reviewersList, msg.org)
	}
	return nil
}

// slug: a name as GitHub makes a team's slug of it.
func slug(name string) string {
	var b strings.Builder
	dash := false
	for _, c := range lower(name) {
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(c)
			dash = false
		} else {
			dash = true
		}
	}
	return b.String()
}

// openReviewers: now holds user:<login> or team:<slug> ids; those the list
// lacks (outside the organization) are added too.
func (m *model) openReviewers(r *board.Row, lines, now []string) {
	var mine, mates, others []ui.PickItem
	listed := map[string]bool{}
	for _, l := range lines {
		f := strings.Split(l, "\t") // kind (team, user), id, name, whose (mine, me, teammate, -), bot (else -)
		if len(f) < 4 || f[1] == "" || f[3] == "me" {
			continue
		}
		id := f[0] + ":" + f[1]
		if listed[id] {
			continue
		}
		listed[id] = true
		it := ui.PickItem{Label: f[2], Value: id, Group: "People", Checked: slices.Contains(now, id)}
		switch {
		case f[0] == "team":
			it.Group = "Teams"
		case len(f) > 4 && f[4] == "bot": // deck's github.bots
			it.Group = "Bots"
		}
		switch {
		case f[2] == f[1]:
		case slug(f[2]) == lower(f[1]): // a team's slug, its name again: found by it, not shown
			it.Find = f[1]
		default:
			it.Note = f[1]
		}
		switch f[3] {
		case "mine":
			mine = append(mine, it)
		case "teammate":
			mates = append(mates, it)
		default:
			it.Rare = true
			others = append(others, it)
		}
	}
	items := slices.Concat(mine, mates, others)
	for _, id := range now {
		if !listed[id] {
			kind, name, _ := strings.Cut(id, ":")
			group := "People"
			if kind == "team" {
				group = "Teams"
			}
			items = append(items, ui.PickItem{Label: name, Value: id, Group: group, Checked: true})
		}
	}
	number := strconv.Itoa(r.Number)
	m.picker = newPicker(r, headed("reviewers on ", rowRef(r)), items, true, func(chosen []ui.PickItem) tea.Cmd {
		var to, names, added, removed, dropped []string
		for _, it := range chosen {
			to = append(to, it.Value)
			if !slices.Contains(now, it.Value) {
				added, names = append(added, it.Value), append(names, it.Label)
			}
		}
		for _, it := range items {
			if slices.Contains(now, it.Value) && !slices.Contains(to, it.Value) {
				removed, dropped = append(removed, it.Value), append(dropped, it.Label)
			}
		}
		if len(added) == 0 && len(removed) == 0 {
			return nil
		}
		done := "review no longer requested from " + strings.Join(dropped, ", ")
		if len(names) > 0 {
			done = "review requested from " + strings.Join(names, ", ")
		}
		repo, tracker := r.Repo, reviewTracker(r)
		touched, undo := m.requestNow(r, items, added, removed)
		return m.workOn(r, func() tea.Msg {
			if _, err := m.sh("github_request_reviews", repo, number, strings.Join(added, ","), strings.Join(removed, ",")); err != nil {
				return doneMsg{note: "#" + number + ": reviews not requested: " + err.Error(), failed: true, undo: undo, touched: touched}
			}
			return doneMsg{note: "#" + number + ": " + done, rerun: []string{tracker}, touched: touched}
		})
	})
}

// requestNow: shown on its Overview tab before GitHub takes it. touched: its
// details' key; "": not there
func (m *model) requestNow(r *board.Row, items []ui.PickItem, added, removed []string) (touched string, undo func()) {
	key := detailKey(r)
	d := m.details[key]
	if d == nil || !d.has() {
		return "", nil
	}
	undo = d.keep()
	for _, it := range items {
		kind, name, _ := strings.Cut(it.Value, ":")
		team := kind == "team"
		if team {
			name = it.Label
		}
		at := slices.IndexFunc(d.Reviewers, func(v pullrequest.Reviewer) bool { return v.Team == team && v.Name == name })
		asked := at >= 0 && (team || d.Reviewers[at].State == "REQUESTED")
		switch {
		case slices.Contains(added, it.Value) && at < 0:
			d.Reviewers = append(d.Reviewers, pullrequest.Reviewer{Name: name, Team: team, Bot: it.Group == "Bots", State: "REQUESTED"})
		case slices.Contains(added, it.Value):
			d.Reviewers[at].Again = !asked
		case slices.Contains(removed, it.Value) && asked:
			d.Reviewers = slices.Delete(d.Reviewers, at, at+1)
		case slices.Contains(removed, it.Value) && at >= 0:
			d.Reviewers[at].Again = false
		}
	}
	return m.touch(key), undo
}
