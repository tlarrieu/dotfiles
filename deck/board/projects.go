package board

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"deck/source"
)

// Space: a Linear project (mine, or one a team of mine has tickets in), or a
// team's board (its tickets in no project).
type Space struct {
	Key   string // project:<id>, team:<id>
	ID    string
	Team  bool
	Name  string
	State string // a project's status (In Progress); a team's: its key
	Teams string // a project's, comma separated
	Type  string // a project's status type: planned, started…
	// A project's: "": none, or not known yet (Progress: -1)
	Health   string
	Priority int
	Progress int       // percent
	Due      time.Time // its target date
	Lead     string    // me, or a name
	URL      string    // a team's: made from the others'; "": not known
	Said     time.Time // someone else's last word there
	Others   bool      // a project I'm no member of
	Pinned   bool
	Duty     bool   // on duty for it now
	Home     string // where an agent for it starts
	Agent    *Row   // its agent's own row, on the board
}

var typeRank = map[string]int{"started": 0, "unstarted": 1, "triage": 2, "backlog": 3,
	"completed": 4, "canceled": 5, "duplicate": 5, "trashed": 6}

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
			s := Space{Key: rec.Get("space"), ID: rec.Get("id"), Team: rec.Get("kind") == "team", Name: dash(rec.Get("title")), Home: home}
			if s.Team {
				s.State = dash(rec.Get("team"))
			} else {
				s.State, s.Type, s.Health = dash(rec.Get("state")), dash(rec.Get("type")), dash(rec.Get("health"))
				s.Priority, s.Lead, s.URL = num(rec.Get("priority")), dash(rec.Get("assignee")), dash(rec.Get("url"))
				if d, err := time.ParseInLocation("2006-01-02", rec.Get("due"), time.Local); err == nil {
					s.Due = d
				}
				s.Said = epoch(rec.Get("said"))
				if s.Progress = -1; rec.Has("progress") {
					s.Progress = num(rec.Get("progress"))
				}
				s.Teams = strings.ReplaceAll(dash(rec.Get("team")), ",", ", ")
				s.Others = rec.Get("mine") == "no"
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
			r.Faded = t.Assignee != "" && t.Assignee != "me" || t.Closed() || r.Elsewhere
			Tag(r, ":linear", ":"+t.Type, t.State, ifs(t.Assignee == "me", ":mine"), ifs(t.Unassigned, ":unassigned"),
				t.Assignee, t.Team, t.Project, strings.Join(t.Labels, " "))
			tickets = append(tickets, r)
		}
	}
	for _, rec := range recs {
		if at := workspace.FindString(rec.Get("url")); at != "" {
			for i, s := range spaces {
				if s.Team && s.State != "" {
					spaces[i].URL = at + "/team/" + s.State + "/active"
				}
			}
			break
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
		if p := rowOf[r.Ticket.Parent]; p != nil && p != r && p.Space == r.Space && !under(p, r, rowOf) &&
			(r.Ticket.Trashed() || !p.Ticket.Trashed()) { // (under one deleted: listed all the same)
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

var workspace = regexp.MustCompile(`^https://linear\.app/[^/]+`)

// Headed: each space's own row put before its tickets, the spaces in their
// order; those rows had: made again
func Headed(rows []*Row, spaces []Space) []*Row {
	var out []*Row
	in, listed := map[string][]*Row{}, map[string]bool{}
	for _, s := range spaces {
		listed[s.Key] = true
	}
	for _, r := range rows {
		switch {
		case r.Head != nil:
		case r.Group == Projects && listed[r.Space]:
			in[r.Space] = append(in[r.Space], r)
		default:
			out = append(out, r)
		}
	}
	for i := range spaces {
		s := &spaces[i]
		r := &Row{Key: s.Key, Group: Projects, Stage: StTicket, Space: s.Key, Head: s, Project: s.Name, Title: s.Name,
			URL: s.URL, Home: s.Home, Search: strings.ToLower(s.Name)}
		if a := s.Agent; a != nil { // needing me: told by its own row alone
			r.Agent, r.Session, r.Tended, r.Dir, r.Since, r.Seconds = a.Agent, a.Session, true, a.Dir, a.Since, a.Seconds
			r.Ahead, r.Unpushed, r.Changed, r.Lines = a.Ahead, a.Unpushed, a.Changed, a.Lines
			if a.Level == Stuck {
				r.Level = Stuck
			}
			r.Search += "\n:agent"
		}
		out = append(append(out, r), in[s.Key]...)
	}
	return out
}

// ProjectKey: a project's own row's, and what its agent is on
func ProjectKey(id string) string { return "project:" + id }

// staff: each project its agent's row, of those built: the one wanting me most
func staff(spaces []Space, rows []*Row, agents []source.Record) {
	on := map[string]string{}
	for _, a := range agents {
		on[a.Get("session")] = a.Get("pr")
	}
	for i := range spaces {
		s := &spaces[i]
		for _, r := range rows {
			if r.Session != "" && on[r.Session] == s.Key && (s.Agent == nil || wants[r.Agent] > wants[s.Agent.Agent]) {
				s.Agent = r
			}
		}
	}
}

// lendAgents: the agent of a ticket's own row, of those built, on its project's
// board too: its details there, and no other one started on it
func lendAgents(tickets, built []*Row) {
	own := map[string]*Row{}
	for _, r := range built {
		if r.Ticket != nil && r.Twin == nil && r.Session != "" {
			own[r.Ticket.ID] = r
		}
	}
	for _, r := range tickets {
		if o := own[r.Ticket.ID]; o != nil {
			r.Agent, r.Session, r.Tended, r.Dir = o.Agent, o.Session, true, o.Dir
		}
	}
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
