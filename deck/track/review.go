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
	c, err := gitHub()
	if err != nil {
		return t.Failed(err)
	}

	found, ok := searchReviews(t, c, repos)
	if !ok {
		return t.Stale()
	}
	q := &reviews{env: github.Env(), me: found.me, teams: found.teams, put: archive.Load(), clock: time.Now(),
		mentions: map[string]string{}, answered: map[string]string{}, mentionedAt: map[string]time.Time{}}
	for _, team := range found.teams {
		q.slugs = append(q.slugs, path.Base(team))
	}
	q.gather(found)
	var rows []string
	if found.unnamed { // the mentions alone not told: as last known, the reviews still refreshed
		rows = q.mentionsBefore(t.Cache)
	}
	for i := range q.prs {
		if q.prs[i].State != "OPEN" { // the search lags behind, listing one merged, or closed, moments ago
			continue
		}
		row, err := q.row(&q.prs[i])
		if err != nil {
			return t.Unexpected(err)
		}
		if row != "" {
			rows = append(rows, row)
		}
	}
	rows = sortLines(rows, "-n")
	notifyReviews(t, rows)

	code := t.Publish(append([]string{reviewHeader}, rows...), "reviews::changed")
	if found.unnamed && code == 0 {
		return t.Partly("mentions")
	}
	return code
}

// reviewsFound: what GitHub tells. teams: mine, owner/slug. unnamed: it
// couldn't tell those mentioning me
type reviewsFound struct {
	me                             string
	teams                          []string
	requested, reviewed, mentioned []github.PR
	unnamed                        bool
}

// searchReviews: side by side. A review clears its request: those I reviewed
// are asked for too, to come back once changed. ok: false: told why
func searchReviews(t *T, c *github.Client, repos string) (f reviewsFound, ok bool) {
	ctx := t.Ctx()
	var wg sync.WaitGroup
	var errReq, errRev, errT, errNamed error
	wg.Add(3)
	go func() {
		defer wg.Done()
		f.me, f.requested, errReq = c.SearchPRs(ctx, "is:pr is:open review-requested:@me -author:@me "+repos, reviewSelection)
	}()
	go func() {
		defer wg.Done()
		_, f.reviewed, errRev = c.SearchPRs(ctx, "is:pr is:open draft:false reviewed-by:@me -review-requested:@me -author:@me "+repos, reviewSelection)
	}()
	go func() {
		defer wg.Done()
		if f.teams, errT = c.OrgTeams(ctx); errT == nil {
			_, f.mentioned, errNamed = c.SearchPRs(ctx, "is:pr is:open "+github.MentionSearch(f.teams)+" -author:@me "+repos,
				reviewSelection+"\n"+github.MentionQuery)
		}
	}()
	wg.Wait()
	for _, err := range []error{errReq, errRev, errT, errNamed} {
		t.Complain(err)
	}
	f.unnamed = errNamed != nil
	return f, errReq == nil && errRev == nil && errT == nil
}

// reviews: the queue, as it's made
type reviews struct {
	env          github.DetailsEnv
	me           string
	teams, slugs []string // my teams, owner/slug; their slugs, as a pull request lists all teams requested
	put          map[string]archive.Entry
	clock        time.Time
	prs          []github.PR
	// by pull request's id: the comment naming me, whether I answered it,
	// when, for those there for it alone
	mentions, answered map[string]string
	mentionedAt        map[string]time.Time
}

func (q *reviews) has(id string) bool {
	return slices.ContainsFunc(q.prs, func(p github.PR) bool { return p.ID == id })
}

// gather: those to list, once each: requested, changed since my review,
// naming me
func (q *reviews) gather(f reviewsFound) {
	q.prs = slices.DeleteFunc(f.requested, func(p github.PR) bool {
		return p.IsDraft && !askedByName(&p, q.me) || answeredSince(&p, q.me, q.slugs)
	})
	requested := len(q.prs)
	for _, p := range f.reviewed {
		if !slices.ContainsFunc(q.prs[:requested], func(r github.PR) bool { return r.ID == p.ID }) && changedSince(&p, q.me) != nil {
			p.Returned = true
			q.prs = append(q.prs, p)
		}
	}
	for _, p := range f.mentioned {
		id, at, done := p.Mention(q.env, q.me, q.teams)
		if id == "" {
			continue
		}
		q.mentions[p.ID], q.answered[p.ID] = id, yesNo(done)
		if !q.has(p.ID) {
			q.mentionedAt[p.ID] = at
			q.prs = append(q.prs, p)
		}
	}
}

// mentionsBefore: the mentions of those listed, as cache has them; the rows
// there for theirs alone
func (q *reviews) mentionsBefore(cache string) []string {
	listed := map[string]string{} // their ids, by their names
	for _, p := range q.prs {
		listed[p.Repository.NameWithOwner+"#"+strconv.Itoa(p.Number)] = p.ID
	}
	var rows []string
	for _, k := range knownMentions(cache) {
		switch id, ok := listed[k.pr]; {
		case ok:
			q.mentions[id], q.answered[id] = k.id, k.answered
		case k.alone:
			rows = append(rows, k.row)
		}
	}
	return rows
}

// row: "": not listed
func (q *reviews) row(p *github.PR) (string, error) {
	named, alone := q.mentionedAt[p.ID]
	byTeam := !p.Returned && !alone && !askedByName(p, q.me)
	if byTeam && q.mentions[p.ID] == "" && p.BotThreads(q.env) > 3 { // its summaries and ratings ask nothing of the author
		return "", nil
	}
	when, err := time.Parse(time.RFC3339, q.askedAt(p, byTeam))
	if err != nil {
		return "", err
	}
	asked, state, team, position := "yes", p.State, "-", "-"
	if alone {
		asked, when = "no", named
	}
	if p.IsDraft {
		state = "DRAFT"
	}
	if byTeam {
		team = q.teamsAsked(p)
	}
	if p.MergeQueueEntry != nil {
		position = strconv.Itoa(p.MergeQueueEntry.Position)
	}
	branch := cmp.Or(p.HeadRefName, "-")
	if p.IsCrossRepository { // a fork's: no branch another could be based on
		branch = "-"
	}
	fields := []string{strconv.FormatInt(when.Unix(), 10), p.Repository.NameWithOwner, strconv.Itoa(p.Number),
		cmp.Or(p.Login(), "ghost"), strconv.Itoa(p.Additions), strconv.Itoa(p.Deletions), p.URL, p.Title,
		github.CI(q.env, p.Head()), strconv.Itoa(p.Threads(q.env)), strconv.Itoa(p.OpenCount(q.env)), team, position,
		github.CIRunning(q.env, p.Head()), p.Stack(), yesDash(approvedBy(p, q.me)), strconv.Itoa(p.DraftCount()), yesDash(p.Returned),
		strconv.FormatInt(p.SaidAt(q.env), 10), p.Base(), branch,
		cmp.Or(q.mentions[p.ID], "-"), asked, state, cmp.Or(q.answered[p.ID], "-"), strconv.FormatInt(p.SpokenAt(q.env), 10),
		yesDash(q.archived(p, when, alone, byTeam))}
	for i, f := range fields {
		fields[i] = breaks.Replace(f)
	}
	return strings.Join(fields, "\t"), nil
}

func yesDash(b bool) string {
	if b {
		return "yes"
	}
	return "-"
}

// teamsAsked: mine, asked to review p
func (q *reviews) teamsAsked(p *github.PR) string {
	var asked []string
	for _, n := range p.ReviewRequests.Nodes {
		if r := n.RequestedReviewer; r != nil && r.Slug != nil && slices.Contains(q.slugs, *r.Slug) {
			asked = append(asked, *r.Slug)
		}
	}
	return cmp.Or(strings.Join(asked, ","), "team")
}

// askedAt: since when p waits for me: changed, or asked, or ready after that
func (q *reviews) askedAt(p *github.PR, byTeam bool) string {
	if p.Returned {
		return *changedSince(p, q.me)
	}
	at, ready := p.CreatedAt, ""
	for _, n := range p.TimelineItems.Nodes {
		r := n.RequestedReviewer
		if byTeam && r != nil && slices.Contains(q.slugs, github.Deref(r.Slug)) || !byTeam && r != nil && github.Deref(r.Login) == q.me {
			at = n.CreatedAt
		}
		if n.Typename == "ReadyForReviewEvent" {
			ready = n.CreatedAt
		}
	}
	return max(at, ready)
}

// archived: put away, with nothing since to bring it back
func (q *reviews) archived(p *github.PR, when time.Time, alone, byTeam bool) bool {
	now := archive.State{Said: p.SpokenAt(q.env), Mention: q.mentions[p.ID], AskedAt: when.Unix(), Draft: p.IsDraft,
		Owed: !p.IsDraft && !alone && !byTeam && !(p.Returned && approvedBy(p, q.me))}
	if now.Said == 0 {
		now.Said = -1
	}
	switch {
	case alone || p.Returned:
	case byTeam:
		now.Asked = archive.Team
	default:
		now.Asked = archive.Me
	}
	e, ok := q.put[archive.PR(p.Repository.NameWithOwner+"#"+strconv.Itoa(p.Number))]
	return ok && !e.Back(now, q.clock)
}

// notifyReviews: those of rows asked of me by name, new, or waiting for long
func notifyReviews(t *T, rows []string) {
	notify := func(urgency, title, body, url string) { Notify("reviews", urgency, title, body, url, "", 0) }
	firstRun := !t.Initialized()
	now := time.Now().Unix()
	seenFile := t.File("seen")
	seen := Lines(seenFile)
	var keys, kept []string
	mark := func(k string) bool { return markSeen(seenFile, &seen, k) }
	for _, r := range rows {
		f := strings.Split(r, "\t")
		repo, number, author, additions, deletions, url, title, team, changed, asked, state, away := f[1], f[2], f[3], f[4], f[5], f[6], f[7], f[11], f[17], f[22], f[23], f[26]
		if team != "-" || asked == "no" || state == "DRAFT" { // listed, no more
			continue
		}
		key := repo + "#" + number + "@" + f[0]
		keys = append(keys, key)
		kept = append(kept, key, key+":stale")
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
	KeepSeen(seenFile, kept) // a re-request notifies again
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
