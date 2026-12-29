package track

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/github"
)

type obj = map[string]any

func nodes(n ...any) obj { return obj{"nodes": append([]any{}, n...)} }

// checks: a commit's, given their states
func checks(states ...string) obj {
	var all []any
	for i, s := range states {
		all = append(all, obj{"id": fmt.Sprint("c", i), "state": s})
	}
	return obj{"statusCheckRollup": obj{"head": nodes(all...), "tail": nodes()}}
}

// botCheck: a review workflow's
func botCheck(status string, conclusion any) obj {
	return obj{"statusCheckRollup": obj{"tail": nodes(), "head": nodes(obj{"id": "b", "name": "review", "status": status, "conclusion": conclusion,
		"checkSuite": obj{"workflowRun": obj{"createdAt": "2026-12-01T10:00:00Z", "workflow": obj{"databaseId": 7, "name": "Bot review"}}}})}}
}

func onCommit(rollup obj) obj { return obj{"commits": nodes(obj{"commit": rollup})} }

func approvedFor(team string) obj {
	return obj{"latestReviews": nodes(obj{"state": "APPROVED", "author": obj{"__typename": "User", "login": "ada"},
		"onBehalfOf": nodes(obj{"combinedSlug": team})})}
}

// botApproved: by helper, at commit
func botApproved(commit string) obj {
	return obj{"latestReviews": nodes(obj{"state": "APPROVED", "author": obj{"__typename": "User", "login": "helper"}, "commit": obj{"oid": commit}})}
}

// openPR: one of mine in acme/api, ready to enqueue but for what's given
func openPR(number int, but ...obj) obj {
	p := obj{"id": fmt.Sprint("PR", number), "number": number, "state": "OPEN", "title": fmt.Sprint("Title ", number),
		"url": fmt.Sprint("https://github.com/acme/api/pull/", number), "baseRefName": "main", "headRefName": "branch", "headRefOid": "h1",
		"mergeable": "MERGEABLE", "reviewDecision": "APPROVED", "updatedAt": "2026-12-01T10:00:00Z", "author": obj{"login": "me"},
		"repository":     obj{"nameWithOwner": "acme/api"},
		"reviewRequests": nodes(obj{"requestedReviewer": obj{"__typename": "Team", "combinedSlug": "acme/Core"}})}
	maps.Copy(p, approvedFor("acme/core"))
	maps.Copy(p, onCommit(checks("SUCCESS")))
	for _, b := range but {
		maps.Copy(p, b)
	}
	return p
}

func queuedAs(position int, state, enqueued string, more ...obj) obj {
	e := obj{"position": position, "state": state, "enqueuedAt": enqueued}
	for _, m := range more {
		maps.Copy(e, m)
	}
	return obj{"mergeQueueEntry": e}
}

func decode(t *testing.T, all ...obj) []github.PR {
	t.Helper()
	b, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	var prs []github.PR
	if err := json.Unmarshal(b, &prs); err != nil {
		t.Fatal(err)
	}
	return prs
}

var mergeEnv = github.DetailsEnv{ReviewWorkflows: []string{"Bot review"}, Bots: []string{"helper"}}

// What keeps one from the queue: the first of its blockers, whatever comes
// after.
func TestMergeRowsBlocker(t *testing.T) {
	failing, pending := onCommit(checks("SUCCESS", "FAILURE")), onCommit(checks("PENDING"))
	undecided, changes := obj{"reviewDecision": "REVIEW_REQUIRED"}, obj{"reviewDecision": "CHANGES_REQUESTED"}
	conflict := obj{"mergeable": "CONFLICTING"}
	alone := obj{"reviewRequests": nodes(), "latestReviews": nodes()}
	bot := obj{"reviewRequests": nodes(obj{"requestedReviewer": obj{"__typename": "User", "login": "helper"}}), "latestReviews": nodes()}
	for _, c := range []struct {
		name                string
		but                 []obj
		kind, state, review string
	}{
		{"nothing", nil, "ready", "READY", "APPROVED"},
		{"a draft, all else wrong", []obj{{"isDraft": true}, conflict, failing, changes}, "other", "DRAFT", "CONFLICT"},
		{"a draft", []obj{{"isDraft": true}, changes}, "other", "DRAFT", "DRAFT"},
		{"conflicts, CI failing", []obj{conflict, failing, changes}, "other", "CONFLICT", "CONFLICT"},
		{"CI failing, changes requested", []obj{failing, changes}, "other", "CHECKS_FAILING", "CHANGES_REQUESTED"},
		{"changes requested, CI running", []obj{changes, pending}, "other", "CHANGES_REQUESTED", "CHANGES_REQUESTED"},
		{"CI running, no review", []obj{pending, undecided}, "other", "CHECKS_PENDING", "REVIEW_REQUIRED"},
		{"a bot reviewing", []obj{onCommit(botCheck("IN_PROGRESS", nil))}, "other", "BOT_REVIEWING", "BOT_REVIEWING"},
		{"a bot reviewing again what it approved", []obj{onCommit(botCheck("IN_PROGRESS", nil)), botApproved("h1")}, "ready", "READY", "APPROVED"},
		{"a bot reviewing what's pushed since it approved", []obj{onCommit(botCheck("IN_PROGRESS", nil)), botApproved("h0")}, "other", "BOT_REVIEWING", "BOT_REVIEWING"},
		{"a bot's review failed", []obj{onCommit(botCheck("COMPLETED", "FAILURE"))}, "other", "BOT_REVIEW_FAILED", "BOT_REVIEW_FAILED"},
		{"a bot's review done", []obj{onCommit(botCheck("COMPLETED", "SUCCESS"))}, "ready", "READY", "APPROVED"},
		{"no one asked", []obj{undecided, alone}, "other", "NO_REVIEWER", "NO_REVIEWER"},
		{"a bot alone asked", []obj{undecided, bot}, "other", "NO_REVIEWER", "NO_REVIEWER"},
		{"a review to come", []obj{undecided}, "other", "REVIEW_REQUIRED", "REVIEW_REQUIRED"},
		{"mergeability worked out still", []obj{{"mergeable": "UNKNOWN"}}, "other", "UNKNOWN", "APPROVED"},
		{"queued, whatever else", []obj{queuedAs(1, "QUEUED", "t1"), failing}, "queued", "QUEUED", "APPROVED"},
	} {
		rows := mergeRows(mergeEnv, "me", nil, decode(t, openPR(1, c.but...)))
		if len(rows) != 1 {
			t.Errorf("%s: %d rows", c.name, len(rows))
			continue
		}
		f := rows[0].fields
		if f["kind"] != c.kind || f["state"] != c.state || f["review"] != c.review {
			t.Errorf("%s: got %s %s, review %s; want %s %s, review %s", c.name, f["kind"], f["state"], f["review"], c.kind, c.state, c.review)
		}
		if updated := "1796119200"; c.kind != "queued" && f["time"] != updated {
			t.Errorf("%s: time %q, want its last update's, %s", c.name, f["time"], updated)
		}
	}
}

func TestMergeRowsOrder(t *testing.T) {
	at := func(day int) obj { return obj{"updatedAt": fmt.Sprintf("2026-12-%02dT10:00:00Z", day)} }
	draft, failing := obj{"isDraft": true}, onCommit(checks("FAILURE"))
	rows := mergeRows(mergeEnv, "me", nil, decode(t,
		openPR(1, queuedAs(5, "QUEUED", "t")), openPR(2, queuedAs(2, "QUEUED", "t")),
		openPR(9), openPR(4),
		openPR(5, failing), openPR(6, draft, at(1)), openPR(7, draft, at(3)),
		openPR(8, obj{"state": "MERGED"})))
	var got []string
	for _, r := range rows {
		got = append(got, r.fields["number"])
	}
	if want := []string{"7", "6", "5", "4", "9", "2", "1"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestMergeRowsTeams(t *testing.T) {
	unasked := obj{"reviewRequests": nodes()}
	once := obj{"timelineItems": nodes(obj{"requestedReviewer": obj{"combinedSlug": "acme/core"}})}
	for _, c := range []struct {
		name            string
		teams           []string
		but             []obj
		asked, approved string
	}{
		{"no teams of mine", nil, nil, "-", "-"},
		{"asked and approved, whatever the case", []string{"Acme/CORE"}, nil, "yes", "yes"},
		{"never asked", []string{"acme/core"}, []obj{unasked}, "no", "yes"},
		{"asked once, reviewed since", []string{"acme/core"}, []obj{unasked, once}, "yes", "yes"},
		{"approved for another team", []string{"acme/core"}, []obj{approvedFor("acme/ops")}, "yes", "no"},
		{"a draft", []string{"acme/core"}, []obj{unasked, {"isDraft": true}}, "-", "yes"},
		{"queued", []string{"acme/core"}, []obj{unasked, queuedAs(1, "QUEUED", "t")}, "-", "yes"},
	} {
		f := mergeRows(mergeEnv, "me", c.teams, decode(t, openPR(1, c.but...)))[0].fields
		if f["teams"] != c.asked || f["team_approved"] != c.approved {
			t.Errorf("%s: asked %s, approved %s; want %s, %s", c.name, f["teams"], f["team_approved"], c.asked, c.approved)
		}
	}
}

// mergeWorld: merge-queue on a fake GitHub
type mergeWorld struct {
	*world
	dir    string // its state
	github struct {
		open, merged []obj
		left         map[string]obj // by number, those out of the queue
		released     []string       // the merge commits in the latest release
		releasedAt   time.Time
		deploying    []string // those in the deploy under way (none: no run)
		done         []obj    // the deploy workflow's successful runs, the last first
		jobs         []obj    // each one's
		noRelease    bool
		files        map[string]string // the flags' file, by expression (m1:flags.rb)
		down         []string          // the questions failing, a part of each
		answered     func(q string)
	}
}

func newMergeWorld(t *testing.T, settings string) *mergeWorld {
	t.Helper()
	w := &mergeWorld{world: newWorld(t, settings)}
	w.dir = w.state("github", "merge-queue")
	w.fakeGitHub(w.serve)
	wait := unknownWait
	unknownWait = time.Millisecond
	t.Cleanup(func() { unknownWait = wait })
	return w
}

var aliased = regexp.MustCompile(`(p\d+): repository\(owner: "acme", name: "api"\) \{ pullRequest\(number: (\d+)\)`)
var compared = regexp.MustCompile(`(p\d+|doing|done): compare\(headRef: "([^"]+)"\)`)

func (w *mergeWorld) serve(rw http.ResponseWriter, r *http.Request) {
	g := &w.github
	asked := question(r)
	q := r.URL.RequestURI() + " " + asked.Query + " " + fmt.Sprint(asked.Variables["q"])
	if slices.ContainsFunc(g.down, func(d string) bool { return strings.Contains(q, d) }) {
		http.Error(rw, "down", http.StatusBadGateway)
		return
	}
	var data any
	switch {
	case strings.Contains(q, "/workflows/deploy.yml/") && strings.Contains(q, "status=success"):
		data = obj{"workflow_runs": g.done}
	case strings.Contains(q, "/jobs?"):
		data = obj{"jobs": g.jobs}
	case strings.Contains(q, "/workflows/deploy.yml/"):
		runs := []obj{}
		if len(g.deploying) > 0 {
			runs = append(runs, obj{"id": 70, "created_at": "2026-12-01T12:00:00Z"})
		}
		data = obj{"workflow_runs": runs}
	case strings.Contains(q, "/workflows/tests.yml/"):
		// The second passed once the deploys had started: not what it deploys
		data = obj{"workflow_runs": []obj{
			{"head_sha": "tested", "created_at": "2026-12-01T10:00:00Z", "updated_at": "2026-12-01T11:00:00Z"},
			{"head_sha": "late", "created_at": "2026-12-01T11:00:00Z", "updated_at": "2099-12-01T13:00:00Z"}}}
	case strings.HasSuffix(r.URL.Path, "/repos/acme/api"):
		data = obj{"default_branch": "main"}
	case strings.Contains(q, "is:open"):
		data = obj{"data": obj{"viewer": obj{"login": "me"}, "search": obj{"issueCount": len(g.open), "nodes": g.open}}}
	case strings.Contains(q, "is:merged"):
		data = obj{"data": obj{"search": obj{"nodes": g.merged}}}
	case strings.Contains(q, "REMOVED_FROM_MERGE_QUEUE_EVENT"):
		data = obj{"data": obj{"repository": obj{"pullRequest": g.left[fmt.Sprint(asked.Variables["number"])]}}}
	case strings.Contains(q, "isTruncated"):
		blob := func(v string) any {
			if text, ok := g.files[fmt.Sprint(asked.Variables[v])]; ok {
				return obj{"text": text, "isTruncated": false}
			}
			return nil
		}
		data = obj{"data": obj{"repository": obj{"before": blob("before"), "after": blob("after")}}}
	case strings.Contains(q, "latestRelease"):
		tag, main := obj{}, obj{}
		for _, m := range compared.FindAllStringSubmatch(q, -1) {
			alias, commit := m[1], m[2]
			at := 5 // commits behind main: the deployed one 10, what it holds more
			if slices.Contains(g.deploying, commit) || strings.HasPrefix(commit, "old") {
				at = 20
			}
			if commit == "tested" {
				at = 10
			}
			main[alias] = obj{"status": "BEHIND", "behindBy": at}
			if alias == "doing" || alias == "done" {
				continue
			}
			tag[alias] = obj{"status": "AHEAD", "behindBy": 0}
			if slices.Contains(g.released, commit) {
				tag[alias] = obj{"status": "BEHIND", "behindBy": 3}
			}
		}
		var release any
		if !g.noRelease {
			release = obj{"publishedAt": g.releasedAt.UTC().Format(time.RFC3339), "tag": tag}
		}
		data = obj{"data": obj{"repository": obj{"main": main, "latestRelease": release}}}
	case aliased.MatchString(q):
		found := obj{"viewer": obj{"login": "me"}}
		for _, m := range aliased.FindAllStringSubmatch(q, -1) {
			found[m[1]] = obj{"pullRequest": nil}
			for _, p := range g.open {
				if fmt.Sprint(p["number"]) == m[2] {
					found[m[1]] = obj{"pullRequest": p}
				}
			}
		}
		data = obj{"data": found}
	default:
		w.t.Errorf("GitHub asked for: %s", q)
	}
	if g.answered != nil {
		g.answered(q)
	}
	answer(rw, data)
}

// run: its exit status, its rows (kind, number and state), what it notified
func (w *mergeWorld) run(args ...string) (code int, rows, told []string) {
	w.t.Helper()
	r := w.track("merge-queue", args...)
	for _, l := range r.rows {
		if f := strings.Split(l, "\t"); len(f) > 4 {
			rows = append(rows, f[0]+" "+f[2]+" "+f[4])
		}
	}
	return r.code, rows, r.told
}

// tells: a run, notifying want alone; its rows
func (w *mergeWorld) tells(when string, want ...string) []string {
	w.t.Helper()
	code, rows, told := w.run()
	if code != 0 {
		w.t.Errorf("%s: exit %d: %s", when, code, Lines(filepath.Join(w.dir, ".error")))
	}
	if !slices.Equal(told, want) {
		w.t.Errorf("%s: told\n%q\nwant\n%q", when, told, want)
	}
	return rows
}

const mergeSettings = `{"github": {"repos": ["acme/api"], "deploy": {"workflow": "deploy.yml", "tested": "tests.yml"}}}`

func notice(urgency, title string, number int, more, path string) string {
	return fmt.Sprintf("%s|%s|Title %d acme/api#%d%s|https://github.com/acme/api/pull/%d%s|-|-", urgency, title, number, number, more, number, path)
}

// fixable: with Fix with an agent
func fixable(title string, number int, path string) string {
	return strings.TrimSuffix(notice("normal", title, number, "", path), "-|-") + fmt.Sprint("acme/api|", number)
}

func TestMergeQueueBlocked(t *testing.T) {
	w := newMergeWorld(t, mergeSettings)
	open := func(but ...obj) { w.github.open = []obj{openPR(1, but...)} }
	conflict := obj{"mergeable": "CONFLICTING"}
	failing, pending := onCommit(checks("FAILURE")), onCommit(checks("PENDING"))
	ready := notice("normal", "Ready to enqueue", 1, "", "")

	open(conflict)
	w.tells("the first run, whatever it finds")
	w.tells("the same")
	open()
	w.tells("ready", ready)
	w.tells("ready still")
	open(obj{"mergeable": "UNKNOWN"})
	w.tells("its mergeability worked out again")
	open()
	w.tells("ready as before")
	open(failing)
	w.tells("CI failing", fixable("CI failing", 1, "/checks"))
	open(pending)
	w.tells("CI run again")
	open(failing)
	w.tells("failing again, on the same commit")
	open(failing, obj{"headRefOid": "h2"})
	w.tells("failing, on another", fixable("CI failing", 1, "/checks"))
	open(obj{"reviewDecision": "CHANGES_REQUESTED", "headRefOid": "h2"})
	w.tells("changes requested", fixable("Changes requested", 1, ""))
	open(conflict, obj{"headRefOid": "h2"})
	w.tells("conflicts", fixable("Conflicts with its base branch", 1, ""))
	open(obj{"headRefOid": "h2"})
	w.tells("ready anew", ready)
	open(pending)
	w.tells("CI run again")
	open(obj{"autoMergeRequest": obj{"enabledAt": "t"}})
	w.tells("ready, GitHub to enqueue it")
}

func TestMergeQueueTeams(t *testing.T) {
	w := newMergeWorld(t, `{"github": {"repos": ["acme/api"], "review_teams": ["acme/core", "acme/data"]}}`)
	w.tells("the first run")
	w.github.open = []obj{openPR(1, obj{"reviewRequests": nodes()}, approvedFor("acme/ops"))}
	noTeam := "normal|No team asked to review it|Title 1 acme/api#1 Request core/data|https://github.com/acme/api/pull/1|-|-"
	w.tells("approved, not by my teams", noTeam)
	w.tells("the same")
	w.github.open = []obj{openPR(1)}
	w.tells("by one of them", notice("normal", "Ready to enqueue", 1, "", ""))
}

func TestMergeQueueQueued(t *testing.T) {
	w := newMergeWorld(t, mergeSettings)
	w.tells("the first run")
	in := func(state, enqueued string, more ...obj) {
		w.github.open = []obj{openPR(1, queuedAs(2, state, enqueued, more...))}
	}
	commit := func(oid, state string) obj {
		c := checks(state)
		c["oid"] = oid
		return obj{"headCommit": c}
	}
	started := notice("normal", "Merge queue checks started", 1, ", position 2", "")
	failed := func(commit string) string {
		return "critical|Tests failing in the merge queue|Title 1 acme/api#1, position 2|https://github.com/acme/api/commit/" + commit + "/checks|-|-"
	}

	in("QUEUED", "t1", obj{"estimatedTimeToMerge": near + 1})
	w.tells("queued, far from merging")
	in("AWAITING_CHECKS", "t1", obj{"estimatedTimeToMerge": near}, commit("q1", "PENDING"))
	w.tells("its checks started, about to merge", started, notice("normal", "Merging in about 15 min", 1, ", position 2", ""))
	in("AWAITING_CHECKS", "t1", obj{"estimatedTimeToMerge": 60}, commit("q1", "FAILURE"))
	w.tells("tests failing", failed("q1"))
	w.tells("failing still")
	in("AWAITING_CHECKS", "t1", commit("q2", "FAILURE"))
	w.tells("failing, on another commit", failed("q2"))
	in("AWAITING_CHECKS", "t2")
	w.github.left = map[string]obj{"1": {"state": "OPEN", "title": "Title 1", "url": "https://github.com/acme/api/pull/1",
		"timelineItems": nodes(obj{"reason": "failed_checks"})}}
	w.tells("out and in again: a new entry", started, notice("critical", "Kicked out of the merge queue: failed checks", 1, "", "/checks"))
}

func TestMergeQueueLeft(t *testing.T) {
	for _, c := range []struct {
		name string
		left obj
		want string
	}{
		{"merged", obj{"merged": true, "state": "MERGED", "timelineItems": nodes(obj{"reason": "merge"})}, notice("normal", "Merged", 1, "", "")},
		{"taken out", obj{"state": "OPEN", "timelineItems": nodes(obj{"reason": "manual"})}, notice("normal", "Removed from the merge queue", 1, "", "")},
		{"kicked out", obj{"state": "OPEN", "timelineItems": nodes(obj{"reason": "failed_checks"})},
			notice("critical", "Kicked out of the merge queue: failed checks", 1, "", "/checks")},
		{"closed, no reason given", obj{"state": "CLOSED", "timelineItems": nodes()}, notice("critical", "Kicked out of the merge queue: closed", 1, "", "/checks")},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newMergeWorld(t, mergeSettings)
			w.github.open = []obj{openPR(1, queuedAs(1, "QUEUED", "t1"))}
			w.tells("queued")
			w.github.open = nil
			w.github.down = []string{"REMOVED_FROM_MERGE_QUEUE_EVENT"}
			w.tells("left, GitHub not telling why")
			w.github.down = nil
			c.left["title"], c.left["url"] = "Title 1", "https://github.com/acme/api/pull/1"
			w.github.left = map[string]obj{"1": c.left}
			w.tells("asked again", c.want)
			w.tells("told already")
		})
	}
}

// Open, nothing told of it leaving since it was queued: GitHub's search late.
// Asked again, told once known
func TestMergeQueueNotLeft(t *testing.T) {
	left := func(more obj) map[string]obj {
		more["state"], more["title"], more["url"] = "OPEN", "Title 1", "https://github.com/acme/api/pull/1"
		return map[string]obj{"1": more}
	}
	event := func(at string) obj {
		return obj{"timelineItems": nodes(obj{"reason": "failed_checks", "createdAt": at})}
	}
	w := newMergeWorld(t, mergeSettings)
	queued := []obj{openPR(1, queuedAs(1, "QUEUED", "2026-12-02T10:00:00Z"))}
	w.github.open = queued
	w.tells("queued")
	w.github.open = nil
	w.github.left = left(obj{"timelineItems": nodes()})
	w.tells("no reason")
	w.github.left = left(event("2026-12-01T10:00:00Z"))
	w.tells("out of it the day before")
	w.github.open = queued
	w.tells("in it still")
	w.github.open = nil
	w.github.left = left(event("2026-12-02T11:00:00Z"))
	w.tells("out of it since", notice("critical", "Kicked out of the merge queue: failed checks", 1, "", "/checks"))
}

func mergedPR(number int, commit string, ago time.Duration) obj {
	return obj{"number": number, "title": fmt.Sprint("Title ", number), "url": fmt.Sprint("https://github.com/acme/api/pull/", number),
		"mergedAt": time.Now().Add(-ago).UTC().Format(time.RFC3339), "headRefName": "branch", "headRefOid": "h1",
		"mergeCommit": obj{"oid": commit}, "repository": obj{"nameWithOwner": "acme/api"}}
}

func TestMergeQueueDeployed(t *testing.T) {
	w := newMergeWorld(t, mergeSettings)
	w.tells("the first run")
	g := &w.github
	rows := func(when string, got []string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: rows %q, want %q", when, got, want)
		}
	}
	g.releasedAt = time.Now().Add(-time.Hour)
	g.merged = []obj{mergedPR(2, "m2", time.Hour), mergedPR(1, "m1", 2*time.Hour)}
	rows("merged", w.tells("merged"), "deploying 1 MERGED", "deploying 2 MERGED")
	g.deploying = []string{"m1"}
	rows("deploying", w.tells("one deploying", notice("normal", "Deploying to production", 1, "", "")), "deploying 1 DEPLOYING", "deploying 2 MERGED")
	w.tells("the same")

	g.down = []string{"is:merged"}
	rows("down", w.tells("GitHub not telling the merged ones"), "deploying 1 DEPLOYING", "deploying 2 MERGED")
	g.down = []string{"latestRelease"}
	w.tells("nor the deploys")
	g.down = nil
	w.tells("back: not told again")

	g.deploying, g.released = nil, []string{"m1"}
	rows("deployed", w.tells("one deployed", notice("normal", "Deployed to production", 1, "", "")), "deploying 2 MERGED", "deployed 1 DEPLOYED")
	g.down = []string{"is:merged"}
	rows("down", w.tells("down again"), "deploying 2 MERGED", "deployed 1 DEPLOYED")
	g.down = nil
	rows("listed", w.tells("the same"), "deploying 2 MERGED", "deployed 1 DEPLOYED")

	at := fmt.Sprintf("acme/api#1\t%d\n", time.Now().Unix()-recentWindow)
	if err := os.WriteFile(filepath.Join(w.dir, "deployed"), []byte(at), 0o644); err != nil {
		t.Fatal(err)
	}
	rows("long deployed", w.tells("a while after"), "deploying 2 MERGED")
}

// GitHub down: its rows kept, stale, and nothing forgotten.
func TestMergeQueueDown(t *testing.T) {
	w := newMergeWorld(t, mergeSettings)
	w.tells("the first run")
	w.github.open = []obj{openPR(1)}
	w.tells("ready", notice("normal", "Ready to enqueue", 1, "", ""))
	w.github.down = []string{"is:open"}
	for _, args := range [][]string{nil, {"--cached"}} {
		code, rows, told := w.run(args...)
		if code != 1 || !slices.Equal(rows, []string{"ready 1 READY"}) || told != nil {
			t.Errorf("down, %q: exit %d, rows %q, told %q", args, code, rows, told)
		}
	}
	w.github.down = nil
	w.tells("back")
	if code, _, _ := w.run("--cached"); code != 0 {
		t.Errorf("back, --cached: exit %d", code)
	}
}

func TestMergeQueuePartial(t *testing.T) {
	w := newMergeWorld(t, mergeSettings)
	g := &w.github
	draft := obj{"isDraft": true}
	g.open = []obj{openPR(1, draft), openPR(2, draft)}
	w.tells("the first run")

	g.open = []obj{openPR(1), openPR(2)}
	code, rows, told := w.run("--pr", "acme/api#1")
	ready := func(n int) string { return notice("normal", "Ready to enqueue", n, "", "") }
	if code != 0 || !slices.Contains(rows, "ready 1 READY") || !slices.Contains(rows, "other 2 DRAFT") || !slices.Equal(told, []string{ready(1)}) {
		t.Errorf("one alone: exit %d, rows %q, told %q", code, rows, told)
	}
	w.tells("then all: what's told already isn't", ready(2))

	g.open = []obj{openPR(1, obj{"mergeable": "UNKNOWN"}), openPR(2)}
	w.tells("one worked out")
	asked := 0
	g.answered = func(string) {
		if asked++; asked == 2 {
			g.open = []obj{openPR(1), openPR(2)}
		}
	}
	if _, rows, told := w.run("--unknown"); asked != 3 || !slices.Equal(rows, []string{"ready 1 READY", "ready 2 READY"}) || told != nil {
		t.Errorf("--unknown: asked %d times, rows %q, told %q", asked, rows, told)
	}
	g.answered = nil

	g.open = []obj{openPR(2)}
	if _, rows, _ := w.run("--pr", "acme/api#1"); !reflect.DeepEqual(rows, []string{"ready 2 READY"}) {
		t.Errorf("one closed meanwhile: rows %q", rows)
	}
	for _, args := range [][]string{{"--pr"}, {"--pr", "acme/api"}} {
		if code, _, _ := w.run(args...); code != 2 {
			t.Errorf("%q: exit %d", args, code)
		}
	}
}

func TestMergeQueueUnconfigured(t *testing.T) {
	w := newMergeWorld(t, `{}`)
	for i, want := range [][]string{{"notify-send"}, nil} {
		if code, _, told := w.run(); code != 2 || !slices.Equal(told, want) {
			t.Errorf("run %d: exit %d, told %q, want %q", i, code, told, want)
		}
	}
}

// Deployed, no release holding it: told by the last run that deployed, and
// git's history
func TestMergeQueueDeployedByRun(t *testing.T) {
	settings := strings.Replace(mergeSettings, `"tests.yml"`, `"tests.yml", "job": "prod / Ship", "step": "Deploy"`, 1)
	ended := time.Now().Add(-10 * time.Minute).UTC().Truncate(time.Second)
	run := func(event string) obj {
		return obj{"id": 71, "event": event, "created_at": ended.Add(-5 * time.Minute).Format(time.RFC3339), "updated_at": ended.Format(time.RFC3339)}
	}
	jobs := func(job, step string) []obj {
		return []obj{{"name": "staging / Ship", "conclusion": "success", "steps": []obj{{"name": "Deploy", "conclusion": "success"}}},
			{"name": "prod / Ship", "conclusion": job, "steps": []obj{{"name": "Setup", "conclusion": "success"}, {"name": "Deploy", "conclusion": step}}}}
	}
	before := run("schedule")
	before["created_at"] = "2026-01-01T00:00:00Z"
	for name, c := range map[string]struct {
		settings  string
		run       obj
		jobs      []obj
		noRelease bool
		deployed  bool
	}{
		"deployed":              {settings, run("schedule"), jobs("success", "success"), false, true},
		"no releases at all":    {settings, run("schedule"), jobs("success", "success"), true, true},
		"its deploy skipped":    {settings, run("schedule"), jobs("success", "skipped"), false, false},
		"its job failed":        {settings, run("schedule"), jobs("failure", "success"), false, false},
		"no job to look at":     {mergeSettings, run("schedule"), nil, false, true},
		"by hand":               {settings, run("workflow_dispatch"), jobs("success", "success"), false, false},
		"before any was merged": {settings, before, jobs("success", "success"), false, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newMergeWorld(t, c.settings)
			w.tells("the first run")
			g := &w.github
			g.releasedAt, g.noRelease, g.done, g.jobs = time.Now().Add(-time.Hour), c.noRelease, []obj{c.run}, c.jobs
			// new: merged since the commit deployed
			g.merged = []obj{mergedPR(2, "new", 30*time.Minute), mergedPR(1, "old", 40*time.Minute)}
			if !c.deployed {
				if got := w.tells("not deployed"); !slices.Equal(got, []string{"deploying 1 MERGED", "deploying 2 MERGED"}) {
					t.Errorf("rows %q", got)
				}
				return
			}
			if got := w.tells("deployed", notice("normal", "Deployed to production", 1, "", "")); !slices.Equal(got, []string{"deploying 2 MERGED", "deployed 1 DEPLOYED"}) {
				t.Errorf("rows %q", got)
			}
			since := fmt.Sprintf("acme/api#1\t%d", ended.Unix())
			if got := Lines(filepath.Join(w.dir, "deployed")); !slices.Equal(got, []string{since}) {
				t.Errorf("since %q, want %q", got, since)
			}
		})
	}
}

func TestMergeRowsBase(t *testing.T) {
	in := func(branch string) obj {
		return obj{"repository": obj{"nameWithOwner": "acme/api", "defaultBranchRef": obj{"name": branch}}}
	}
	for want, but := range map[string]obj{"-": in("main"), "main": in("trunk")} {
		if got := mergeRows(mergeEnv, "me", nil, decode(t, openPR(1, but)))[0].fields["base"]; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
