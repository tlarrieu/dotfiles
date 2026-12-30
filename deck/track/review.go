package track

import (
	"cmp"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"deck/archive"
	"deck/github"
	"deck/source"
)

func init() { Trackers["review-queue"] = reviewQueue }

const reviewHeader = "#at\trepo\tnumber\tauthor\tadditions\tdeletions\turl\ttitle\tci\tthreads\tcomments\tteam\tposition\tci_running\tstack\tapproved\tdrafts\tchanged\tsaid\tbase\tbranch\tmention\tasked\tstate\tanswered\tspoken\tarchived"

var reviewSelection = `state isDraft number title url additions deletions createdAt
` + github.BaseQuery + `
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

const remindAfter = 24 * time.Hour

// reviewQueue: requested from me, or from one of my teams (not while more
// than 3 of a review bot's threads are unresolved), or reviewed by me,
// changed since (approved: a thread of mine open still); or naming me or one
// of my teams (asked: no, when for that alone). A draft: from me by name
// alone. New requests from me notified, those waiting more than a day once
// more (team ones, drafts, those archived: neither)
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
	c, err := gitHub()
	if err != nil {
		return t.Failed(err)
	}

	// A review clears its request: those I reviewed come back once changed.
	// My teams' slugs, as a pull request lists all teams requested
	var (
		wg                   sync.WaitGroup
		me                   string
		requested, reviewed  []github.PR
		mentioned            []github.PR
		teams, slugs         []string
		errReq, errRev, errT error
		errNamed             error
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		me, requested, errReq = c.SearchPRs(ctx, "is:pr is:open review-requested:@me -author:@me "+repos, reviewSelection)
	}()
	go func() {
		defer wg.Done()
		_, reviewed, errRev = c.SearchPRs(ctx, "is:pr is:open draft:false reviewed-by:@me -review-requested:@me -author:@me "+repos, reviewSelection)
	}()
	go func() {
		defer wg.Done()
		if teams, errT = c.OrgTeams(ctx); errT == nil {
			_, mentioned, errNamed = c.SearchPRs(ctx, "is:pr is:open "+github.MentionSearch(teams)+" -author:@me "+repos,
				reviewSelection+"\n"+github.MentionQuery)
		}
	}()
	wg.Wait()
	for _, err := range []error{errReq, errRev, errT, errNamed} {
		t.Complain(err)
	}
	if errReq != nil || errRev != nil || errT != nil {
		return t.Stale()
	}
	for _, t := range teams {
		slugs = append(slugs, path.Base(t))
	}
	env := github.Env()
	requested = slices.DeleteFunc(requested, func(p github.PR) bool {
		return p.IsDraft && !askedByName(&p, me) || answeredSince(&p, me, slugs)
	})
	prs := requested
	for _, p := range reviewed {
		if !slices.ContainsFunc(requested, func(r github.PR) bool { return r.ID == p.ID }) && changedSince(&p, me) != nil {
			p.Returned = true
			prs = append(prs, p)
		}
	}

	mentions, answered, mentionedAt := map[string]string{}, map[string]string{}, map[string]time.Time{} // by pull request
	for _, p := range mentioned {
		id, at, done := p.Mention(env, me, teams)
		if id == "" {
			continue
		}
		mentions[p.ID], answered[p.ID] = id, "no"
		if done {
			answered[p.ID] = "yes"
		}
		if !slices.ContainsFunc(prs, func(r github.PR) bool { return r.ID == p.ID }) {
			mentionedAt[p.ID] = at
			prs = append(prs, p)
		}
	}
	put, clock := archive.Load(), time.Now()
	var rows []string
	if errNamed != nil { // the mentions alone not told: as last known, the reviews still refreshed
		listed := map[string]string{} // their ids, by their names
		for _, p := range prs {
			listed[p.Repository.NameWithOwner+"#"+strconv.Itoa(p.Number)] = p.ID
		}
		for _, k := range knownMentions(t.Cache) {
			switch id, ok := listed[k.pr]; {
			case ok:
				mentions[id], answered[id] = k.id, k.answered
			case k.alone:
				rows = append(rows, k.row)
			}
		}
	}
	for i := range prs {
		p := &prs[i]
		named, alone := mentionedAt[p.ID]
		if p.State != "OPEN" { // the search lags behind, listing one merged, or closed, moments ago
			continue
		}
		var team *string
		if !p.Returned && !alone && !askedByName(p, me) {
			var asked []string
			for _, n := range p.ReviewRequests.Nodes {
				if n.RequestedReviewer != nil && n.RequestedReviewer.Slug != nil && slices.Contains(slugs, *n.RequestedReviewer.Slug) {
					asked = append(asked, *n.RequestedReviewer.Slug)
				}
			}
			joined := strings.Join(asked, ",")
			team = &joined
		}
		if team != nil && mentions[p.ID] == "" && p.BotThreads(env) > 3 { // its summaries and ratings ask nothing of the author
			continue
		}
		req := p.CreatedAt
		var ready *string
		for _, n := range p.TimelineItems.Nodes {
			r := n.RequestedReviewer
			if team != nil && r != nil && slices.Contains(slugs, github.Deref(r.Slug)) || team == nil && r != nil && github.Deref(r.Login) == me {
				req = n.CreatedAt
			}
			if n.Typename == "ReadyForReviewEvent" {
				ready = &n.CreatedAt
			}
		}
		at := req
		if p.Returned {
			at = *changedSince(p, me)
		} else if ready != nil && *ready > at {
			at = *ready
		}
		when, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return t.Unexpected(err)
		}
		asked, state := "yes", p.State
		if alone {
			asked, when = "no", named
		}
		if p.IsDraft {
			state = "DRAFT"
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
		away := "-"
		now := archive.State{Said: p.SpokenAt(env), Mention: mentions[p.ID], AskedAt: when.Unix(), Draft: p.IsDraft,
			Owed: !p.IsDraft && !alone && team == nil && !(p.Returned && approved == "yes")}
		if now.Said == 0 {
			now.Said = -1
		}
		if !alone && !p.Returned {
			now.Asked = archive.Me
			if team != nil {
				now.Asked = archive.Team
			}
		}
		if e, ok := put[archive.PR(p.Repository.NameWithOwner+"#"+strconv.Itoa(p.Number))]; ok && !e.Back(now, clock) {
			away = "yes"
		}
		branch := cmp.Or(p.HeadRefName, "-")
		if p.IsCrossRepository { // a fork's: no branch another could be based on
			branch = "-"
		}
		fields := []string{strconv.FormatInt(when.Unix(), 10), p.Repository.NameWithOwner, strconv.Itoa(p.Number),
			cmp.Or(p.Login(), "ghost"), strconv.Itoa(p.Additions), strconv.Itoa(p.Deletions), p.URL, p.Title,
			github.CI(env, p.Head()), strconv.Itoa(p.Threads(env)), strconv.Itoa(p.OpenCount(env)), teamField, position,
			github.CIRunning(env, p.Head()), p.Stack(), approved, strconv.Itoa(p.DraftCount()), returned,
			strconv.FormatInt(p.SaidAt(env), 10), p.Base(), branch,
			cmp.Or(mentions[p.ID], "-"), asked, state, cmp.Or(answered[p.ID], "-"), strconv.FormatInt(p.SpokenAt(env), 10), away}
		for i, f := range fields {
			fields[i] = breaks.Replace(f)
		}
		rows = append(rows, strings.Join(fields, "\t"))
	}
	rows = sortLines(rows, "-n")

	notify := func(urgency, title, body, url string) { Notify("reviews", urgency, title, body, url, "", 0) }
	firstRun := !t.Initialized()
	now := time.Now().Unix()
	seen := Lines(seenFile)
	var keys []string
	mark := func(k string) bool { return markSeen(seenFile, &seen, k) }
	for _, r := range rows {
		f := strings.Split(r, "\t")
		repo, number, author, additions, deletions, url, title, team, changed, asked, state, away := f[1], f[2], f[3], f[4], f[5], f[6], f[7], f[11], f[17], f[22], f[23], f[26]
		if team != "-" || asked == "no" || state == "DRAFT" { // listed, no more
			continue
		}
		key := repo + "#" + number + "@" + f[0]
		keys = append(keys, key)
		at, _ := strconv.ParseInt(f[0], 10, 64)
		waited := now - at
		if mark(key) && !firstRun && waited < int64(remindAfter.Seconds()) { // first run: no flood for the backlog
			what := "Review requested by"
			if changed == "yes" {
				what = "Changed since your review by"
			}
			notify("normal", what+" "+author, title+"\n"+repo+"#"+number+"  +"+additions+" −"+deletions, url)
		}
		if away != "yes" && waited >= int64(remindAfter.Seconds()) && mark(key+":stale") && !firstRun {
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

	// A re-request notifies again
	var kept []string
	for _, k := range keys {
		kept = append(kept, k, k+":stale")
	}
	KeepSeen(seenFile, kept)

	code := t.Publish(append([]string{reviewHeader}, rows...), "reviews::changed")
	if errNamed != nil && code == 0 {
		return t.Partly("mentions")
	}
	return code
}

// knownMention: one listed last. alone: its row there for it alone
type knownMention struct {
	pr, id, answered, row string
	alone                 bool
}

func knownMentions(cache string) []knownMention {
	lines := Lines(cache)
	if len(lines) == 0 || lines[0] != reviewHeader { // an older deck's
		return nil
	}
	head := strings.Split(strings.TrimPrefix(reviewHeader, "#"), "\t")
	at := func(name string) int { return slices.Index(head, name) }
	var out []knownMention
	for _, l := range lines[1:] {
		f := strings.Split(l, "\t")
		if len(f) != len(head) || f[at("mention")] == "-" {
			continue
		}
		k := knownMention{pr: f[at("repo")] + "#" + f[at("number")], id: f[at("mention")], alone: f[at("asked")] == "no"}
		if f[at("answered")] == "no" && github.MentionAcked(k.id) { // since
			f[at("answered")] = "yes"
		}
		k.answered, k.row = f[at("answered")], strings.Join(f, "\t")
		out = append(out, k)
	}
	return out
}

// answeredSince: no request of me or my teams left on it: the search lags
// behind, listing one reviewed moments ago. Through a team not told as mine:
// maybe asked still, unless I approved, or reviewed since it was asked: my
// review would have cleared its request, were it mine
func answeredSince(p *github.PR, me string, slugs []string) bool {
	reviewed := ""
	for _, r := range p.LatestReviews.Nodes {
		if r.Author != nil && github.Deref(r.Author.Login) == me {
			reviewed = max(reviewed, r.SubmittedAt)
		}
	}
	askedLater := func(slug string) bool { // "": one GitHub doesn't name
		at := ""
		for _, n := range p.TimelineItems.Nodes {
			if n.Typename != "ReviewRequestedEvent" {
				continue
			}
			if r := n.RequestedReviewer; r == nil && slug == "" || r != nil && r.Login == nil && github.Deref(r.Slug) == slug {
				at = max(at, n.CreatedAt)
			}
		}
		return reviewed == "" || at > reviewed
	}
	maybe := false
	for _, n := range p.ReviewRequests.Nodes {
		switch r := n.RequestedReviewer; {
		case r == nil || r.Login == nil && r.Slug == nil:
			maybe = maybe || askedLater("")
		case r.Login != nil && *r.Login == me, r.Slug != nil && slices.Contains(slugs, *r.Slug):
			return false
		case r.Slug != nil:
			maybe = maybe || askedLater(*r.Slug)
		}
	}
	return !maybe || approvedBy(p, me)
}

func askedByName(p *github.PR, me string) bool {
	return slices.ContainsFunc(p.ReviewRequests.Nodes, func(n struct{ RequestedReviewer *github.ReviewerNode }) bool {
		return n.RequestedReviewer != nil && github.Deref(n.RequestedReviewer.Login) == me
	})
}

func approvedBy(p *github.PR, me string) bool {
	return slices.ContainsFunc(p.LatestOpinionatedReviews.Nodes, func(r github.Opinion) bool {
		return r.Author != nil && r.Author.Login == me && r.State == "APPROVED"
	})
}

// changedSince: commits after the one my latest review was on (merges of its
// base aside), or that one gone from it (a force-push). When: the first of
// those commits' date (else my review's), nil when not changed. Approved: my
// word given, but for what a thread of mine still open asks
func changedSince(p *github.PR, me string) *string {
	var mine *github.ReviewOf
	for i, r := range p.LatestReviews.Nodes {
		if r.Author != nil && github.Deref(r.Author.Login) == me {
			mine = &p.LatestReviews.Nodes[i]
		}
	}
	if mine == nil || approvedBy(p, me) && p.ThreadsBy(me) == 0 {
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
