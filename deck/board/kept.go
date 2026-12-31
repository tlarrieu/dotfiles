package board

import (
	"maps"
	"slices"
	"strings"

	"deck/source"
)

// kept: a pull request just reviewed, as last listed: GitHub asks me no more,
// its trackers drop it and its tickets, its row stays a while with all that
// hangs from it
type kept struct {
	rec     source.Record
	at      int // among the reviews
	bench   bool
	tickets []source.Record
	links   []string
	linked  bool // links told
}

// Keep: pr (owner/repo#number) built as long as it isn't let go, once no
// longer listed. bench: it was there. Never waits on a load
func (l *Loader) Keep(pr string, bench bool) {
	l.keepMu.Lock()
	defer l.keepMu.Unlock()
	if k, ok := keptOf(l.last, pr); ok {
		if l.kept == nil {
			l.kept = map[string]kept{}
		}
		k.bench = bench
		l.kept[pr] = k
	}
}

func (l *Loader) LetGo(pr string) {
	l.keepMu.Lock()
	defer l.keepMu.Unlock()
	delete(l.kept, pr)
}

func keptOf(in Inputs, pr string) (k kept, ok bool) {
	k.at = reviewAt(in.Reviews, pr)
	if k.at < 0 {
		return k, false
	}
	k.rec = in.Reviews[k.at]
	k.links, k.linked = in.Links[pr]
	ids := ticketsNamed(in.Links, pr, k.rec.Get("branch")+" "+k.rec.Get("title"), attachedTo(in.Tickets)[pr])
	for _, t := range in.Tickets {
		if slices.Contains(ids, strings.ToUpper(t.Get("id"))) {
			k.tickets = append(k.tickets, t)
		}
	}
	return k, true
}

func reviewAt(recs []source.Record, pr string) int {
	return slices.IndexFunc(recs, func(r source.Record) bool { return prKey(r.Get("repo"), r.Get("number")) == pr })
}

// withKept: what was read, and those kept no longer in it
func (l *Loader) withKept() Inputs {
	l.keepMu.Lock()
	defer l.keepMu.Unlock()
	l.last = l.in
	in := l.in
	for _, pr := range slices.Sorted(maps.Keys(l.kept)) {
		k := l.kept[pr]
		if now, ok := keptOf(l.in, pr); ok { // listed still
			now.bench = k.bench
			l.kept[pr] = now
			continue
		}
		rec := maps.Clone(k.rec)
		rec["kept"], rec["bench"] = "yes", ifs(k.bench, "yes")
		in.Reviews = slices.Insert(slices.Clone(in.Reviews), min(k.at, len(in.Reviews)), rec)
		for _, t := range k.tickets {
			if !slices.ContainsFunc(in.Tickets, func(x source.Record) bool { return strings.EqualFold(x.Get("id"), t.Get("id")) }) {
				in.Tickets = append(slices.Clone(in.Tickets), t)
			}
		}
		if _, told := in.Links[pr]; k.linked && !told {
			links := maps.Clone(in.Links)
			if links == nil {
				links = map[string][]string{}
			}
			links[pr] = k.links
			in.Links = links
		}
	}
	return l.withClaimed(in)
}
