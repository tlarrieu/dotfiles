package track

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/archive"
	"deck/linear/lineartest"
	"deck/mcp"
	"deck/source"
)

// linearWorld: a tracker on a fake Linear, what it has the portal run run by
// node
type linearWorld struct {
	*world
	dir    string
	db     obj
	err    error          // the portal's, instead of an answer
	failed string         // the calls it's of, a part of their code
	before func()         // each call
	states map[string]any // the pull requests', on GitHub; nil: it's down
}

type refused struct{ why string }

func (r refused) Error() string        { return "mcp-portal: " + r.why }
func (r refused) Is(target error) bool { return target == mcp.ErrUnconfigured }

func newLinearWorld(t *testing.T, dir string) *linearWorld {
	t.Helper()
	w := &linearWorld{world: newWorld(t, `{"github": {"repos": ["acme/api"]}}`), states: map[string]any{},
		db: obj{"me": obj{"id": "u1", "name": "Me", "teams": []obj{{"id": "t1", "name": "Core", "key": "INV"}}}, "issues": []obj{}}}
	w.dir = w.state("linear", dir)
	lineartest.Start(t, func() any { return w.db }, func(code string) error {
		if w.err != nil && strings.Contains(code, w.failed) {
			return w.err
		}
		if w.before != nil {
			w.before()
		}
		return nil
	}, func(string) {})
	w.fakeGitHub(w.serve)
	return w
}

var pullAlias = regexp.MustCompile(`p(\d+): repository`)

func (w *linearWorld) serve(rw http.ResponseWriter, r *http.Request) {
	if w.states == nil {
		http.Error(rw, "down", http.StatusBadGateway)
		return
	}
	q := question(r)
	data, errs := obj{}, []obj{}
	for _, m := range pullAlias.FindAllStringSubmatch(q.Query, -1) {
		v := func(name string) any { return q.Variables[name+m[1]] }
		pull := fmt.Sprintf("%v/%v#%v", v("o"), v("r"), v("n"))
		if s, ok := w.states[pull]; ok {
			pr := obj{"state": s}
			if of, ok := s.(obj); ok {
				pr = of
			}
			data["p"+m[1]] = obj{"pullRequest": pr}
		} else { // as GitHub tells of a repository it doesn't show me
			data["p"+m[1]] = nil
			errs = append(errs, obj{"type": "NOT_FOUND", "path": []string{"p" + m[1]}, "message": "Could not resolve to a Repository"})
		}
	}
	said := obj{"data": data}
	if len(errs) > 0 {
		said["errors"] = errs
	}
	answer(rw, said)
}

// ticket: one of mine, started, but for what's given
func ticket(id string, but ...obj) obj {
	i := obj{"id": id, "title": "Title " + id, "status": "In Progress", "statusType": "started", "priority": obj{"value": 2, "name": "High"},
		"url": "https://linear.app/acme/issue/" + id, "team": "Core", "teamId": "t1", "assigneeId": "u1", "assignee": "Me",
		"labels": []string{}, "startedAt": "2026-12-01T10:00:00.000Z", "createdAt": "2026-11-01T10:00:00.000Z", "createdBy": "Ada",
		"updatedAt": "2026-12-02T10:00:00.000Z"}
	for _, b := range but {
		maps.Copy(i, b)
	}
	return i
}

// attached: pull requests linked by GitHub's integration, others pasted
func attached(urls ...string) obj {
	all := []obj{}
	for _, u := range urls {
		all = append(all, obj{"url": u, "linked": strings.Contains(u, "/pull/") && !strings.Contains(u, "#")})
	}
	return obj{"attachments": all}
}

func said(id, by string, at time.Duration, body string, more ...obj) obj {
	c := obj{"id": id, "author": obj{"id": by, "name": by}, "createdAt": ago(at), "body": body}
	for _, m := range more {
		maps.Copy(c, m)
	}
	return c
}

func linearNotice(what, id, state string) string {
	return fmt.Sprintf("normal|%s: %s|Title %s %s · Core|https://linear.app/acme/issue/%s|-|-", what, id, id, state, id)
}

func (w *linearWorld) issues(args ...string) result { return w.track("linear-issues", args...) }

var noOnes = obj{"assigneeId": nil, "assignee": nil}

func TestLinearIssuesNotifies(t *testing.T) {
	w := newLinearWorld(t, "issues")
	list := func(all ...obj) { w.db["issues"] = all }
	list(ticket("INV-1"))
	w.fine(w.issues(), "the first run")
	list(ticket("INV-1"), ticket("INV-2"), ticket("INV-3", noOnes, obj{"parentId": "INV-1"}))
	w.same("listed", w.fine(w.issues(), "assigned, not its sub-issue, no one's", linearNotice("Assigned to you", "INV-2", "In Progress")).columns("id", "assignee"),
		"INV-3 none", "INV-2 me", "INV-1 me")
	list(ticket("INV-1"))
	w.fine(w.issues(), "one gone")
	list(ticket("INV-1"), ticket("INV-2"))
	w.fine(w.issues(), "back", linearNotice("Assigned to you", "INV-2", "In Progress"))
}

func TestLinearIssuesRows(t *testing.T) {
	w := newLinearWorld(t, "issues")
	w.db["page"] = 1 // a ticket a page
	w.db["cycles"] = obj{"t1": "c5"}
	w.db["issues"] = []obj{
		ticket("INV-1", obj{"updatedAt": "2026-12-09T10:00:00.000Z", "estimate": 3, "dueDate": "2026-12-24", "project": "Billing",
			"labels": []string{"bug", "api"}, "cycleId": "c5"}),
		ticket("INV-2", obj{"updatedAt": "2026-12-08T10:00:00.000Z", "statusType": "backlog", "status": "Backlog", "startedAt": nil,
			"priority": nil, "cycleId": "c4", "title": "Tab\there"}),
		ticket("INV-3", obj{"updatedAt": "2026-12-07T10:00:00.000Z", "teamId": "t2", "team": "Data"}),
		ticket("INV-4", obj{"statusType": "completed"}),
		ticket("INV-5", obj{"assigneeId": "u2"}),
	}
	r := w.fine(w.issues(), "the first run")
	w.same("rows", r.columns("id", "title", "type", "priority", "estimate", "due", "project", "labels", "started", "cycle", "assignee"),
		"INV-1 Title INV-1 started 2 3 2026-12-24 Billing bug,api 1796119200 yes me",
		"INV-2 Tab here backlog 0 - - - - - no me",
		"INV-3 Title INV-3 started 2 - - - - 1796119200 - me")
}

// Theirs open and no one's listed, all counted, down to their own
func TestLinearIssuesSubs(t *testing.T) {
	w := newLinearWorld(t, "issues")
	under := func(id string) obj { return obj{"parentId": id} }
	w.db["issues"] = []obj{ticket("INV-1"),
		ticket("INV-2", under("INV-1"), noOnes),
		ticket("INV-3", under("INV-1"), obj{"assigneeId": "u2"}),
		ticket("INV-4", under("INV-1"), noOnes, obj{"statusType": "canceled"}),
		ticket("INV-5", under("INV-2"), noOnes)}
	w.same("rows", w.fine(w.issues(), "the first run").columns("id", "parent", "subs", "assignee"),
		"INV-5 INV-2 - none", "INV-2 INV-1 0/1 none", "INV-1 - 1/3 me")
}

// Named by the pull requests deck shows, whoever's
func TestLinearIssuesLinked(t *testing.T) {
	w := newLinearWorld(t, "issues")
	write(t, w.state("github", "merge-queue", "queue.tsv"), "#kind\tbranch\ttitle\nready\tinv-2-export\tUtf-8 exports, INV-404\nready\tx\tINV-1 again\n")
	write(t, w.state("github", "reviews", "queue.tsv"), "#at\ttitle\n1\tFix inv-3 and INV-4\n")
	w.db["issues"] = []obj{ticket("INV-1"), ticket("INV-2", obj{"assigneeId": "u2", "assignee": "Ada"}), ticket("INV-3", noOnes),
		ticket("INV-5", noOnes)}
	w.same("rows", w.fine(w.issues(), "the first run").columns("id", "linked", "assignee"), "INV-3 yes none", "INV-2 yes Ada", "INV-1 - me")
}

// Closed: while a pull request naming it is open, not once merged; no news
func TestLinearIssuesLinkedClosed(t *testing.T) {
	w := newLinearWorld(t, "issues")
	w.db["issues"] = []obj{}
	w.fine(w.issues(), "the first run")
	write(t, w.state("github", "merge-queue", "queue.tsv"),
		"#kind\tbranch\ttitle\nready\tinv-1\tA\ndeploying\tinv-2\tB\ndeployed\tinv-3\tC\nqueued\tinv-5\tE\n")
	write(t, w.state("github", "reviews", "queue.tsv"), "#at\ttitle\n1\tINV-4: D\n")
	done, ada := obj{"statusType": "completed", "status": "Done", "completedAt": "2026-12-02T10:00:00.000Z"}, obj{"assigneeId": "u2", "assignee": "Ada"}
	w.db["issues"] = []obj{ticket("INV-1", done), ticket("INV-2", done), ticket("INV-3", done), ticket("INV-4", done, ada),
		ticket("INV-5", ada, obj{"statusType": "canceled"})}
	w.same("rows", w.fine(w.issues(), "closed").columns("id", "type", "linked", "assignee"),
		"INV-5 canceled yes Ada", "INV-4 completed yes Ada", "INV-1 completed yes me")
}

func TestLinearIssuesPullRequests(t *testing.T) {
	w := newLinearWorld(t, "issues")
	pull := func(repo string, n int) string { return fmt.Sprintf("https://github.com/%s/pull/%d", repo, n) }
	one := ticket("INV-1", attached(pull("acme/api", 1), pull("acme/api", 2)+"/files", "https://example.com/doc",
		pull("acme/api", 9)+"#issuecomment-1")) // no pull request of its
	w.db["issues"] = []obj{one, ticket("INV-2")}
	w.states = map[string]any{"acme/api#1": "OPEN", "acme/api#2": "MERGED"}
	w.same("told", w.fine(w.issues(), "told").columns("id", "prs"), "INV-2 -", "INV-1 acme/api#1:OPEN,acme/api#2:MERGED")

	known := w.states
	w.states = nil
	w.same("GitHub down", w.fine(w.issues(), "down").columns("id", "prs"), "INV-2 -", "INV-1 acme/api#1:OPEN,acme/api#2:MERGED")

	w.states = known
	w.db["issues"] = []obj{one, ticket("INV-2", attached(pull("other/hidden", 3)))}
	w.states["acme/api#1"] = "CLOSED"
	w.same("one GitHub doesn't show me: the others told still", w.fine(w.issues(), "hidden").columns("id", "prs"),
		"INV-2 other/hidden#3:UNKNOWN", "INV-1 acme/api#1:CLOSED,acme/api#2:MERGED")

	w.db["issues"] = []obj{one, ticket("INV-2")}
	w.states = map[string]any{"acme/api#1": obj{"state": "OPEN", "isDraft": true}, "acme/api#2": obj{"state": "CLOSED", "isDraft": true}}
	w.same("drafts", w.fine(w.issues(), "drafts").columns("id", "prs"), "INV-2 -", "INV-1 acme/api#1:DRAFT,acme/api#2:CLOSED")

	// Theirs, mentioning me: told for their rows
	said := obj{"id": "n", "category": "mentions", "createdAt": ago(time.Hour), "inboxUrl": "https://linear.app/acme/issue/INV-3/notification/n",
		"subject": obj{"type": "Comment", "id": "c"}}
	w.db["inbox"] = []obj{said}
	w.db["issues"] = []obj{one, ticket("INV-2"), ticket("INV-3", obj{"assigneeId": "u2", "assignee": "Ada"}, attached(pull("acme/api", 1), pull("acme/api", 2), pull("other/hidden", 3)))}
	w.states = map[string]any{"acme/api#1": obj{"state": "OPEN", "title": "A \"b\"\t\\c", "author": obj{"login": "ada"}, "additions": 5, "deletions": 2, "createdAt": "2026-12-01T00:00:00Z"},
		"acme/api#2": obj{"state": "CLOSED", "title": "D", "createdAt": "2026-12-01T00:00:00Z", "closedAt": "2026-12-02T00:00:00Z"}}
	pulls := []string{"INV-3 " + `[{"pr":"acme/api#1","state":"OPEN","title":"A \"b\"\t\\c","author":"ada","add":5,"del":2,"at":1796083200},` +
		`{"pr":"acme/api#2","state":"CLOSED","title":"D","author":"","add":0,"del":0,"at":1796169600}]`, "INV-2 -", "INV-1 -"}
	same := func(when string) {
		t.Helper()
		got := w.fine(w.issues(), when).columns("id", "pulls")
		slices.Sort(got)
		slices.Reverse(got)
		w.same(when, got, pulls...)
	}
	same("their rows")
	known, w.states = w.states, nil
	same("their rows, GitHub down")
	w.states = known
	delete(w.db, "inbox")

	w.db["issues"] = []obj{ticket("INV-1"), ticket("INV-2")}
	w.same("detached, none left", w.fine(w.issues(), "none").columns("id", "prs"), "INV-2 -", "INV-1 -")
}

// Done lately and talked about since, or in validation: listed to answer,
// until I do; it acknowledged, still
func TestLinearIssuesTalk(t *testing.T) {
	w := newLinearWorld(t, "issues")
	day := 24 * time.Hour
	done := func(id string, closed, updated time.Duration) obj {
		return ticket(id, obj{"statusType": "completed", "status": "Done", "completedAt": ago(closed), "updatedAt": ago(updated)})
	}
	w.db["issues"] = []obj{done("INV-1", 5*day, day), done("INV-2", 5*day, day), done("INV-3", 40*day, day), done("INV-4", 5*day, 5*day),
		ticket("INV-5", obj{"status": "In validation", "updatedAt": ago(2 * day)}), ticket("INV-6", obj{"updatedAt": ago(3 * day)})}
	ada, me := said("c1", "u2", day, "Broken still"), said("c2", "u1", time.Hour, "Fixed")
	w.db["comments"] = obj{"INV-1": []obj{ada}, "INV-2": []obj{me, ada}, "INV-3": []obj{ada}, "INV-4": []obj{ada}, "INV-5": []obj{ada}, "INV-6": []obj{ada}}
	w.fine(w.issues(), "the first run")
	w.same("rows", w.issues().columns("id", "talk"), "INV-1 c1", "INV-5 c1", "INV-6 -")

	w.db["comments"] = obj{"INV-1": []obj{ada}, "INV-2": []obj{me, ada, said("c3", "u2", time.Minute, "Not quite")}}
	w.fine(w.issues(), "again on another", linearNotice("Talked about since done", "INV-2", "Done"))
	write(t, filepath.Join(w.dir, "acknowledged"), "INV-1\tc1\n")
	got := w.fine(w.issues(), "acknowledged").columns("id", "talk", "heard")
	slices.Sort(got)
	w.same("one acknowledged, one answered since", got, "INV-1 c1 yes", "INV-2 c3 -", "INV-5 - -", "INV-6 - -")
	w.db["comments"] = obj{"INV-1": []obj{ada, said("c4", "u2", time.Second, "And this")}, "INV-2": []obj{me, ada, said("c3", "u2", time.Minute, "Not quite")}}
	w.fine(w.issues(), "more on it", linearNotice("Talked about since done", "INV-1", "Done"))
}

// When someone last spoke on the archived ones, listed or not; as last known
// when Linear can't tell
func TestLinearIssuesSaid(t *testing.T) {
	w := newLinearWorld(t, "issues")
	w.db["issues"] = []obj{ticket("INV-1"), ticket("INV-2", obj{"assigneeId": "u2", "assignee": "Ada", "delegate": "Robot"}), ticket("INV-3")}
	w.issues()
	if len(source.Said()) > 0 {
		t.Errorf("none archived: %v", source.Said())
	}
	put := map[string]archive.Entry{}
	for _, id := range []string{"INV-1", "INV-2", "INV-9"} {
		put[archive.Ticket(id)] = archive.Entry{At: time.Now()}
	}
	if err := archive.Save(put); err != nil {
		t.Fatal(err)
	}
	ada, me := said("c1", "u2", 2*time.Hour, "Broken?"), said("c2", "u1", time.Hour, "No")
	w.db["comments"] = obj{"INV-1": []obj{ada, me}, "INV-2": []obj{said("c3", "Robot", time.Minute, "Done")}, "INV-3": []obj{ada}}
	w.issues()
	at, _ := time.Parse(time.RFC3339, ada["createdAt"].(string))
	want := map[string]int64{"INV-1": at.Unix()}
	if got := source.Said(); !maps.Equal(got, want) {
		t.Errorf("%v, not %v", got, want)
	}
	w.db["down"] = []string{"GetCurrentUser"}
	w.issues()
	if got := source.Said(); !maps.Equal(got, want) {
		t.Errorf("down: %v", got)
	}
	// Back on the list: known still; one not listed, no more
	w.db["down"] = []string{}
	put = map[string]archive.Entry{archive.Ticket("INV-9"): {At: time.Now()}}
	if err := archive.Save(put); err != nil {
		t.Fatal(err)
	}
	w.issues()
	if got := source.Said(); !maps.Equal(got, want) {
		t.Errorf("back on the list: %v", got)
	}
	w.db["issues"] = []obj{ticket("INV-3")}
	w.issues()
	if got := source.Said(); len(got) > 0 {
		t.Errorf("listed no more: %v", got)
	}
}

func TestLinearIssuesSession(t *testing.T) {
	w := newLinearWorld(t, "issues")
	robot := obj{"delegate": "Robot"}
	w.db["issues"] = []obj{ticket("INV-1", robot), ticket("INV-2", robot), ticket("INV-3", robot), ticket("INV-4")}
	root := said("r", "u1", 3*time.Hour, "This thread is for an agent session with Robot")
	in := func(id, by string, at time.Duration) obj { return said(id, by, at, "…", obj{"parentId": "r"}) }
	w.db["comments"] = obj{"INV-1": []obj{in("b", "Robot", time.Hour), in("a", "u1", 2*time.Hour), root}, "INV-2": []obj{root}, "INV-4": []obj{root}}
	at := func(c obj) string {
		when, _ := time.Parse(time.RFC3339, c["createdAt"].(string))
		return fmt.Sprint(when.Unix())
	}
	last := w.db["comments"].(obj)["INV-1"].([]obj)[0]
	w.same("rows", w.issues().columns("id", "session"), "INV-4 -", "INV-3 -", "INV-2 running:"+at(root), "INV-1 done:"+at(last))
}

func TestLinearIssuesFails(t *testing.T) {
	w := newLinearWorld(t, "issues")
	w.db["issues"] = []obj{ticket("INV-1")}
	w.issues()
	kept := func(when, why string) {
		t.Helper()
		r := w.issues()
		w.stale(r, w.dir, when, why)
		w.same(when, r.columns("id"), "INV-1")
	}
	w.db["down"] = []string{"ListIssues"}
	kept("a tool failing", "ListIssues down · see ")
	file := filepath.Join(w.dir, ".stale")
	write(t, file, "ListIssues down\n1700000000\n")
	kept("failing still", "ListIssues down · see ")
	if since := source.StaleSince(file); since.Unix() != 1700000000 {
		t.Errorf("failing since %v: not since the first", since)
	}
	delete(w.db, "down")
	w.err = errors.New("could not reach the portal")
	kept("offline", "offline · retrying")
	w.err = nil
	w.db["issues"] = []obj{ticket("INV-1", obj{"updatedAt": "yesterday"})}
	kept("an odd date", "unexpected answer to linear-issues")
	w.db["issues"] = []obj{ticket("INV-1")}
	w.fine(w.issues(), "back: not told again")

	w.err = refused{"not signed in"}
	for i, want := range [][]string{{"notify-send"}, nil} {
		r := w.issues()
		if r.code != 2 || r.errs != "linear-issues: not signed in\n" {
			t.Errorf("signed out, run %d: exit %d, %q", i, r.code, r.errs)
		}
		w.same("signed out", r.told, want...)
	}
	if r := w.issues("--cached"); r.code != 2 {
		t.Errorf("signed out, --cached: exit %d", r.code)
	}
	w.err = nil
	w.fine(w.issues(), "signed in")
	w.fine(w.issues("--cached"), "signed in, --cached")
}

// Mentioned on, whoever's it is: till closed, the inbox telling it still or
// not; answered once I say something there, or acknowledge it
func TestLinearIssuesMentions(t *testing.T) {
	w := newLinearWorld(t, "issues")
	theirs := obj{"assigneeId": "u2", "assignee": "Ada"}
	w.db["issues"] = []obj{ticket("INV-1"), ticket("INV-2", theirs), ticket("INV-3", theirs, obj{"statusType": "completed"}),
		ticket("INV-4", theirs), ticket("INV-5", theirs), ticket("INV-6", theirs), ticket("INV-7", noOnes)}
	day := 24 * time.Hour
	named := func(id, comment string, at time.Duration, more ...obj) obj {
		n := obj{"id": "n-" + id, "category": "mentions", "createdAt": ago(at), "inboxUrl": "https://linear.app/acme/issue/" + id + "/notification/n#c",
			"subject": obj{"type": "Comment", "id": comment}}
		for _, m := range more {
			maps.Copy(n, m)
		}
		return n
	}
	w.db["inbox"] = []obj{named("INV-1", "c1", day), named("INV-2", "c2", day), named("INV-3", "c3", day), named("INV-4", "c4", day),
		named("INV-5", "c5", 40*day), named("INV-6", "c6", day, obj{"category": "reactions"}),
		named("INV-7", "", day, obj{"subject": obj{"type": "Issue", "id": "uuid"}}),
		named("INV-8", "c8", day, obj{"inboxUrl": "https://linear.app/acme/review/8"})}
	w.db["comments"] = obj{"INV-2": []obj{said("c0", "u1", 2*day, "Hm")}, "INV-4": []obj{said("c9", "u1", time.Hour, "Done")}}
	w.fine(w.issues(), "the first run")
	list := func() map[string]bool {
		out := map[string]bool{}
		for _, l := range w.issues().columns("id", "assignee", "mention", "answered") {
			out[l] = true
		}
		return out
	}
	same := func(when string, want ...string) {
		t.Helper()
		got := list()
		for _, l := range want {
			if !got[l] {
				t.Errorf("%s: no %q in %v", when, l, got)
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s: got %v, want %q", when, got, want)
		}
	}
	same("mentioned", "INV-1 me c1 no", "INV-2 Ada c2 no", "INV-4 Ada c4 yes", "INV-7 none n-INV-7 no")
	write(t, filepath.Join(w.dir, "acknowledged"), "INV-1\tc1\nINV-2\tc2\n")
	same("acknowledged", "INV-1 me c1 yes", "INV-2 Ada c2 yes", "INV-4 Ada c4 yes", "INV-7 none n-INV-7 no")
	w.db["inbox"] = []obj{named("INV-2", "c20", time.Hour)}
	same("again on one, no longer told on the others", "INV-1 me c1 yes", "INV-2 Ada c20 no", "INV-4 Ada c4 yes", "INV-7 none n-INV-7 no")
	w.db["issues"] = []obj{ticket("INV-1"), ticket("INV-2", theirs, obj{"statusType": "completed"}), ticket("INV-4", theirs, obj{"statusType": "canceled"})}
	same("closed", "INV-1 me c1 yes")
}

// The mentions not told: as last known, the tickets still refreshed
func TestLinearIssuesMentionsDown(t *testing.T) {
	w := newLinearWorld(t, "issues")
	theirs := obj{"assigneeId": "u2", "assignee": "Ada"}
	w.db["issues"] = []obj{ticket("INV-1", theirs), ticket("INV-2", theirs)}
	w.db["inbox"] = []obj{}
	for _, id := range []string{"1", "2"} {
		w.db["inbox"] = append(w.db["inbox"].([]obj), obj{"id": "n" + id, "category": "mentions", "createdAt": ago(time.Hour),
			"inboxUrl": "https://linear.app/acme/issue/INV-" + id + "/notification/n", "subject": obj{"type": "Comment", "id": "c" + id}})
	}
	w.db["comments"] = obj{"INV-2": []obj{said("c9", "u1", 0, "Yes")}}
	w.fine(w.issues(), "the first run")
	w.db["issues"] = append(w.db["issues"].([]obj), ticket("INV-3"))
	w.db["down"] = []string{"ListInboxNotifications"}
	r := w.issues()
	got := r.columns("id", "mention", "answered")
	slices.Sort(got)
	w.same("down", got, "INV-1 c1 no", "INV-2 c2 yes", "INV-3 - -")
	w.same("told of", r.told, linearNotice("Assigned to you", "INV-3", "In Progress"))
	r.told = nil
	w.stale(r, w.dir, "down", "mentions as last known · ListInboxNotifications down")
	delete(w.db, "down")
	w.fine(w.issues(), "back")
}

// The pull requests a queue lists changed: linear-issues run again, for their
// tickets; not for what else changes of them, nor without Linear
func TestQueuesRelink(t *testing.T) {
	w := newReviewWorld(t)
	w.fakeDeck("")
	const again = "ran track linear-issues"
	w.requested = []obj{theirs(1)}
	w.same("no Linear", w.run().told, "normal|1 review(s) pending|Click the panel icon to browse them|https://github.com/pulls/review-requested|-|-")
	write(t, filepath.Join(w.home, "config", "deck", "settings.json"), `{"github": {"repos": ["acme/api"]}, "linear": {"mcp": "https://x"}}`)
	w.same("the same", w.run().told)
	w.requested = []obj{theirs(1, obj{"additions": 99})}
	w.same("its size", w.run().told)
	w.requested = []obj{theirs(1, obj{"title": "INV-7: totals"})}
	w.same("a ticket named", w.run().told, again)
	w.requested = append(w.requested, theirs(2))
	w.same("one more", w.run().told, reviewNotice("Review requested by", 2), again)
	w.requested = w.requested[1:]
	w.same("one less", w.run().told, again)
	w.same("--cached", w.run("--cached").told)
	w.down = " review-requested:@me"
	w.same("down", w.run().told)
}

// A team of mine tagged in a comment, no inbox telling it; a project's tag, one
// I'm in even: no mention
func TestLinearIssuesTeamMentions(t *testing.T) {
	w := newLinearWorld(t, "issues")
	w.db["page"] = 2
	w.db["projects"] = []obj{{"id": "p1", "name": "Billing", "status": obj{"type": "started", "name": "Started"}}}
	at := func(team string, more ...obj) obj {
		o := obj{"assigneeId": "u2", "assignee": "Ada", "teamId": team, "updatedAt": ago(time.Hour)}
		for _, m := range more {
			maps.Copy(o, m)
		}
		return o
	}
	tag := func(kind, id string) string {
		return "Hello <" + kind + ` id="` + id + `" label="x" href="https://x" />, news?`
	}
	day := 24 * time.Hour
	comments, issues := obj{}, []obj{}
	add := func(id string, of obj, all ...obj) { issues, comments[id] = append(issues, ticket(id, of)), all }
	add("INV-1", at("t1", obj{"projectId": "p1"}), said("c1", "u2", day, tag("project", "p1")))
	add("INV-2", at("t1"), said("c2", "u2", day, tag("team", "t1")))
	add("INV-3", at("t9", obj{"subscribers": []string{"u1"}}), said("c3", "u2", day, tag("team", "t1")))
	add("INV-4", at("t1"), said("c5", "u2", day, tag("team", "t9")))
	add("INV-5", at("t1"), said("c6", "u2", 2*day, tag("team", "t1")), said("c7", "u1", day, "Yes"))
	add("INV-6", at("t1"), said("c8", "u1", day, tag("team", "t1")))
	add("INV-7", at("t1"), said("c9", "u2", 40*day, tag("team", "t1")))
	add("INV-8", at("t1"), said("c10", "u2", 2*day, tag("team", "t1")), said("c11", "u2", day, tag("team", "t1")))
	w.db["issues"], w.db["comments"] = issues, comments
	list := func() []string {
		got := w.issues().columns("id", "mention", "answered")
		slices.Sort(got)
		return got
	}
	w.same("tagged", list(), "INV-2 c2 no", "INV-3 c3 no", "INV-5 c6 yes", "INV-8 c11 no")
	write(t, filepath.Join(w.dir, "acknowledged"), "INV-8\tc11\n")
	w.same("the latest acknowledged, those before too", list(), "INV-2 c2 no", "INV-3 c3 no", "INV-5 c6 yes", "INV-8 c11 yes")
}

// On duty for its project: listed with its pull requests, once linear-projects
// told of it
func TestLinearIssuesOnDuty(t *testing.T) {
	w := newLinearWorld(t, "issues")
	theirs := func(id, project string, but ...obj) obj {
		return ticket(id, append([]obj{{"assigneeId": "u2", "assignee": "Ada", "project": project}, attached("https://github.com/acme/api/pull/1")}, but...)...)
	}
	w.db["issues"] = []obj{theirs("SUP-1", "Billing"), theirs("SUP-2", "Later"), theirs("SUP-3", "Billing", obj{"statusType": "completed"})}
	w.states = map[string]any{"acme/api#1": obj{"state": "CLOSED", "title": "A", "closedAt": "2026-12-02T00:00:00Z"}}
	write(t, w.state("linear", "projects", "projects.tsv"), projectsHeader+"\n"+
		"ticket\t1\tSUP-1\tA\tDoing\tstarted\t0\t-\t-\tu\tCore\tBilling\tproject:p1\nticket\t1\tSUP-2\tB\tDoing\tstarted\t0\t-\t-\tu\tCore\tLater\tproject:p2\n"+
		"ticket\t1\tSUP-3\tC\tDone\tcompleted\t0\t-\t-\tu\tCore\tBilling\tproject:p1\n")
	w.same("off duty", w.fine(w.issues(), "off duty").columns("id"))
	write(t, filepath.Join(w.home, "config", "deck", "settings.json"), `{"github": {"repos": ["acme/api"]}, "linear": {"duty": ["billing"], "duty_until": "forever"}}`)
	w.same("on duty", w.fine(w.issues(), "on duty").columns("id", "assignee", "pulls"),
		`SUP-1 Ada [{"pr":"acme/api#1","state":"CLOSED","title":"A","author":"","add":0,"del":0,"at":1796169600}]`)
}

// As Linear links them, whatever their branches and titles name; one it
// doesn't know: as they do
func TestLinearIssuesLinks(t *testing.T) {
	w := newLinearWorld(t, "issues")
	theirs := obj{"assigneeId": "u2", "assignee": "Ada"}
	w.db["issues"] = []obj{ticket("INV-1", theirs), ticket("INV-2", theirs), ticket("INV-3", theirs), ticket("INV-4", theirs), ticket("INV-5", theirs, obj{"statusType": "completed"})}
	on := func(n int) string { return fmt.Sprintf("https://github.com/acme/api/pull/%d", n) }
	w.db["pulls"] = map[string][]string{on(1): {"INV-2", "INV-5"}, on(2): {}}
	write(t, w.state("github", "merge-queue", "queue.tsv"), "#kind\trepo\tnumber\tbranch\ttitle\n"+
		"ready\tacme/api\t1\tinv-1\tA\nready\tacme/api\t2\tinv-3\tINV-3: B\nready\tacme/api\t3\tb\tINV-4: C\n")
	got := w.fine(w.issues(), "linked").columns("id", "linked")
	slices.Sort(got)
	w.same("rows", got, "INV-2 yes", "INV-4 yes", "INV-5 yes")
	links := source.Links()
	if len(links) != 2 || !slices.Equal(links["acme/api#1"], []string{"INV-2", "INV-5"}) || links["acme/api#2"] == nil || len(links["acme/api#2"]) != 0 {
		t.Errorf("links: %v", links)
	}
	for pr, want := range map[string]string{"1": "linear:INV-2", "2": "pr:acme/api#2", "3": "linear:INV-4"} {
		if got := flagsRow(merged{repo: "acme/api", number: pr, branch: "inv-4"}); got != want {
			t.Errorf("%s's note: %s, want %s", pr, got, want)
		}
	}
}

// One deleted, though mentioned on: not listed, its state told open still
func TestLinearIssuesTrashed(t *testing.T) {
	w := newLinearWorld(t, "issues")
	w.db["issues"] = []obj{ticket("INV-1"), ticket("INV-2", obj{"assigneeId": "u2", "assignee": "Ada", "archivedAt": ago(time.Hour)})}
	w.db["inbox"] = []obj{{"id": "n", "category": "mentions", "createdAt": ago(2 * time.Hour), "inboxUrl": "https://linear.app/acme/issue/INV-2/notification/n#c",
		"subject": obj{"type": "Comment", "id": "c2"}}}
	w.same("the other alone", w.fine(w.issues(), "all").columns("id"), "INV-1")
}
