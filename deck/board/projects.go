package board

import (
	"slices"
	"sort"
	"strings"

	"deck/source"
)

// Space: a Linear project (mine, or one a team of mine has tickets in), or a
// team's board (its tickets in no project).
type Space struct {
	Key  string // project:<id>, team:<id>
	ID   string
	Team bool
	Name string
	// A project's status (In Progress; "": not mine); a team's: its key
	State  string
	Others bool // a project I'm no member of
	Pinned bool
	Duty   bool // on duty for it now
}

var typeRank = map[string]int{"started": 0, "unstarted": 1, "triage": 2, "backlog": 3,
	"completed": 4, "canceled": 5, "duplicate": 5}

// Sub-issues and pull requests come from linear-issues' records (known):
// linear-projects doesn't ask.
func Spaces(recs, known []source.Record, duty, pinned []string, labels Labels, home string) ([]Space, []*Row) {
	byID := map[string]source.Record{}
	for _, rec := range known {
		byID[rec.Get("id")] = rec
	}
	var spaces []Space
	at := map[string]int{}
	var tickets []*Row
	for _, rec := range recs {
		switch rec.Get("kind") {
		case "project", "team":
			s := Space{Key: rec.Get("space"), ID: rec.Get("id"), Team: rec.Get("kind") == "team", Name: dash(rec.Get("title"))}
			if s.Team {
				s.State = dash(rec.Get("team"))
			} else {
				s.State = dash(rec.Get("state"))
				s.Others = s.State == ""
			}
			at[s.Key] = len(spaces)
			spaces = append(spaces, s)
		case "ticket":
			t := ticketOf(rec)
			t.Assignee = dash(rec.Get("assignee"))
			t.Unassigned = t.Assignee == ""
			if k, ok := byID[t.ID]; ok {
				t.Done, t.Subs = subsOf(k)
				t.PRs = prsOf(k)
			}
			r := ticketRow("space:"+t.ID, Projects, t, rec)
			r.Space, r.Home = rec.Get("space"), home
			r.Elsewhere = labels.elsewhere(t.Labels)
			r.Glyphs = labels.glyphs(t.Labels)
			r.Faded = t.Assignee != "" || t.Closed() || r.Elsewhere // mine: listed only over what's up for grabs under it
			r.Italic = t.Unassigned
			Tag(r, ":linear", ":"+t.Type, t.State, ifs(t.Assignee == "me", ":mine"), ifs(t.Unassigned, ":unassigned"),
				t.Assignee, t.Team, t.Project, strings.Join(t.Labels, " "))
			tickets = append(tickets, r)
		}
	}
	spaces = OrderSpaces(spaces, tickets, duty, pinned)
	for i, s := range spaces {
		at[s.Key] = i
	}
	prio := func(p int) int {
		if p == 0 {
			return 5
		}
		return p
	}
	sort.SliceStable(tickets, func(i, j int) bool {
		a, b := tickets[i], tickets[j]
		if x, y := at[a.Space], at[b.Space]; x != y {
			return x < y
		}
		if x, y := a.Ticket.Closed(), b.Ticket.Closed(); x != y {
			return y
		}
		if a.Elsewhere != b.Elsewhere {
			return b.Elsewhere
		}
		if x, y := typeRank[a.Ticket.Type], typeRank[b.Ticket.Type]; x != y {
			return x < y
		}
		if x, y := prio(a.Ticket.Priority), prio(b.Ticket.Priority); x != y {
			return x < y
		}
		return a.Since.After(b.Since)
	})
	rowOf := map[string]*Row{}
	for _, r := range tickets {
		rowOf[r.Ticket.ID] = r
	}
	kids := map[*Row][]*Row{}
	var roots []*Row
	for _, r := range tickets {
		if p := rowOf[r.Ticket.Parent]; p != nil && p != r && p.Space == r.Space && !under(p, r, rowOf) {
			r.Child, r.Parent = true, p
			kids[p] = append(kids[p], r)
		} else {
			roots = append(roots, r)
		}
	}
	var out []*Row
	var walk func(r *Row)
	walk = func(r *Row) {
		out = append(out, r)
		for _, k := range kids[r] {
			walk(k)
		}
	}
	for _, r := range roots {
		walk(r)
	}
	return spaces, out
}

// OrderSpaces: those on duty for, then the pinned ones; names match in any
// case.
func OrderSpaces(spaces []Space, tickets []*Row, duty, pinned []string) []Space {
	spaces = slices.Clone(spaces)
	in := func(names []string, s Space) int {
		return slices.IndexFunc(names, func(n string) bool { return strings.EqualFold(n, s.Name) })
	}
	rank := func(s Space) int {
		if i := in(duty, s); i >= 0 {
			return i
		}
		if i := in(pinned, s); i >= 0 {
			return len(duty) + i
		}
		return len(duty) + len(pinned)
	}
	for i, s := range spaces {
		spaces[i].Duty, spaces[i].Pinned = in(duty, s) >= 0, in(pinned, s) >= 0
	}
	mine := map[string]int{}
	for _, r := range tickets {
		if r.Ticket != nil && r.Ticket.Assignee == "me" && !r.Ticket.Closed() {
			mine[r.Space]++
		}
	}
	sort.SliceStable(spaces, func(i, j int) bool {
		if x, y := rank(spaces[i]), rank(spaces[j]); x != y {
			return x < y
		}
		return mine[spaces[i].Key] > mine[spaces[j].Key]
	})
	return spaces
}

// under: a cycle, were r put under p
func under(p, r *Row, byID map[string]*Row) bool {
	for seen := 0; p != nil && seen < 32; seen++ {
		if p == r {
			return true
		}
		p = byID[p.Ticket.Parent]
	}
	return false
}
