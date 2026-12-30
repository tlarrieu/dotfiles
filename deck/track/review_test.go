package track

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/archive"
	"deck/github"
)

func TestChangedSince(t *testing.T) {
	pr := func(js string) *github.PR {
		var p github.PR
		if err := json.Unmarshal([]byte(js), &p); err != nil {
			t.Fatal(err)
		}
		return &p
	}
	history := `"history": {"nodes": [
	  {"commit": {"oid": "a1", "committedDate": "2026-12-01T10:00:00Z", "parents": {"totalCount": 1}}},
	  {"commit": {"oid": "b2", "committedDate": "2026-12-02T10:00:00Z", "parents": {"totalCount": 1}}},
	  {"commit": {"oid": "c3", "committedDate": "2026-12-04T10:00:00Z", "parents": {"totalCount": 2}}},
	  {"commit": {"oid": "d4", "committedDate": "2026-12-03T10:00:00Z", "parents": {"totalCount": 1}}}]}`
	review := func(oid, at string) string {
		return `"latestReviews": {"nodes": [{"author": {"login": "someone"}, "submittedAt": "2026-11-01T00:00:00Z", "commit": {"oid": "zz"}},
		  {"author": {"login": "pat"}, "submittedAt": "` + at + `", "commit": {"oid": "` + oid + `"}}]}`
	}
	approval := `, "latestOpinionatedReviews": {"nodes": [{"author": {"login": "pat"}, "state": "APPROVED"}]}`
	approved := review("a1", "2026-12-01T12:00:00Z") + approval
	thread := func(by, latest string, resolved bool) string {
		return fmt.Sprintf(`, "reviewThreads": {"nodes": [{"isResolved": %t, "comments": {"nodes": [{"state": "SUBMITTED", "author": {"login": %q}}]},
		  "latest": {"nodes": [{"id": %q}]}}]}`, resolved, by, latest)
	}
	for _, c := range []struct {
		name, js, want string
	}{
		{"none of mine", `{` + history + `}`, ""},
		{"commits after it, merges aside: the first", `{` + history + `, ` + review("a1", "2026-12-01T12:00:00Z") + `}`, "2026-12-02T10:00:00Z"},
		{"commits after it, before it was submitted: then", `{` + history + `, ` + review("a1", "2026-12-02T12:00:00Z") + `}`, "2026-12-02T12:00:00Z"},
		{"only a merge after it", `{"history": {"nodes": [
		  {"commit": {"oid": "a1", "committedDate": "2026-12-01T10:00:00Z", "parents": {"totalCount": 1}}},
		  {"commit": {"oid": "c3", "committedDate": "2026-12-04T10:00:00Z", "parents": {"totalCount": 2}}}]}, ` + review("a1", "2026-12-01T12:00:00Z") + `}`, ""},
		{"its commit gone: force-pushed", `{` + history + `, ` + review("gone", "2026-12-05T00:00:00Z") + `}`, "2026-12-05T00:00:00Z"},
		{"approved", `{` + history + `, ` + review("a1", "2026-12-01T12:00:00Z") +
			`, "latestOpinionatedReviews": {"nodes": [{"author": {"login": "pat"}, "state": "APPROVED"}]}}`, ""},
		{"approved, a thread of mine open", `{` + history + `, ` + approved + thread("pat", "c", false) + `}`, "2026-12-02T10:00:00Z"},
		{"approved, it resolved", `{` + history + `, ` + approved + thread("pat", "c", true) + `}`, ""},
		{"approved, it acknowledged", `{` + history + `, ` + approved + thread("pat", "seen", false) + `}`, "2026-12-02T10:00:00Z"},
		{"approved, someone else's open", `{` + history + `, ` + approved + thread("someone", "c", false) + `}`, ""},
		{"approved on the last one, a thread of mine open", `{` + history + `, ` + review("d4", "2026-12-03T12:00:00Z") + approval + thread("pat", "c", false) + `}`, ""},
		{"the last one", `{` + history + `, ` + review("d4", "2026-12-03T12:00:00Z") + `}`, ""},
	} {
		got := github.Deref(changedSince(pr(c.js), "pat"))
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestWhy(t *testing.T) {
	dir := t.TempDir()
	tr := &T{Name: "x", Dir: dir}
	tr.Track("sentry")
	for _, c := range []struct{ error, want string }{
		{"", "failed without saying why"},
		{"Get \"https://x\": dial tcp: lookup x: no such host", "offline · retrying"},
		{"Sentry answered 401 Unauthorized (/api/0/x/)", "token rejected · renew sentry.token in "},
		{"Sentry answered 429 Too Many Requests (/api/0/x/)", "rate limited · retrying"},
		{"HTTP 401: Bad credentials (https://api.github.com/graphql)", "signed out · run gh auth login"},
		{"timed out: context deadline exceeded", "timed out · retrying"},
		{"Error: something odd\nmore", "something odd · see " + dir + "/.error"},
	} {
		if err := Replace(tr.File(".error"), c.error); err != nil {
			t.Fatal(err)
		}
		if got := tr.Why(); len(got) < len(c.want) || got[:len(c.want)] != c.want {
			t.Errorf("%q: got %q, want %q", c.error, got, c.want)
		}
	}
}

type reviewWorld struct {
	*world
	dir                 string
	requested, reviewed []obj
	mentioned           []obj
	down                string // the question failing, a part of it
}

func newReviewWorld(t *testing.T) *reviewWorld {
	w := &reviewWorld{world: newWorld(t, `{"github": {"repos": ["acme/api"], "bots": ["helper"]}}`)}
	w.dir = w.state("github", "reviews")
	w.fakeGitHub(func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Path + " " + fmt.Sprint(question(r).Variables["q"])
		found := func(prs []obj) obj {
			return obj{"data": obj{"viewer": obj{"login": "me"}, "search": obj{"issueCount": len(prs), "nodes": prs}}}
		}
		switch {
		case w.down != "" && strings.Contains(q, w.down):
			http.Error(rw, "down", http.StatusBadGateway)
		case strings.HasSuffix(r.URL.Path, "/user/teams"):
			answer(rw, []obj{{"slug": "core", "organization": obj{"login": "acme"}}, {"slug": "data", "organization": obj{"login": "acme"}}})
		case strings.Contains(q, "(mentions:@me OR team:acme/core OR team:acme/data)"):
			answer(rw, found(w.mentioned))
		case strings.Contains(q, " review-requested:@me"):
			answer(rw, found(w.requested))
		case strings.Contains(q, " reviewed-by:@me"):
			answer(rw, found(w.reviewed))
		default:
			t.Errorf("GitHub asked for: %s", q)
		}
	})
	return w
}

func (w *reviewWorld) run(args ...string) result { return w.track("review-queue", args...) }

func askedOf(who obj, at string) obj {
	return obj{"reviewRequests": nodes(obj{"requestedReviewer": who}),
		"timelineItems": nodes(obj{"__typename": "ReviewRequestedEvent", "createdAt": at, "requestedReviewer": who})}
}

var meAsked = obj{"login": "me"}

// theirs: one of ada's, asked of me an hour ago but for what's given
func theirs(number int, but ...obj) obj {
	p := obj{"id": fmt.Sprint("PR", number), "number": number, "state": "OPEN", "title": fmt.Sprint("Title ", number),
		"url": fmt.Sprint("https://github.com/acme/api/pull/", number), "additions": 12, "deletions": 3,
		"createdAt": ago(90 * 24 * time.Hour), "author": obj{"login": "ada"}, "repository": obj{"nameWithOwner": "acme/api"}}
	maps.Copy(p, onCommit(checks("SUCCESS")))
	maps.Copy(p, askedOf(meAsked, ago(time.Hour)))
	for _, b := range but {
		maps.Copy(p, b)
	}
	return p
}

// reviewedOn: by me two hours ago, on its first commit, others having come
// since at the times given
func reviewedOn(since ...string) obj {
	commit := func(oid, at string) obj {
		return obj{"commit": obj{"oid": oid, "committedDate": at, "parents": obj{"totalCount": 1}}}
	}
	all := []any{commit("c0", ago(3*time.Hour))}
	for i, at := range since {
		all = append(all, commit(fmt.Sprint("c", i+1), at))
	}
	return obj{"history": nodes(all...), "reviewRequests": nodes(), "timelineItems": nodes(),
		"latestReviews": nodes(obj{"author": obj{"login": "me"}, "submittedAt": ago(2 * time.Hour), "commit": obj{"oid": "c0"}})}
}

func reviewNotice(what string, number int) string {
	n := fmt.Sprint(number)
	return "normal|" + what + " ada|Title " + n + " acme/api#" + n + "  +12 −3|https://github.com/acme/api/pull/" + n + "|-|-"
}

func waiting(hours, number int) string {
	return fmt.Sprintf("critical|Review waiting for %dh|Title %d acme/api#%d by ada|https://github.com/acme/api/pull/%d|-|-", hours, number, number, number)
}

func TestReviewQueueNotifies(t *testing.T) {
	w := newReviewWorld(t)
	w.requested = []obj{theirs(1), theirs(2, askedOf(meAsked, ago(50*time.Hour)))}
	w.fine(w.run(), "the first run: how many alone",
		"normal|2 review(s) pending|Click the panel icon to browse them|https://github.com/pulls/review-requested|-|-")
	w.fine(w.run(), "the same")

	w.requested = []obj{theirs(1), theirs(3)}
	w.fine(w.run(), "another", reviewNotice("Review requested by", 3))
	w.requested = []obj{theirs(1, askedOf(meAsked, ago(10*time.Minute)))}
	w.fine(w.run(), "asked again", reviewNotice("Review requested by", 1))

	late := theirs(4, askedOf(meAsked, ago(25*time.Hour+time.Minute)))
	w.requested = []obj{late}
	w.fine(w.run(), "a day old", waiting(25, 4))
	w.fine(w.run(), "reminded once")
	w.requested = nil
	w.fine(w.run(), "reviewed")
	w.requested = []obj{late}
	w.fine(w.run(), "back, the same: forgotten meanwhile", waiting(25, 4))
}

func TestReviewQueueListed(t *testing.T) {
	w := newReviewWorld(t)
	core, ops := obj{"slug": "core"}, obj{"slug": "ops"}
	bots := func(n int) obj {
		var all []any
		for range n {
			all = append(all, obj{"comments": nodes(obj{"author": obj{"login": "helper"}, "state": "SUBMITTED"})})
		}
		return obj{"reviewThreads": nodes(all...)}
	}
	hour := ago(time.Hour)
	summary := obj{"author": obj{"login": "helper"}, "state": "COMMENTED", "body": "1 nit", "createdAt": hour}
	approval := obj{"latestOpinionatedReviews": nodes(obj{"author": obj{"login": "me"}, "state": "APPROVED"})}
	w.fine(w.run(), "the first run")
	w.requested = []obj{
		theirs(1, askedOf(core, hour)),
		theirs(2, askedOf(core, hour), bots(3), obj{"reviews": nodes(summary), "conversation": nodes(summary)}),
		theirs(3, askedOf(core, hour), bots(4)),
		theirs(4, askedOf(ops, hour)), // through a team GitHub doesn't list among mine
		theirs(5, bots(4), queuedAs(2, "QUEUED", "t")),
		theirs(6, obj{"state": "MERGED"}),
		theirs(7, approval, obj{"author": nil, "title": "Tab\there"}),
		// Reviewed moments ago, the search not knowing yet
		theirs(8, askedOf(obj{"login": "bob"}, hour), approval),
		theirs(9, obj{"reviewRequests": nodes()}),
		theirs(10, askedOf(ops, hour), approval),
	}
	r := w.run()
	got := r.columns("number", "team", "position", "threads", "approved", "author", "title")
	slices.Sort(got)
	w.same("listed", got, "1 core - 0 - ada Title 1", "2 core - 3 - ada Title 2", "4 team - 0 - ada Title 4",
		"5 - 2 4 - ada Title 5", "7 - - 0 yes ghost Tab here")
	if len(r.told) != 2 {
		t.Errorf("told of others than mine: %q", r.told)
	}
}

// Commented on moments ago, another team asked too, the search not knowing yet:
// not listed; asked again since, or a team of mine asked still: listed
func TestReviewQueueCommented(t *testing.T) {
	w := newReviewWorld(t)
	core, ops, hour := obj{"slug": "core"}, obj{"slug": "ops"}, ago(time.Hour)
	commented := obj{"latestReviews": nodes(obj{"author": obj{"login": "me"}, "state": "COMMENTED", "submittedAt": ago(10 * time.Minute)})}
	w.requested = []obj{
		theirs(1, askedOf(ops, hour), commented),
		theirs(2, askedOf(nil, hour), commented),
		theirs(3, askedOf(ops, ago(time.Minute)), commented),
		theirs(4, askedOf(core, hour), commented),
	}
	r := w.run()
	got := r.columns("number", "team")
	slices.Sort(got)
	w.same("listed", got, "3 team", "4 core")
}

// Approved, changed since, a thread of mine open: listed, it acknowledged or
// not
func TestReviewQueueApprovedAcknowledged(t *testing.T) {
	w := newReviewWorld(t)
	w.fine(w.run(), "the first run")
	thread := func(latest string) obj {
		return obj{"latestOpinionatedReviews": nodes(obj{"author": obj{"login": "me"}, "state": "APPROVED"}),
			"reviewThreads": nodes(obj{"comments": nodes(obj{"author": obj{"login": "me"}, "state": "SUBMITTED"}), "latest": nodes(obj{"id": latest})})}
	}
	w.reviewed = []obj{theirs(1, reviewedOn(ago(time.Hour)), thread("c1"))}
	w.same("open", w.run().columns("number", "approved", "changed"), "1 yes yes")
	write(t, github.AckedFile(), "acme/api#1\tc1\n")
	w.same("acknowledged", w.run().columns("number", "threads"), "1 0")
	w.reviewed = []obj{theirs(1, reviewedOn(ago(time.Hour)), thread("c2"))}
	w.same("answered", w.run().columns("number", "threads"), "1 1")
}

// Archived: told so till it's back, not reminded of meanwhile
func TestReviewQueueArchived(t *testing.T) {
	w := newReviewWorld(t)
	w.fine(w.run(), "the first run")
	asked := ago(25*time.Hour + time.Minute)
	word := func(at time.Duration, by obj) obj {
		return obj{"conversation": nodes(obj{"id": "c", "author": by, "body": "Hm", "createdAt": ago(at)})}
	}
	ada, robot := obj{"__typename": "User", "login": "ada"}, obj{"__typename": "Bot", "login": "robot"}
	put := func(until time.Duration, said int64) {
		t.Helper()
		at, _ := time.Parse(time.RFC3339, asked)
		if err := archive.Save(map[string]archive.Entry{"pr:acme/api#1": {At: time.Now(), Until: time.Now().Add(until),
			State: archive.State{Said: said, Asked: archive.Me, AskedAt: at.Unix(), Owed: true}}}); err != nil {
			t.Fatal(err)
		}
	}
	put(time.Hour, -1)
	w.requested = []obj{theirs(1, askedOf(meAsked, asked)), theirs(2, askedOf(obj{"slug": "core"}, asked))}
	w.same("archived", w.fine(w.run(), "archived").columns("number", "archived"), "1 yes", "2 -")
	w.requested = []obj{theirs(1, askedOf(meAsked, asked), word(time.Minute, robot))}
	w.same("a bot's word", w.fine(w.run(), "a bot's").columns("number", "archived"), "1 yes")
	w.requested = []obj{theirs(1, askedOf(meAsked, asked), word(time.Minute, ada))}
	w.same("someone's", w.fine(w.run(), "someone's", waiting(25, 1)).columns("number", "archived"), "1 -")
	put(-time.Minute, time.Now().Unix())
	w.same("its snooze over", w.run().columns("number", "archived"), "1 -")
}

// Asked of me by name alone, not notified till it's ready
func TestReviewQueueDrafts(t *testing.T) {
	w := newReviewWorld(t)
	w.fine(w.run(), "the first run")
	draft := obj{"isDraft": true}
	old := askedOf(meAsked, ago(50*time.Hour))
	w.requested = []obj{theirs(1, old, draft), theirs(2, askedOf(obj{"slug": "core"}, ago(time.Hour)), draft)}
	w.same("listed", w.fine(w.run(), "drafts").columns("number", "team", "asked", "state"), "1 - yes DRAFT")
	w.requested = []obj{theirs(1, old, obj{"timelineItems": nodes(
		obj{"__typename": "ReviewRequestedEvent", "createdAt": ago(50 * time.Hour), "requestedReviewer": meAsked},
		obj{"__typename": "ReadyForReviewEvent", "createdAt": ago(time.Minute)})})}
	w.same("ready", w.fine(w.run(), "ready", reviewNotice("Review requested by", 1)).columns("number", "state"), "1 OPEN")
}

// The oldest first, from when it was asked of me, or ready since
func TestReviewQueueOrder(t *testing.T) {
	w := newReviewWorld(t)
	readied := func(asked, ready string) obj {
		return obj{"timelineItems": nodes(
			obj{"__typename": "ReviewRequestedEvent", "createdAt": asked, "requestedReviewer": obj{"slug": "core"}},
			obj{"__typename": "ReviewRequestedEvent", "createdAt": asked, "requestedReviewer": meAsked},
			obj{"__typename": "ReadyForReviewEvent", "createdAt": ready})}
	}
	w.requested = []obj{
		theirs(1, askedOf(meAsked, ago(2*time.Hour))),
		theirs(2, readied(ago(9*time.Hour), ago(time.Hour))),
		theirs(3, readied(ago(3*time.Hour), ago(9*time.Hour))),
		theirs(4, obj{"timelineItems": nodes()}), // its request not told: since it was opened
	}
	w.same("order", w.run().columns("number"), "4", "3", "1", "2")
}

func TestReviewQueueReturned(t *testing.T) {
	w := newReviewWorld(t)
	w.fine(w.run(), "the first run")
	w.reviewed = []obj{theirs(1, reviewedOn())}
	w.same("not changed", w.fine(w.run(), "not changed").rows)
	w.reviewed = []obj{theirs(1, reviewedOn(ago(time.Hour)))}
	w.same("changed", w.fine(w.run(), "changed", reviewNotice("Changed since your review by", 1)).columns("number", "team", "changed"), "1 - yes")
	w.reviewed = []obj{theirs(1, reviewedOn(ago(time.Hour), ago(time.Minute)))}
	w.fine(w.run(), "changed more")
	w.requested, w.reviewed = []obj{theirs(1)}, []obj{theirs(1, reviewedOn(ago(time.Hour)))}
	w.same("asked meanwhile", w.run().columns("number", "changed"), "1 -")
}

// Any of its questions but the mentions' failing: its rows kept, nothing forgotten
func TestReviewQueueDown(t *testing.T) {
	w := newReviewWorld(t)
	w.fine(w.run(), "the first run")
	w.requested = []obj{theirs(1)}
	w.fine(w.run(), "one", reviewNotice("Review requested by", 1))
	for _, down := range []string{"/user/teams", " review-requested:@me", " reviewed-by:@me"} {
		w.down = down
		r := w.run()
		w.stale(r, w.dir, down, "HTTP 502")
		w.same(down, r.columns("number"), "1")
	}
	if r := w.run("--cached"); r.code != 1 || len(r.rows) != 1 {
		t.Errorf("--cached: exit %d, rows %q", r.code, r.rows)
	}
	w.down = ""
	w.fine(w.run(), "back: not told again")
	w.fine(w.run("--cached"), "back, --cached")
}

// Naming me, or a team of mine: listed, not notified, till closed; answered
// once I say something there or acknowledge it
func TestReviewQueueMentions(t *testing.T) {
	w := newReviewWorld(t)
	w.fine(w.run(), "the first run")
	told := func(id string, at time.Duration, body string, more ...obj) obj {
		c := obj{"id": id, "author": obj{"login": "ada"}, "body": body, "createdAt": ago(at), "submittedAt": ago(at), "state": "COMMENTED"}
		for _, m := range more {
			maps.Copy(c, m)
		}
		return c
	}
	talk := func(all ...any) obj { return obj{"conversation": nodes(all...)} }
	none, mine := obj{"reviewRequests": nodes(), "timelineItems": nodes()}, obj{"viewerDidAuthor": true, "author": obj{"login": "me"}}
	thread := func(all ...any) obj { return obj{"said": nodes(obj{"comments": nodes(all...)})} }
	w.mentioned = []obj{
		theirs(1, none, talk(told("c1", time.Hour, "@me, a look?"))),
		theirs(2, none, talk(told("c2", time.Hour, "cc @Acme/Core.")), obj{"state": "MERGED"}),
		theirs(3, none, talk(told("c3", 2*time.Hour, "@me?"), told("c4", time.Hour, "Yes", mine))),
		theirs(4, none, talk(told("c5", time.Hour, "> @me?\n`@me` @me-too @acme/core-ops a@me"))),
		theirs(5, none, obj{"body": "For @me", "createdAt": ago(time.Hour), "isDraft": true}),
		theirs(6, none, obj{"body": "For @me"}), // three months ago: open still
		theirs(7, none, thread(told("c6", 2*time.Hour, "Hm", mine), told("c7", time.Hour, "@me: so?"), told("c8", 0, "@me", obj{"state": "PENDING"}))),
		theirs(8, talk(told("c9", time.Hour, "@me"))),
		theirs(9, reviewedOn(), talk(told("c10", time.Hour, "@me, fixed?"))),
	}
	w.requested, w.reviewed = []obj{theirs(8)}, []obj{theirs(9, reviewedOn())}
	list := func(r result) []string {
		got := r.columns("number", "team", "mention", "asked", "state", "answered")
		slices.Sort(got)
		return got
	}
	w.same("listed", list(w.fine(w.run(), "mentioned", reviewNotice("Review requested by", 8))), "1 - c1 no OPEN no",
		"3 - c3 no OPEN yes", "5 - PR5 no DRAFT no", "6 - PR6 no OPEN no", "7 - c7 no OPEN no", "8 - c9 yes OPEN no", "9 - c10 no OPEN no")
	for _, id := range []string{"c1", "PR5", "c9"} {
		if err := github.AcknowledgeMention(id); err != nil {
			t.Fatal(err)
		}
	}
	w.same("acknowledged", list(w.run()), "1 - c1 no OPEN yes", "3 - c3 no OPEN yes", "5 - PR5 no DRAFT yes",
		"6 - PR6 no OPEN no", "7 - c7 no OPEN no", "8 - c9 yes OPEN yes", "9 - c10 no OPEN no")
}

// The mentions alone not told: as last known, the reviews still refreshed
func TestReviewQueueMentionsDown(t *testing.T) {
	w := newReviewWorld(t)
	w.fine(w.run(), "the first run")
	none := obj{"reviewRequests": nodes(), "timelineItems": nodes()}
	named := func(id string) obj {
		return obj{"conversation": nodes(obj{"id": id, "author": obj{"login": "ada"}, "body": "@me?", "createdAt": ago(time.Hour)})}
	}
	w.mentioned = []obj{theirs(1, none, named("c1")), theirs(2, none, named("c2")), theirs(3, named("c3")), theirs(4, none, named("c4"))}
	w.requested = []obj{theirs(3)}
	w.run()
	w.down, w.requested = "mentions:@me", []obj{theirs(2), theirs(5)}
	if err := github.AcknowledgeMention("c4"); err != nil {
		t.Fatal(err)
	}
	r := w.run()
	got := r.columns("number", "mention", "asked", "answered")
	slices.Sort(got)
	w.same("down", got, "1 c1 no no", "2 c2 yes no", "4 c4 no yes", "5 - yes -")
	w.same("told of", r.told, reviewNotice("Review requested by", 2), reviewNotice("Review requested by", 5))
	r.told = nil
	w.stale(r, w.dir, "down", "mentions as last known · HTTP 502")
	w.down, w.mentioned = "", nil
	got = w.fine(w.run(), "back").columns("number", "mention")
	slices.Sort(got)
	w.same("back", got, "2 -", "5 -")
}
