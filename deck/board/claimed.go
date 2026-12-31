package board

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"deck/source"
)

// A ticket I just took, linear-issues not listing it yet: its record built
// in at once, as linear-issues would tell it, till it does. One I just let
// go, linear-issues listing it as mine still: its record left out, till it
// doesn't

// claimFor: how long a claim or a release holds, linear-issues never
// catching up (closed, out of its scope)
const claimFor = 10 * time.Minute

type claim struct {
	rec source.Record
	at  time.Time
}

// Claim: rec (a linear-issues record, mine) built in till linear-issues lists
// its ticket. Never waits on a load
func (l *Loader) Claim(rec source.Record) {
	l.keepMu.Lock()
	defer l.keepMu.Unlock()
	id := strings.ToUpper(rec.Get("id"))
	if l.claimed == nil {
		l.claimed = map[string]claim{}
	}
	l.claimed[id] = claim{rec: rec, at: time.Now()}
	delete(l.released, id)
}

// Unclaim: id's record no longer built in (its save failed)
func (l *Loader) Unclaim(id string) {
	l.keepMu.Lock()
	defer l.keepMu.Unlock()
	delete(l.claimed, strings.ToUpper(id))
}

// Release: id's record, mine, left out till linear-issues lists it as mine no
// more. Never waits on a load
func (l *Loader) Release(id string) {
	l.keepMu.Lock()
	defer l.keepMu.Unlock()
	id = strings.ToUpper(id)
	if l.released == nil {
		l.released = map[string]time.Time{}
	}
	l.released[id] = time.Now()
	delete(l.claimed, id)
}

// Unrelease: id's record as linear-issues tells it again (its save failed)
func (l *Loader) Unrelease(id string) {
	l.keepMu.Lock()
	defer l.keepMu.Unlock()
	delete(l.released, strings.ToUpper(id))
}

// withClaimed: in, with the tickets claimed it doesn't list, without those
// released it lists as mine still. Under keepMu
func (l *Loader) withClaimed(in Inputs) Inputs {
	for _, id := range slices.Sorted(maps.Keys(l.claimed)) {
		c := l.claimed[id]
		listed := slices.ContainsFunc(l.in.Tickets, func(x source.Record) bool { return strings.EqualFold(x.Get("id"), id) })
		if listed || in.Now.Sub(c.at) > claimFor {
			delete(l.claimed, id)
			continue
		}
		in.Tickets = append(slices.Clone(in.Tickets), c.rec)
	}
	for _, id := range slices.Sorted(maps.Keys(l.released)) {
		mine := func(x source.Record) bool {
			a := dash(x.Get("assignee"))
			return strings.EqualFold(x.Get("id"), id) && (a == "" || a == "me")
		}
		if !slices.ContainsFunc(l.in.Tickets, mine) || in.Now.Sub(l.released[id]) > claimFor {
			delete(l.released, id)
			continue
		}
		in.Tickets = slices.DeleteFunc(slices.Clone(in.Tickets), mine)
	}
	return in
}

// TicketRecord: r's ticket's record, as linear-issues tells one of mine (no
// assignee field: mine)
func TicketRecord(r *Row) source.Record {
	t := r.Ticket
	rec := source.Record{"id": t.ID, "title": t.Title, "state": t.State, "type": t.Type, "url": r.URL,
		"priority": strconv.Itoa(t.Priority), "estimate": t.Estimate, "team": t.Team, "project": t.Project,
		"parent": t.Parent, "cycle": t.Cycle, "creator": t.Creator, "delegate": t.Delegate, "labels": strings.Join(t.Labels, ",")}
	if !r.Since.IsZero() {
		rec["updated"] = strconv.FormatInt(r.Since.Unix(), 10)
	}
	if !t.Created.IsZero() {
		rec["created"] = strconv.FormatInt(t.Created.Unix(), 10)
	}
	if !t.Started.IsZero() {
		rec["started"] = strconv.FormatInt(t.Started.Unix(), 10)
	}
	if !t.Due.IsZero() {
		rec["due"] = t.Due.Format("2006-01-02")
	}
	return rec
}
