package track

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"deck/github"
	"deck/source"
)

func init() { Trackers["review-queue"] = reviewQueue }

// reviewHeader: review-queue's records' fields (see deck help review-queue)
const reviewHeader = "#at\trepo\tnumber\tauthor\tadditions\tdeletions\turl\ttitle\tci\tthreads\tcomments\tteam\tposition\tci_running\tstack\tapproved\tdrafts\tchanged"

// reviewSelection: what review-queue reads of each pull request
var reviewSelection = `state number title url additions deletions createdAt
repository { nameWithOwner }
author { login }
mergeQueueEntry { position }
` + github.CIQuery + `
` + github.StackQuery + `
` + github.ThreadsQuery + `
` + github.CommentsQuery + `
reviewRequests(first: 100) { nodes { requestedReviewer { ... on User { login } ... on Team { slug } } } }
latestOpinionatedReviews(first: 50) { nodes { author { login } state } }
latestReviews(first: 30) { nodes { author { login } submittedAt commit { oid } } }
history: commits(last: 30) { nodes { commit { oid committedDate parents { totalCount } } } }
timelineItems(itemTypes: [REVIEW_REQUESTED_EVENT, READY_FOR_REVIEW_EVENT], last: 50) {
  nodes {
    __typename
    ... on ReviewRequestedEvent { createdAt requestedReviewer { ... on User { login } ... on Team { slug } } }
    ... on ReadyForReviewEvent { createdAt }
  }
}`

// remindAfter: how long a review waits before a reminder
const remindAfter = 24 * time.Hour

// reviewQueue: the pull requests waiting on my review, in the repositories
// watched: requested from me, or from one of my teams (not while more than
// 3 of a review bot's comments are unsettled), or reviewed by me without
// approving, changed since. New requests from me notified (and
// re-requests), those waiting more than a day reminded of once (team ones:
// neither); oldest first
//
// Its usage: deck help review-queue (help/text/review-queue.txt)
func reviewQueue(t *T, args []string) int {
	dir := filepath.Join(source.StateHome(), "github", "reviews")
	t.Setup(dir, filepath.Join(dir, "queue.tsv"), filepath.Join(dir, "seen"))
	seenFile := t.File("seen")

	repos, ok := t.Repos("reviews", "Reviews not watched")
	if !ok {
		return 2
	}
	if len(args) > 0 && args[0] == "--cached" {
		return t.Cached()
	}
	if code, ok := t.Lock(); !ok {
		return code
	}
	t.Track("github")
	ctx := t.Ctx()
	c, err := github.Default()
	if err != nil {
		return t.Failed(err)
	}

	// Those requested; those I reviewed, no longer requested from me (a
	// review clears it), back once changed; my teams' slugs (the search
	// matches theirs, but a pull request lists all those requested): asked
	// at the same time
	var (
		wg                   sync.WaitGroup
		me                   string
		requested, reviewed  []github.PR
		teams                []string
		errReq, errRev, errT error
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		me, requested, errReq = c.SearchPRs(ctx, "is:pr is:open draft:false review-requested:@me -author:@me "+repos, reviewSelection)
	}()
	go func() {
		defer wg.Done()
		_, reviewed, errRev = c.SearchPRs(ctx, "is:pr is:open draft:false reviewed-by:@me -review-requested:@me -author:@me "+repos, reviewSelection)
	}()
	go func() {
		defer wg.Done()
		teams, errT = c.Teams(ctx)
	}()
	wg.Wait()
	for _, err := range []error{errReq, errRev, errT} {
		t.Complain(err)
	}
	if errReq != nil || errRev != nil || errT != nil {
		return t.Stale()
	}
	prs := requested
	for _, p := range reviewed {
		if !slices.ContainsFunc(requested, func(r github.PR) bool { return r.ID == p.ID }) {
			p.Returned = true
			prs = append(prs, p)
		}
	}

	env := github.Env()
	type row struct {
		at     int64
		line   string
		fields []string
	}
	var rows []row
	for i := range prs {
		p := &prs[i]
		if p.State != "OPEN" { // (the search lags behind, listing one merged, or closed, moments ago)
			continue
		}
		var changed *string
		if p.Returned {
			if changed = changedSince(p, me); changed == nil {
				continue
			}
		}
		var team *string
		if !p.Returned && !slices.ContainsFunc(p.ReviewRequests.Nodes, func(n struct{ RequestedReviewer *github.ReviewerNode }) bool {
			return n.RequestedReviewer != nil && deref(n.RequestedReviewer.Login) == me
		}) {
			var slugs []string
			for _, n := range p.ReviewRequests.Nodes {
				if n.RequestedReviewer != nil && n.RequestedReviewer.Slug != nil && slices.Contains(teams, *n.RequestedReviewer.Slug) {
					slugs = append(slugs, *n.RequestedReviewer.Slug)
				}
			}
			joined := strings.Join(slugs, ",")
			team = &joined
		}
		if team != nil && p.BotUnaddressed(env) > 3 {
			continue
		}
		req := p.CreatedAt
		var ready *string
		for _, n := range p.TimelineItems.Nodes {
			r := n.RequestedReviewer
			if team != nil && r != nil && slices.Contains(teams, deref(r.Slug)) || team == nil && r != nil && deref(r.Login) == me {
				req = n.CreatedAt
			}
			if n.Typename == "ReadyForReviewEvent" {
				ready = &n.CreatedAt
			}
		}
		at := req
		if p.Returned {
			at = *changed
		} else if ready != nil && *ready > at {
			at = *ready
		}
		when, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return t.Unexpected(err)
		}
		teamField := "-"
		if team != nil {
			teamField = cmp.Or(*team, "team")
		}
		position := "-"
		if p.MergeQueueEntry != nil {
			position = strconv.Itoa(p.MergeQueueEntry.Position)
		}
		approved := "-"
		if approvedBy(p, me) {
			approved = "yes"
		}
		returned := "-"
		if p.Returned {
			returned = "yes"
		}
		fields := []string{strconv.FormatInt(when.Unix(), 10), p.Repository.NameWithOwner, strconv.Itoa(p.Number),
			cmp.Or(p.Login(), "ghost"), strconv.Itoa(p.Additions), strconv.Itoa(p.Deletions), p.URL, p.Title,
			github.CI(env, p.Head()), strconv.Itoa(p.Threads(env)), strconv.Itoa(p.OpenCount(env)), teamField, position,
			github.CIRunning(env, p.Head()), p.Stack(), approved, strconv.Itoa(p.DraftCount()), returned}
		for i, f := range fields {
			fields[i] = breaks.Replace(f)
		}
		rows = append(rows, row{when.Unix(), strings.Join(fields, "\t"), fields})
	}
	rows = sortRows(rows, func(r row) string { return r.line }, "-n")

	notify := func(urgency, title, body, url string) { Notify("reviews", urgency, title, body, url, "", 0) }
	firstRun := !t.Initialized()
	now := time.Now().Unix()
	seen := Lines(seenFile)
	var keys []string
	mark := func(k string) bool {
		if slices.Contains(seen, k) {
			return false
		}
		seen = append(seen, k)
		appendLine(seenFile, k)
		return true
	}
	for _, r := range rows {
		f := r.fields
		repo, number, author, additions, deletions, url, title, team, changed := f[1], f[2], f[3], f[4], f[5], f[6], f[7], f[11], f[17]
		if team != "-" { // (team ones: listed, no more)
			continue
		}
		key := repo + "#" + number + "@" + f[0]
		keys = append(keys, key)
		waited := now - r.at
		if mark(key) && !firstRun && waited < int64(remindAfter.Seconds()) { // (first run: no flood for the backlog)
			what := "Review requested by"
			if changed == "yes" {
				what = "Changed since your review by"
			}
			notify("normal", what+" "+author, title+"\n"+repo+"#"+number+"  +"+additions+" −"+deletions, url)
		}
		if waited >= int64(remindAfter.Seconds()) && mark(key+":stale") && !firstRun {
			notify("critical", fmt.Sprintf("Review waiting for %dh", waited/3600), title+"\n"+repo+"#"+number+" by "+author, url)
		}
	}
	if firstRun {
		t.Initialize()
		if len(keys) > 0 {
			notify("normal", fmt.Sprintf("%d review(s) pending", len(keys)), "Click the panel icon to browse them",
				"https://github.com/pulls/review-requested")
		}
	}

	// Forget what left the queue, so that a re-request notifies again
	var kept []string
	for _, k := range keys {
		kept = append(kept, k, k+":stale")
	}
	KeepSeen(seenFile, kept)

	lines := []string{reviewHeader}
	for _, r := range rows {
		lines = append(lines, r.line)
	}
	if err := t.WriteCache(lines); err != nil {
		return t.Failed(err)
	}
	Emit("reviews::changed")
	t.PrintCache()
	return 0
}

// approvedBy: whether my latest opinionated review approves it
func approvedBy(p *github.PR, me string) bool {
	return slices.ContainsFunc(p.LatestOpinionatedReviews.Nodes, func(r github.Opinion) bool {
		return r.Author != nil && r.Author.Login == me && r.State == "APPROVED"
	})
}

// changedSince: one I reviewed, not approving it, changed since: commits
// after the one my latest review was on (merges of its base aside: a merge
// commit's no change of its author's), or that one gone from it (a
// force-push). When: the first of those commits' date (else my review's),
// nil when not changed (review-queue's changed_jq)
func changedSince(p *github.PR, me string) *string {
	var mine *github.ReviewOf
	for i, r := range p.LatestReviews.Nodes {
		if r.Author != nil && deref(r.Author.Login) == me {
			mine = &p.LatestReviews.Nodes[i]
		}
	}
	if mine == nil || approvedBy(p, me) {
		return nil
	}
	commits := p.History.Nodes
	at := -1
	for i, c := range commits {
		if mine.Commit != nil && c.Commit.OID == mine.Commit.OID {
			at = i
			break
		}
	}
	if at < 0 {
		return &mine.SubmittedAt
	}
	first := ""
	for _, c := range commits[at+1:] {
		if c.Commit.Parents.TotalCount < 2 && (first == "" || c.Commit.CommittedDate < first) {
			first = c.Commit.CommittedDate
		}
	}
	if first == "" {
		return nil
	}
	when := max(first, mine.SubmittedAt)
	return &when
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}
