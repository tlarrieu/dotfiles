package board

import (
	"slices"
	"sort"
	"strings"

	"deck/source"
)

// Space: one of the projects' view's sections, as linear-projects lists
// them: a Linear project I'm a member of, under way, or a team of mine's
// board (its tickets in no project)
type Space struct {
	Key  string // project:<id>, team:<id>
	ID   string
	Team bool   // a team's board, else a project
	Name string // the project's, the team's
	// A project's status (In Progress); a team's: its key
	State  string
	Pinned bool // what I focus on: first (see Spaces)
}

// typeRank: a ticket's state type, in the order the projects' view shows
// them: under way first, then to do, in triage, in the backlog, then those
// closed lately (done, then canceled or duplicate)
var typeRank = map[string]int{"started": 0, "unstarted": 1, "triage": 2, "backlog": 3,
	"completed": 4, "canceled": 5, "duplicate": 5}

// Spaces: linear-projects' records as the projects' view shows them: its
// spaces (pinned ones first, as pinned lists their names, any case; then
// those with the most open tickets of mine), and their tickets' rows (in Projects): by space, then
// under way first, then by priority (none last), the latest updated
// first; a sub-issue under its parent when both are in the same space.
// Someone's faded (mine too), closed ones too, no one's in italics; none
// needing me.
// Another area's (see Labels.elsewhere): faded too, under the others still
// open (a sub-issue under its parent still), their labels' glyphs in theirs.
// Their sub-issues and pull requests as linear-issues' records (known)
// tell them, for those it lists (linear-projects doesn't ask). Their agents
// to start in my main checkout, home ("": none), as Plan's tickets
func Spaces(recs, known []source.Record, pinned []string, labels Labels, home string) ([]Space, []*Row) {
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
			r.Faded = t.Assignee != "" || t.Closed() || r.Elsewhere // someone's (mine: listed only over what's up for grabs under it, see deck's list), closed, another area's
			r.Italic = t.Unassigned
			Tag(r, ":linear", ":"+t.Type, t.State, ifs(t.Assignee == "me", ":mine"), ifs(t.Unassigned, ":unassigned"),
				t.Assignee, t.Team, t.Project, strings.Join(t.Labels, " "))
			tickets = append(tickets, r)
		}
	}
	spaces = OrderSpaces(spaces, tickets, pinned)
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
		if x, y := a.Ticket.Closed(), b.Ticket.Closed(); x != y { // (closed last, whoever's)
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
	// Sub-issues under their parent (in its space), depth first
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

// OrderSpaces: spaces pinned first (as pinned names them, any case, in its
// order; marked so), then those holding the most open tickets of mine
// among tickets (as many: as they were)
func OrderSpaces(spaces []Space, tickets []*Row, pinned []string) []Space {
	spaces = slices.Clone(spaces)
	pin := map[string]int{}
	for i, name := range pinned {
		if _, ok := pin[strings.ToLower(name)]; !ok {
			pin[strings.ToLower(name)] = i
		}
	}
	rank := func(s Space) int {
		if i, ok := pin[strings.ToLower(s.Name)]; ok {
			return i
		}
		return len(pinned)
	}
	for i := range spaces {
		spaces[i].Pinned = rank(spaces[i]) < len(pinned)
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

// under: whether p is under r already (by their parents' ids): a cycle,
// were r put under p
func under(p, r *Row, byID map[string]*Row) bool {
	for seen := 0; p != nil && seen < 32; seen++ {
		if p == r {
			return true
		}
		p = byID[p.Ticket.Parent]
	}
	return false
}
