package board

import "deck/source"

// stack: each pull request on the one listed whose branch it's based on, a
// unit with it where it nests. By branch: GitHub's own stacks tell only those
// made as such
func (b *builder) stack() {
	rows := map[string]*Row{}
	for _, r := range b.rows {
		if r.Number != 0 && !r.Child {
			rows[r.Key] = r
		}
	}
	heads := map[string]*Row{} // by repository and branch
	for _, recs := range [][]source.Record{b.in.Mine, b.in.Reviews} {
		for _, rec := range recs {
			r := rows["pr:"+prKey(rec.Get("repo"), rec.Get("number"))]
			if r == nil || !rec.Has("branch") || r.Stage == StDeploying || r.Stage == StDeployed {
				continue
			}
			if k := r.Repo + "#" + rec.Get("branch"); heads[k] == nil {
				heads[k] = r
			}
		}
	}
	for _, r := range b.rows {
		if r.Base == "" || rows[r.Key] != r {
			continue
		}
		on := heads[r.Repo+"#"+r.Base]
		for p := on; p != nil; p = p.On {
			if p == r { // based on one another: no top to draw
				on = nil
				break
			}
		}
		r.On = on
	}
	for _, r := range b.rows {
		if !r.Nests() {
			continue
		}
		from, to := b.unit[r], b.unit[r.On]
		for i, x := range b.rows {
			if b.unitOf[i] == from {
				b.unitOf[i], b.unit[x] = to, to
			}
		}
	}
}

// Nests: listed under the pull request it's on: of the same section, and not
// out of the tickets it shares with others
func (r *Row) Nests() bool {
	return r.On != nil && r.Group == r.On.Group && r.started() == r.On.started() &&
		(!r.Shares || r.Joined == r.On.Joined)
}

// started: a review on the bench, in the inbox else
func (r *Row) started() bool { return r.Group == Review && (r.Agent != "" || r.Drafts > 0 || r.Bench) }

// nested: a unit's rows, those stacked after the rows of the one they're on
func nested(rows []*Row) []*Row {
	in := map[*Row]bool{}
	for _, r := range rows {
		in[r] = true
	}
	stacked := map[*Row][]*Row{}
	over := map[*Row][]*Row{}  // each stacked one's tickets, its alone
	under := map[*Row][]*Row{} // each one's own rows, with it wherever it goes
	var heads []*Row
	for _, r := range rows {
		head := r
		for head.Child && in[head.Parent] && (head.Ticket == nil || head.Parent.Joined == nil) { // a pull request's ticket: over it
			head = head.Parent
		}
		switch {
		case head != r:
			under[head] = append(under[head], r)
		case r.Child && in[r.Parent] && !r.Parent.Shares && r.Parent.Nests() && in[r.Parent.On]:
			over[r.Parent] = append(over[r.Parent], r)
		case r.Nests() && in[r.On]:
			stacked[r.On] = append(stacked[r.On], r)
		default:
			heads = append(heads, r)
		}
	}
	if len(stacked) == 0 {
		return rows
	}
	var out []*Row
	var put func(*Row)
	put = func(r *Row) {
		for _, t := range over[r] {
			put(t)
		}
		out = append(append(out, r), under[r]...)
		for _, s := range stacked[r] {
			put(s)
		}
	}
	for _, r := range heads {
		put(r)
	}
	return out
}
