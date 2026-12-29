package track

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"deck/github"
	"deck/notes"
	"deck/settings"
	"deck/source"
)

func init() { Trackers["merge-queue"] = mergeQueue }

var mergeFields = []string{"kind", "repo", "number", "position", "state", "time", "additions", "deletions", "auto", "url",
	"queue_url", "title", "enqueued_at", "ci", "ci_running", "review", "threads", "comments", "branch", "queue_ci",
	"queue_commit", "head", "teams", "team_approved", "stack", "author", "drafts", "creator", "sentry", "said", "base", "spoken"}

const (
	near         = 15 * 60  // seconds to merge, about to
	deployWindow = 7        // days after merging to see it deployed: older ones are dropped
	recentWindow = 2 * 3600 // seconds a deployed one stays listed, once in production
)

var mergeSelection = `state number title url headRefOid isDraft updatedAt reviewDecision mergeable additions deletions body
author { login }
` + github.BaseQuery + `
autoMergeRequest { enabledAt }
mergeQueueEntry { position state estimatedTimeToMerge enqueuedAt headCommit { oid ` + github.CIRollup + ` } }
` + github.CIQuery + `
` + github.StackQuery + `
` + github.ThreadsQuery + `
` + github.CommentsQuery + `
reviewRequests(first: 20) { nodes { requestedReviewer { __typename ... on User { login } ... on Team { combinedSlug } } } }
latestReviews(first: 50) { nodes { state author { __typename login } commit { oid } onBehalfOf(first: 10) { nodes { combinedSlug } } } }
timelineItems(itemTypes: [REVIEW_REQUESTED_EVENT], first: 100) {
  nodes { ... on ReviewRequestedEvent { requestedReviewer { ... on Team { combinedSlug } } } }
}`

// mergeRow: a record, by field ("": -), and where it sorts
type mergeRow struct {
	rank   []float64
	fields map[string]string
}

func (r mergeRow) line() string {
	out := make([]string, len(mergeFields))
	for i, f := range mergeFields {
		out[i] = breaks.Replace(cmp.Or(r.fields[f], "-"))
	}
	return strings.Join(out, "\t")
}

// blockers: what keeps one from the queue, first first
var blockers = []string{"DRAFT", "CONFLICT", "CHECKS_FAILING", "CHANGES_REQUESTED", "CHECKS_PENDING", "BOT_REVIEWING",
	"BOT_REVIEW_FAILED", "NO_REVIEWER", "REVIEW_REQUIRED", "UNKNOWN"}

// mergeRows: in lifecycle order: drafts, others that can't join the queue
// yet (by blocker), ready, then queued (by position)
func mergeRows(env github.DetailsEnv, me string, teams []string, prs []github.PR) []mergeRow {
	lower := func(l []string) []string {
		out := make([]string, len(l))
		for i, s := range l {
			out[i] = asciiLower(s)
		}
		return out
	}
	myTeams := lower(teams)
	var rows []mergeRow
	for i := range prs {
		p := &prs[i]
		if p.State != "OPEN" { // the search lags behind, listing one merged, or closed, moments ago
			continue
		}
		ci := github.CI(env, p.Head())
		// Asked twice (ready, and requested), it reviews twice: its approval of
		// this very commit is enough
		bot, botFailed := github.BotReviewing(env, p.Head()) && !p.BotApproved(env), github.BotReviewFailed(env, p.Head())
		human := false
		person := func(typename string, login *string) bool {
			return typename == "Team" || typename == "User" && !slices.Contains(env.Bots, github.Deref(login))
		}
		for _, n := range p.ReviewRequests.Nodes {
			if r := n.RequestedReviewer; r != nil && person(r.Typename, r.Login) {
				human = true
			}
		}
		for _, n := range p.LatestReviews.Nodes {
			if a := n.Author; a != nil && person(a.Typename, a.Login) {
				human = true
			}
		}
		asked := false
		for _, r := range requested(p) {
			if r != nil && r.CombinedSlug != nil && slices.Contains(myTeams, asciiLower(*r.CombinedSlug)) {
				asked = true
			}
		}
		decision := github.Deref(p.ReviewDecision)
		review := "REVIEW_REQUIRED"
		switch {
		case p.Mergeable == "CONFLICTING":
			review = "CONFLICT"
		case p.IsDraft:
			review = "DRAFT"
		case decision == "CHANGES_REQUESTED":
			review = "CHANGES_REQUESTED"
		case bot:
			review = "BOT_REVIEWING"
		case botFailed:
			review = "BOT_REVIEW_FAILED"
		case decision == "APPROVED":
			review = "APPROVED"
		case !human:
			review = "NO_REVIEWER"
		}
		auto := "-"
		if p.AutoMergeRequest != nil {
			auto = "auto"
		}
		teamsField := "-"
		if len(teams) > 0 && !p.IsDraft && p.MergeQueueEntry == nil {
			teamsField = "no"
			if asked {
				teamsField = "yes"
			}
		}
		approved := "-"
		if len(teams) > 0 && decision == "APPROVED" {
			approved = "no"
			for _, r := range p.LatestReviews.Nodes {
				if r.State != "APPROVED" {
					continue
				}
				for _, b := range r.OnBehalfOf.Nodes {
					if b.CombinedSlug != nil && slices.Contains(myTeams, asciiLower(*b.CombinedSlug)) {
						approved = "yes"
					}
				}
			}
		}
		author := p.Login()
		if author == me {
			author = ""
		}
		f := map[string]string{
			"repo": p.Repository.NameWithOwner, "number": strconv.Itoa(p.Number), "additions": strconv.Itoa(p.Additions),
			"deletions": strconv.Itoa(p.Deletions), "url": p.URL, "ci": ci, "ci_running": github.CIRunning(env, p.Head()),
			"stack": p.Stack(), "base": p.Base(), "threads": strconv.Itoa(p.Threads(env)), "drafts": strconv.Itoa(p.DraftCount()),
			"comments": strconv.Itoa(p.OpenCount(env)), "review": review, "auto": auto, "branch": p.HeadRefName,
			"head": p.HeadRefOid, "teams": teamsField, "team_approved": approved,
			"queue_url": "https://github.com/" + p.Repository.NameWithOwner + "/queue/" + p.BaseRefName,
			"author":    author, "creator": p.Login(), "sentry": strings.Join(github.SentryIDs(github.Deref(p.Body)), ","),
			"title": breaks.Replace(p.Title), "said": strconv.FormatInt(p.SaidAt(env), 10), "spoken": strconv.FormatInt(p.SpokenAt(env), 10),
		}
		if e := p.MergeQueueEntry; e != nil {
			f["kind"], f["position"], f["state"], f["enqueued_at"] = "queued", strconv.Itoa(e.Position), e.State, e.EnqueuedAt
			if e.EstimatedTimeToMerge != nil {
				f["time"] = strconv.Itoa(*e.EstimatedTimeToMerge)
			}
			switch {
			case e.State == "UNMERGEABLE":
				f["queue_ci"] = "FAILURE"
			case e.HeadCommit != nil && e.HeadCommit.StatusCheckRollup != nil:
				f["queue_ci"] = github.CI(env, &e.HeadCommit.Rollup)
			}
			if e.HeadCommit != nil {
				f["queue_commit"] = e.HeadCommit.OID
			}
			rows = append(rows, mergeRow{[]float64{2, float64(e.Position)}, f})
			continue
		}
		updated, _ := time.Parse(time.RFC3339, p.UpdatedAt)
		f["time"] = strconv.FormatInt(updated.Unix(), 10)
		var blocker string
		switch {
		case p.IsDraft:
			blocker = "DRAFT"
		case p.Mergeable == "CONFLICTING":
			blocker = "CONFLICT"
		case ci == "FAILURE":
			blocker = "CHECKS_FAILING"
		case decision == "CHANGES_REQUESTED":
			blocker = "CHANGES_REQUESTED"
		case ci != "SUCCESS":
			blocker = "CHECKS_PENDING"
		case bot:
			blocker = "BOT_REVIEWING"
		case botFailed:
			blocker = "BOT_REVIEW_FAILED"
		case decision != "APPROVED":
			blocker = "NO_REVIEWER"
			if human {
				blocker = "REVIEW_REQUIRED"
			}
		case p.Mergeable != "MERGEABLE":
			blocker = "UNKNOWN"
		default:
			f["kind"], f["state"] = "ready", "READY"
			rows = append(rows, mergeRow{[]float64{1, float64(p.Number)}, f})
			continue
		}
		f["kind"], f["state"] = "other", blocker
		rows = append(rows, mergeRow{[]float64{0, float64(slices.Index(blockers, blocker)), -float64(updated.Unix())}, f})
	}
	slices.SortStableFunc(rows, func(a, b mergeRow) int { return slices.Compare(a.rank, b.rank) })
	return rows
}

// requested: those asked still, then those ever asked
func requested(p *github.PR) []*github.ReviewerNode {
	var out []*github.ReviewerNode
	for _, n := range p.ReviewRequests.Nodes {
		out = append(out, n.RequestedReviewer)
	}
	for _, n := range p.TimelineItems.Nodes {
		out = append(out, n.RequestedReviewer)
	}
	return out
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// mine: the search qualifier of my pull requests: mine, or a bot's (an
// agent's, as github.bots tells) assigned to me
func mine(bots []string) string {
	if len(bots) == 0 {
		return "author:@me"
	}
	var by []string
	for _, b := range bots {
		by = append(by, "author:"+b)
	}
	return "(author:@me OR (assignee:@me (" + strings.Join(by, " OR ") + ")))"
}

type merged struct {
	repo, number, commit, at, additions, deletions, url, title, branch string
	mergedAt                                                           int64
}

// deploysOf: a repository's deploys. ok: GitHub could tell. runID: the deploy
// run in progress (none: "").
type deploysOf struct {
	ok      bool
	asked   []merged // in the order asked: the entries' indexes
	runID   string
	entries []deployed
}

type deployed struct {
	index            int
	status, released string
}

type mergeState struct {
	t          *T
	seenFile   string
	seen, keys []string
	current    []string // queued entries: <repo>\t<number>\t<enqueued at>
	reviewTeam string   // my teams to ask, their slugs (a/b)
}

func (m *mergeState) has(k string) bool { return slices.Contains(m.seen, k) }

// once: true the first time a key is seen; first run: remembered silently
func (m *mergeState) once(k string) bool {
	return markSeen(m.seenFile, &m.seen, k) && m.t.Initialized()
}

// keepSeen: the seen keys match takes, kept
func (m *mergeState) keepSeen(match func(string) bool) {
	for _, s := range m.seen {
		if match(s) {
			m.keys = append(m.keys, s)
		}
	}
}

func notifyMerge(urgency, title, body, url, repo, number string) {
	n, _ := strconv.Atoi(number)
	Notify("merge-queue", urgency, title, body, url, repo, n)
}

// pullRequest: what a record tells, once
func (m *mergeState) pullRequest(f map[string]string) {
	get := func(k string) string { return cmp.Or(f[k], "-") }
	repo, number, title, url, state, head := get("repo"), get("number"), get("title"), get("url"), get("state"), get("head")
	pr := repo + "#" + number
	if get("teams") == "no" {
		m.keys = append(m.keys, pr+":no-team")
		if m.once(pr + ":no-team") {
			notifyMerge("normal", "No team asked to review it", title+"\n"+pr+"\nRequest "+m.reviewTeam, url, "", "")
		}
	}
	m.keepSeen(func(s string) bool { return strings.Contains(s, pr+":blocked:") && strings.Contains(s, "@"+head) })
	switch get("kind") {
	case "other":
		if state == "UNKNOWN" && m.has(pr+":ready") {
			m.keys = append(m.keys, pr+":ready")
		}
		why := map[string]string{"CONFLICT": "Conflicts with its base branch", "CHECKS_FAILING": "CI failing",
			"CHANGES_REQUESTED": "Changes requested"}[state]
		if why != "" {
			k := pr + ":blocked:" + state + "@" + head
			m.keys = append(m.keys, k)
			if m.once(k) {
				u := url
				if state == "CHECKS_FAILING" {
					u += "/checks"
				}
				notifyMerge("normal", why, title+"\n"+pr, u, repo, number)
			}
		}
		return
	case "ready":
		if get("auto") == "auto" || get("team_approved") == "no" {
			return // GitHub enqueues it by itself; my teams' review still to come
		}
		m.keys = append(m.keys, pr+":ready")
		if m.once(pr + ":ready") {
			notifyMerge("normal", "Ready to enqueue", title+"\n"+pr, url, "", "")
		}
		return
	}
	enqueued, position := get("enqueued_at"), get("position")
	m.current = append(m.current, repo+"\t"+number+"\t"+enqueued)
	entry := pr + "@" + enqueued
	m.keys = append(m.keys, entry+":checks", entry+":near")
	if (state == "AWAITING_CHECKS" || state == "MERGEABLE") && m.once(entry+":checks") {
		notifyMerge("normal", "Merge queue checks started", title+"\n"+pr+", position "+position, url, "", "")
	}
	if get("queue_ci") == "FAILURE" {
		commit := get("queue_commit")
		m.keys = append(m.keys, entry+":failing@"+commit)
		if m.once(entry + ":failing@" + commit) {
			u := get("queue_url")
			if commit != "-" {
				u = "https://github.com/" + repo + "/commit/" + commit + "/checks"
			}
			notifyMerge("critical", "Tests failing in the merge queue", title+"\n"+pr+", position "+position, u, "", "")
		}
	}
	if t, err := strconv.Atoi(get("time")); err == nil && t <= near && m.once(entry+":near") {
		notifyMerge("normal", fmt.Sprintf("Merging in about %d min", (t+59)/60), title+"\n"+pr+", position "+position, url, "", "")
	}
}

var prArg = regexp.MustCompile(`^([^/#]+/[^/#]+)#([0-9]+)$`)

// mergeQueue: --unknown: those whose mergeability GitHub was working out,
// asked again; --pr <repo>#<number>…: those alone; both patch their rows in
// the cache
func mergeQueue(t *T, args []string) int {
	dir := filepath.Join(source.StateHome(), "github", "merge-queue")
	t.Setup(dir, filepath.Join(dir, "queue.tsv"), filepath.Join(dir, "queued"), filepath.Join(dir, "seen"), filepath.Join(dir, "deployed"))
	deployedAt, mergedHeads := t.File("deployed"), t.File("merged-heads")
	repos, ok := t.Repos("merge-queue", "Merge queue not watched")
	if !ok {
		return 2
	}
	s := settings.Load()
	partial := ""
	var targets [][2]string
	if len(args) > 0 {
		switch args[0] {
		case "--cached":
			return t.Cached()
		case "--unknown":
			partial = "unknown"
		case "--pr":
			if len(args) < 2 {
				fmt.Fprintln(t.Errs, "Usage: merge-queue --pr <repo>#<number>…")
				return 2
			}
			partial = "given"
			for _, a := range args[1:] {
				if !prArg.MatchString(a) {
					fmt.Fprintln(t.Errs, "merge-queue: not <repo>#<number>: "+a)
					return 2
				}
			}
			t.Ask(args[1:])
		}
	}
	if code, ok := t.Lock(); !ok {
		return code
	}
	asked := t.Asked() // a full run: they're in it
	t.Track("github")
	ctx := t.Ctx()
	c, err := gitHub()
	if err != nil {
		return t.Failed(err)
	}
	env := github.Env()
	var slugs []string
	for _, team := range s.GitHub.ReviewTeams {
		slugs = append(slugs, team[strings.LastIndex(team, "/")+1:])
	}
	m := &mergeState{t: t, seenFile: t.File("seen"), seen: Lines(t.File("seen")), reviewTeam: strings.Join(slugs, "/")}

	if partial != "" {
		if partial == "unknown" {
			for _, l := range Lines(t.Cache) {
				if f := strings.Split(l, "\t"); len(f) > 4 && f[0] == "other" && f[4] == "UNKNOWN" {
					targets = append(targets, [2]string{f[1], f[2]})
				}
			}
		}
		if partial == "given" { // its own, were they not left
			for _, a := range args[1:] {
				if !slices.Contains(asked, a) {
					asked = append(asked, a)
				}
			}
		}
		for _, a := range asked {
			g := prArg.FindStringSubmatch(a)
			targets = append(targets, [2]string{g[1], g[2]})
		}
		return mergePartial(t, c, m, env, s.GitHub.ReviewTeams, targets)
	}

	// Side by side with the main query
	flags := map[string][]notes.Flag{} // by pull request: asked for once, as it's merged
	var (
		wg        sync.WaitGroup
		mergedOK  bool
		mergedAll []merged
		deploys   = map[string]*deploysOf{}
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		mergedAll, mergedOK = mergedSearch(ctx, c, mine(env.Bots), repos, mergedHeads)
		if !mergedOK {
			return
		}
		byRepo := map[string][]merged{}
		var names []string
		for _, mr := range mergedAll {
			if !m.hasFile(mr.repo + "#" + mr.number + ":deployed") {
				if byRepo[mr.repo] == nil {
					names = append(names, mr.repo)
				}
				byRepo[mr.repo] = append(byRepo[mr.repo], mr)
			}
		}
		var dw sync.WaitGroup
		var mu sync.Mutex
		for _, mr := range mergedAll {
			in, ok := s.GitHub.Flags[mr.repo]
			if pr := mr.repo + "#" + mr.number; ok && !m.hasFile(pr+":flags") {
				dw.Add(1)
				go func() {
					defer dw.Done()
					added, err := addedFlags(ctx, c, in, mr)
					if err != nil { // asked again next time
						t.Complain(err)
						return
					}
					mu.Lock()
					flags[pr] = added
					mu.Unlock()
				}()
			}
		}
		for _, repo := range names {
			dw.Add(1)
			go func() {
				defer dw.Done()
				d := fetchDeploys(ctx, c, s.GitHub.Deploy, repo, byRepo[repo])
				mu.Lock()
				deploys[repo] = d
				mu.Unlock()
			}()
		}
		dw.Wait()
	}()

	me, prs, err := c.SearchPRs(ctx, "is:pr is:open "+mine(env.Bots)+" "+repos, mergeSelection)
	if err != nil {
		return t.Failed(err)
	}
	rows := mergeRows(env, me, s.GitHub.ReviewTeams, prs)
	fresh := []string{"#" + strings.Join(mergeFields, "\t")}
	for _, r := range rows {
		fresh = append(fresh, r.line())
		m.pullRequest(r.fields)
	}

	for _, l := range Lines(t.File("queued")) {
		f := strings.Fields(l)
		if len(f) == 0 {
			continue
		}
		for len(f) < 3 {
			f = append(f, "")
		}
		repo, number, enqueued := f[0], f[1], strings.Join(f[2:], " ")
		if slices.Contains(m.current, repo+"\t"+number+"\t"+enqueued) {
			continue
		}
		reason, url, title, ok := leftQueue(ctx, c, repo, number, enqueued)
		if !ok {
			m.current = append(m.current, repo+"\t"+number+"\t"+enqueued) // retried next time
			continue
		}
		if !t.Initialized() {
			continue
		}
		pr := repo + "#" + number
		switch reason {
		case "merged":
			notifyMerge("normal", "Merged", title+"\n"+pr, url, "", "")
		case "manual":
			notifyMerge("normal", "Removed from the merge queue", title+"\n"+pr, url, "", "")
		default:
			notifyMerge("critical", "Kicked out of the merge queue: "+strings.ReplaceAll(reason, "_", " "), title+"\n"+pr, url+"/checks", "", "")
		}
	}
	_ = Replace(t.File("queued"), joinLines(m.current))

	wg.Wait()
	now := time.Now().Unix()
	var deploying, deployed []string
	row := func(kind, state, at string, mr merged) string {
		return strings.Join([]string{kind, mr.repo, mr.number, "-", state, at, mr.additions,
			mr.deletions, "-", mr.url, "-", mr.title, "-", "-", "-", "-", "-", "-", "-", "-", "-"}, "\t")
	}
	// A flag of its own to enable (no ticket to tell it on): listed till then
	toEnable := func(pr string) bool { return len(notes.Pending(notes.Load(notes.Dir())["pr:"+pr])) > 0 }
	deployingRow := func(state string, mr merged) {
		deploying = append(deploying, row("deploying", state, mr.at, mr))
	}
	deployedRow := func(mr merged, reached string) {
		if n, _ := strconv.ParseInt(reached, 10, 64); now-n >= recentWindow && !toEnable(mr.repo+"#"+mr.number) {
			return
		}
		deployed = append(deployed, row("deployed", "DEPLOYED", reached, mr))
	}
	if mergedOK {
		m.noteFlags(mergedAll, flags)
		pending := map[string][]merged{}
		var names []string
		for _, mr := range mergedAll {
			pr := mr.repo + "#" + mr.number
			if m.has(pr + ":deployed") {
				m.keys = append(m.keys, pr+":deployed")
				for _, l := range Lines(deployedAt) {
					if f := strings.Split(l, "\t"); f[0] == pr && len(f) > 1 {
						deployedRow(mr, f[1])
						break
					}
				}
				continue
			}
			m.keepSeen(func(s string) bool { return strings.Contains(s, pr+":deploying@") }) // told already
			if pending[mr.repo] == nil {
				names = append(names, mr.repo)
			}
			pending[mr.repo] = append(pending[mr.repo], mr)
		}
		for _, repo := range sortLines(names, "-u") {
			d := deploys[repo]
			if d == nil || !d.ok || len(pending[repo]) == 0 {
				continue
			}
			byNumber := map[string]merged{}
			for _, mr := range pending[repo] {
				byNumber[mr.number] = mr
			}
			asked := d.asked
			for _, e := range d.entries {
				if e.index >= len(asked) {
					continue
				}
				mr, ok := byNumber[asked[e.index].number]
				if !ok {
					continue
				}
				pr := repo + "#" + mr.number
				switch e.status {
				case "deployed":
					m.keys = append(m.keys, pr+":deployed")
					if m.once(pr + ":deployed") {
						notifyMerge("normal", "Deployed to production", mr.title+"\n"+pr, mr.url, "", "")
						appendLines(deployedAt, pr+"\t"+e.released)
						deployedRow(mr, e.released)
					}
				case "deploying":
					m.keys = append(m.keys, pr+":deploying@"+d.runID)
					if m.once(pr + ":deploying@" + d.runID) {
						notifyMerge("normal", "Deploying to production", mr.title+"\n"+pr, mr.url, "", "")
					}
					deployingRow("DEPLOYING", mr)
				default:
					deployingRow("MERGED", mr)
				}
			}
		}
		for _, l := range Lines(t.Cache) { // merged too long ago to be searched for
			f := strings.Split(l, "\t")
			if f[0] == "deployed" && len(f) > 2 && toEnable(f[1]+"#"+f[2]) && !slices.ContainsFunc(mergedAll, func(mr merged) bool {
				return mr.repo == f[1] && mr.number == f[2]
			}) {
				deployed = append(deployed, l)
			}
		}
		m.deployedFlags(mergedAll, Lines(deployedAt))
		fresh = append(append(fresh, deploying...), deployed...)
		var kept []string
		for _, l := range Lines(deployedAt) {
			f := strings.Split(l, "\t")
			n := int64(0)
			if len(f) > 1 {
				n, _ = strconv.ParseInt(f[1], 10, 64)
			}
			if now-n < recentWindow || toEnable(f[0]) {
				kept = append(kept, l)
			}
		}
		_ = Replace(deployedAt, joinLines(kept))
	} else {
		// GitHub unreachable: what we told kept, and the deploying (and
		// deployed) ones we knew of
		told := regexp.MustCompile(`:(deployed|deploying@|flags$)`)
		m.keepSeen(told.MatchString)
		for _, l := range Lines(t.Cache) {
			if strings.HasPrefix(l, "deploying\t") || strings.HasPrefix(l, "deployed\t") {
				fresh = append(fresh, l)
			}
		}
	}

	// A new entry (or readiness) notifies again
	KeepSeen(m.seenFile, m.keys)
	t.Initialize()
	_ = t.write(joinLines(fresh))
	t.Emit(Emit, "merge-queue::changed")
	t.PrintCache()
	return 0
}

func (m *mergeState) hasFile(k string) bool { return slices.Contains(Lines(m.seenFile), k) }

// mergedSearch: oldest first; their head branches written to heads, for
// local-work: our clones may not have fetched the merge yet. ok: GitHub
// answered
func mergedSearch(ctx context.Context, c *github.Client, mine, repos, heads string) ([]merged, bool) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	var a struct {
		Search struct {
			Nodes []struct {
				Number, Additions, Deletions int
				Title, URL, MergedAt         string
				HeadRefName, HeadRefOid      string
				MergeCommit                  *struct{ OID string }
				Repository                   struct{ NameWithOwner string }
			}
		}
	}
	since := time.Now().AddDate(0, 0, -deployWindow).Format("2006-01-02")
	err := c.Query(ctx, `query($q: String!) {
  search(type: ISSUE_ADVANCED, first: 100, query: $q) {
    nodes {
      ... on PullRequest {
        number title url additions deletions mergedAt headRefName headRefOid
        mergeCommit { oid }
        repository { nameWithOwner }
      }
    }
  }
}`, map[string]any{"q": "is:pr is:merged " + mine + " merged:>=" + since + " " + repos}, &a)
	if err != nil {
		return nil, false
	}
	var out []merged
	var headLines []string
	for _, n := range a.Search.Nodes {
		if n.MergeCommit == nil {
			continue
		}
		at, err := time.Parse(time.RFC3339, n.MergedAt)
		if err != nil {
			return nil, false
		}
		out = append(out, merged{repo: n.Repository.NameWithOwner, number: strconv.Itoa(n.Number), commit: n.MergeCommit.OID,
			at: strconv.FormatInt(at.Unix(), 10), additions: strconv.Itoa(n.Additions), deletions: strconv.Itoa(n.Deletions),
			url: n.URL, title: breaks.Replace(n.Title), branch: n.HeadRefName, mergedAt: at.Unix()})
		headLines = append(headLines, strings.Join([]string{n.Repository.NameWithOwner, breaks.Replace(n.HeadRefName), breaks.Replace(n.HeadRefOid)}, "\t"))
	}
	slices.SortStableFunc(out, func(a, b merged) int { return cmp.Compare(a.mergedAt, b.mergedAt) })
	_ = Replace(heads, joinLines(headLines))
	return out, true
}

// workflowRun: created, updated: RFC 3339, in UTC: compared as they are
type workflowRun struct {
	ID        int64
	Event     string
	HeadSHA   string `json:"head_sha"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func workflowRuns(ctx context.Context, c *github.Client, repo, workflow, query string) ([]workflowRun, error) {
	var a struct {
		WorkflowRuns []workflowRun `json:"workflow_runs"`
	}
	err := c.REST(ctx, "GET", "repos/"+repo+"/actions/workflows/"+workflow+"/runs?"+query, nil, &a)
	return a.WorkflowRuns, err
}

// deployedBy: the commit a run of the deploy workflow deploys: the last of
// the default branch the tested workflow had passed when it was created.
// "": not known
func deployedBy(ctx context.Context, c *github.Client, repo, branch, tested string, run workflowRun) string {
	passed, err := workflowRuns(ctx, c, repo, tested,
		"branch="+url.QueryEscape(branch)+"&status=success&per_page=30&created=%3C%3D"+run.CreatedAt)
	if err != nil {
		return ""
	}
	latest, sha := "", ""
	for _, r := range passed {
		if r.UpdatedAt <= run.CreatedAt && (sha == "" || r.CreatedAt >= latest) {
			latest, sha = r.CreatedAt, r.HeadSHA
		}
	}
	return sha
}

// didDeploy: a run succeeds having skipped its deploy too (none to do, held
// back): job, step: those to have succeeded ("": any)
func didDeploy(ctx context.Context, c *github.Client, repo, job, step string, run workflowRun) (bool, error) {
	if job == "" {
		return true, nil
	}
	var a struct {
		Jobs []struct {
			Name, Conclusion string
			Steps            []struct{ Name, Conclusion string }
		}
	}
	if err := c.REST(ctx, "GET", fmt.Sprintf("repos/%s/actions/runs/%d/jobs?per_page=100", repo, run.ID), nil, &a); err != nil {
		return false, err
	}
	for _, j := range a.Jobs {
		if j.Name != job || j.Conclusion != "success" {
			continue
		}
		if step == "" {
			return true, nil
		}
		for _, s := range j.Steps {
			if s.Name == step && s.Conclusion == "success" {
				return true, nil
			}
		}
	}
	return false, nil
}

// lastDeploy: the last run that deployed, since the first of prs merged.
// Those run by hand left out: they may deploy any commit, untold
func lastDeploy(ctx context.Context, c *github.Client, deploy settings.Deploy, repo string, prs []merged) (last workflowRun, ok bool) {
	first := slices.MinFunc(prs, func(a, b merged) int { return cmp.Compare(a.mergedAt, b.mergedAt) })
	since := time.Unix(first.mergedAt, 0).UTC().Format(time.RFC3339)
	runs, err := workflowRuns(ctx, c, repo, deploy.Workflow, "status=success&per_page=10")
	if err != nil {
		return last, false
	}
	for _, run := range runs {
		if run.CreatedAt < since {
			break
		}
		if run.Event == "workflow_dispatch" {
			continue
		}
		if did, err := didDeploy(ctx, c, repo, deploy.Job, deploy.Step, run); did || err != nil {
			return run, did
		}
	}
	return last, false
}

// fetchDeploys: where a repository's merged ones stand: deployed, in its
// latest GitHub release or in the commit its last deploy deployed (a release
// may fail to be published, or come late); deploying, in the one a deploy
// under way does
func fetchDeploys(ctx context.Context, c *github.Client, deploy settings.Deploy, repo string, prs []merged) *deploysOf {
	d := &deploysOf{asked: prs}
	if len(prs) == 0 {
		return d
	}
	ctx30, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	doing, done, doneAt := "", "", ""
	if deploy.Workflow != "" && deploy.Tested != "" {
		running, _ := workflowRuns(ctx30, c, repo, deploy.Workflow, "status=in_progress&per_page=1")
		last, deployed := lastDeploy(ctx30, c, deploy, repo, prs)
		if len(running) > 0 {
			d.runID = strconv.FormatInt(running[0].ID, 10)
		}
		var info struct {
			DefaultBranch string `json:"default_branch"`
		}
		if (len(running) > 0 || deployed) && c.REST(ctx30, "GET", "repos/"+repo, nil, &info) == nil && info.DefaultBranch != "" {
			if len(running) > 0 {
				doing = deployedBy(ctx30, c, repo, info.DefaultBranch, deploy.Tested, running[0])
			}
			if deployed {
				done, doneAt = deployedBy(ctx30, c, repo, info.DefaultBranch, deploy.Tested, last), last.UpdatedAt
			}
		}
	}

	// In the release: the merge commit behind (or at) its tag. In a deploy:
	// at least as far behind the default branch as the commit it deploys
	var aliases, deploys strings.Builder
	for i, p := range prs {
		fmt.Fprintf(&aliases, "p%d: compare(headRef: %q) { status behindBy } ", i, p.commit)
	}
	for alias, sha := range map[string]string{"doing": doing, "done": done} {
		if sha != "" {
			fmt.Fprintf(&deploys, "%s: compare(headRef: %q) { status behindBy } ", alias, sha)
		}
	}
	type compare struct {
		Status   string
		BehindBy int
	}
	var a struct {
		Repository struct {
			LatestRelease *struct {
				PublishedAt string
				Tag         map[string]*compare
			}
			Main map[string]*compare
		}
	}
	owner, name, _ := strings.Cut(repo, "/")
	ctx60, cancel60 := context.WithTimeout(ctx, 60*time.Second)
	defer cancel60()
	if c.Query(ctx60, `
    query($owner: String!, $name: String!) { repository(owner: $owner, name: $name) {
      latestRelease { publishedAt tag { `+aliases.String()+` } }
      main: defaultBranchRef { `+aliases.String()+deploys.String()+` }
    } }`, map[string]any{"owner": owner, "name": name}, &a) != nil {
		return d // GitHub unreachable: retried next time
	}
	d.ok = true
	main := a.Repository.Main
	tag, published := map[string]*compare{}, ""
	if r := a.Repository.LatestRelease; r != nil && r.Tag != nil {
		tag, published = r.Tag, r.PublishedAt
	}
	if published == "" && doing == "" && done == "" { // no deploy to tell: not tracked
		return d
	}
	in := func(c *compare) bool { return c != nil && (c.Status == "BEHIND" || c.Status == "IDENTICAL") }
	within := func(p, deploy *compare) bool { return in(p) && in(deploy) && deploy.BehindBy <= p.BehindBy }
	for i := range prs {
		p := fmt.Sprintf("p%d", i)
		status, at := "merged", ""
		switch {
		case in(tag[p]):
			status, at = "deployed", published
		case within(main[p], main["done"]):
			status, at = "deployed", doneAt
		case within(main[p], main["doing"]):
			status = "deploying"
		}
		since := int64(0)
		if at != "" {
			t, err := time.Parse(time.RFC3339, at)
			if err != nil {
				d.ok = false
				return d
			}
			since = t.Unix()
		}
		d.entries = append(d.entries, deployed{i, status, strconv.FormatInt(since, 10)})
	}
	return d
}

// leftQueue: why: merged, else GitHub's reason (manual, …) or its state,
// lowercased; its url, its title. ok: GitHub answered
func leftQueue(ctx context.Context, c *github.Client, repo, number, enqueued string) (reason, url, title string, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	owner, name, _ := strings.Cut(repo, "/")
	n, err := strconv.Atoi(number)
	if err != nil {
		return "", "", "", false
	}
	var a struct {
		Repository struct {
			PullRequest *struct {
				Merged        bool
				State         string
				Title         *string
				URL           string
				TimelineItems struct {
					Nodes []struct {
						Reason    *string
						CreatedAt string
					}
				}
			}
		}
	}
	if c.Query(ctx, `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      merged state title url
      timelineItems(itemTypes: [REMOVED_FROM_MERGE_QUEUE_EVENT], last: 1) {
        nodes { ... on RemovedFromMergeQueueEvent { reason createdAt } }
      }
    }
  }
}`, map[string]any{"owner": owner, "name": name, "number": n}, &a) != nil {
		return "", "", "", false
	}
	p := a.Repository.PullRequest
	if p == nil || p.Title == nil {
		return "", "", "", false
	}
	reason = strings.ToLower(p.State)
	since, _ := time.Parse(time.RFC3339, enqueued)
	events := p.TimelineItems.Nodes
	if len(events) > 0 {
		if at, err := time.Parse(time.RFC3339, events[0].CreatedAt); err == nil && at.Before(since) { // it left before, too
			events = nil
		}
	}
	switch {
	case p.Merged:
		reason = "merged"
	case len(events) > 0 && events[0].Reason != nil:
		reason = *events[0].Reason
	case p.State == "OPEN": // GitHub's search late (still in it), or its event
		return "", "", "", false
	}
	return breaks.Replace(reason), breaks.Replace(p.URL), breaks.Replace(*p.Title), true
}

var unknownWait = 2 * time.Second // tests: less

// mergePartial: --unknown, --pr: told as a full run would, nothing
// forgotten. One merged or closed meanwhile: a full run
func mergePartial(t *T, c *github.Client, m *mergeState, env github.DetailsEnv, teams []string, targets [][2]string) int {
	if len(targets) == 0 {
		t.PrintCache()
		return 0
	}
	var aliases strings.Builder
	for i, tg := range targets {
		owner, name, _ := strings.Cut(tg[0], "/")
		fmt.Fprintf(&aliases, "p%d: repository(owner: \"%s\", name: \"%s\") { pullRequest(number: %s) { id %s } } ", i, owner, name, tg[1], mergeSelection)
	}
	// Its mergeability UNKNOWN still (GitHub works it out each time it
	// moves): asked again, a few times, before its row lands
	var rows []mergeRow
	for attempt := 1; attempt <= 4; attempt++ {
		if attempt > 1 {
			time.Sleep(unknownWait)
		}
		me, prs, err := c.PRsByAlias(t.Ctx(), aliases.String(), len(targets))
		if err != nil {
			return t.Failed(err)
		}
		rows = mergeRows(env, me, teams, prs)
		if !slices.ContainsFunc(rows, func(r mergeRow) bool { return r.fields["kind"] == "other" && r.fields["state"] == "UNKNOWN" }) {
			break
		}
	}
	if len(rows) != len(targets) {
		t.Unlock()
		t.tracked = false
		*t = T{Name: t.Name, Out: t.Out, Errs: t.Errs, ctx: t.ctx}
		return mergeQueue(t, nil)
	}
	fresh := map[string]string{}
	var order []string
	for _, r := range rows {
		m.pullRequest(r.fields)
		k := r.fields["repo"] + "\t" + r.fields["number"]
		if _, ok := fresh[k]; !ok {
			order = append(order, k)
		}
		fresh[k] = r.line()
	}
	done := map[string]bool{}
	var out []string
	for _, l := range Lines(t.Cache) {
		f := strings.SplitN(l, "\t", 4)
		if len(f) > 2 && (f[0] == "other" || f[0] == "ready" || f[0] == "queued") {
			if row, ok := fresh[f[1]+"\t"+f[2]]; ok {
				out = append(out, row)
				done[f[1]+"\t"+f[2]] = true
				continue
			}
		}
		out = append(out, l)
	}
	for _, k := range order {
		if !done[k] {
			out = append(out, fresh[k])
		}
	}
	_ = t.write(joinLines(out))
	t.Emit(Emit, "merge-queue::changed")
	t.PrintCache()
	return 0
}
