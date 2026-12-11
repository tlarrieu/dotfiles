package main

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// a on a pull request: whom its review is requested from, picked among its
// organization's teams and people (see github_people, lib/github.sh): my
// teams, my teammates, the others found typing (their name, their slug or
// login), me never (its author can't be asked); those asked checked (as
// GitHub tells it now, asked as a opens it), those checked once done
// asked, the others no more

// reviewersMsg: a pull request's review requests, and its organization's
// teams and people (partial: my teams and teammates alone, none kept yet,
// all of them read behind; stale: kept, read again behind)
type reviewersMsg struct {
	row            *board.Row
	org            string
	now, lines     []string
	partial, stale bool
}

// reviewersList: the list of an organization's teams and people (see
// listFns), by its name
const reviewersList = "reviewers"

// prRow: whether r is a pull request's (not a ticket's, an issue's)
func prRow(r *board.Row) bool {
	return r.Number != 0 && r.Repo != "" && r.Ticket == nil && r.Issue == nil
}

// prOrg: the organization of a pull request's repository
func prOrg(r *board.Row) string {
	org, _, _ := strings.Cut(r.Repo, "/")
	return org
}

// requestReviews: the picker as soon as its requests are known (half a
// second), on the list kept; none kept yet (all of them: some 20 seconds),
// on my teams and teammates alone (a second or two)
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

// slug: a name as GitHub makes a team's slug of it: lowered, each run of
// other than letters and digits a dash, none at its ends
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

// openReviewers: the picker, those asked (now: user:<login>, team:<slug>)
// checked, those the list lacks too (outside the organization, say)
func (m *model) openReviewers(r *board.Row, lines, now []string) {
	var mine, mates, others []pickItem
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
		it := pickItem{label: f[2], value: id, group: "People", checked: slices.Contains(now, id)}
		switch {
		case f[0] == "team":
			it.group = "Teams"
		case len(f) > 4 && f[4] == "bot": // (deck's github.bots)
			it.group = "Bots"
		}
		switch {
		case f[2] == f[1]:
		case slug(f[2]) == lower(f[1]): // (a team's slug, its name again: found by it, not shown)
			it.find = f[1]
		default:
			it.note = f[1]
		}
		switch f[3] {
		case "mine":
			mine = append(mine, it)
		case "teammate":
			mates = append(mates, it)
		default:
			it.rare = true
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
			items = append(items, pickItem{label: name, value: id, group: group, checked: true})
		}
	}
	number := strconv.Itoa(r.Number)
	m.picker = newPicker(r, bold.Render("#"+number)+": review requested from", items, true, func(chosen []pickItem) tea.Cmd {
		var to, names, added, removed []string
		for _, it := range chosen {
			to, names = append(to, it.value), append(names, it.label)
			if !slices.Contains(now, it.value) {
				added = append(added, it.value)
			}
		}
		for _, id := range now {
			if !slices.Contains(to, id) {
				removed = append(removed, id)
			}
		}
		if len(added) == 0 && len(removed) == 0 {
			return nil // (as it is)
		}
		done := "review requested from no one"
		if len(names) > 0 {
			done = "review requested from " + strings.Join(names, ", ")
		}
		repo, tracker := r.Repo, "merge-queue" // (mine: see board.Inputs.Mine)
		if r.Group == board.Review {
			tracker = "review-queue"
		}
		return m.workOn(r, func() tea.Msg {
			if _, err := m.sh("github_request_reviews", repo, number, strings.Join(added, ","), strings.Join(removed, ",")); err != nil {
				return doneMsg{note: "#" + number + ": reviews not requested: " + err.Error(), failed: true}
			}
			// Its row's tracker refreshed, then the Checks tab's reviewers
			// (see reviewers) fetched again
			return doneMsg{note: "#" + number + ": " + done, rerun: []string{tracker}}
		})
	})
}
