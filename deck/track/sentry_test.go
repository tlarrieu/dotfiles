package track

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deck/sentry"
)

type sentryWorld struct {
	*world
	dir     string
	view    obj
	issues  any
	asked   url.Values // of the issues, last
	status  int        // what Sentry answers instead (0: nothing)
	me      string
	prs     []obj // mine naming an issue
	offline bool  // GitHub
}

const sentrySettings = `{"github": {"repos": ["acme/api"]},
  "sentry": {"view": "https://acme.sentry.io/issues/views/42/", "token": "t0ken"}}`

func newSentryWorld(t *testing.T, settings string) *sentryWorld {
	w := &sentryWorld{world: newWorld(t, settings), view: obj{"id": "42", "query": "is:unresolved"}, issues: []obj{}, me: "7"}
	w.dir = w.state("sentry", "issues")
	srv := httptest.NewServer(http.HandlerFunc(w.serve))
	was := newSentry
	newSentry = func(fn string) (*sentry.Client, error) {
		c, err := was(fn)
		if c != nil {
			c.HTTP = &http.Client{Transport: toServer{srv}}
		}
		return c, err
	}
	t.Cleanup(func() { newSentry = was; srv.Close() })
	w.fakeGitHub(func(rw http.ResponseWriter, r *http.Request) {
		if w.offline {
			http.Error(rw, "down", http.StatusBadGateway)
			return
		}
		if mine := fmt.Sprint(question(r).Variables["mine"]); !strings.Contains(mine, "repo:acme/api") {
			t.Errorf("GitHub asked for: %s", mine)
		}
		answer(rw, obj{"data": obj{"mine": nodes(anys(w.prs)...), "theirs": nodes()}})
	})
	return w
}

func anys(all []obj) []any {
	var out []any
	for _, o := range all {
		out = append(out, o)
	}
	return out
}

func (w *sentryWorld) serve(rw http.ResponseWriter, r *http.Request) {
	if w.status != 0 {
		rw.WriteHeader(w.status)
		return
	}
	switch path := strings.TrimPrefix(r.URL.Path, "/api/0/"); path {
	case "organizations/acme/": // its region: the second one asked
		if r.Header.Get("Asked-Host") != "de.sentry.io" {
			rw.WriteHeader(http.StatusNotFound)
		}
	case "organizations/acme/group-search-views/":
		answer(rw, []obj{{"id": "41", "query": "another's"}, w.view})
	case "users/me/":
		answer(rw, obj{"id": w.me})
	case "organizations/acme/issues/":
		w.asked = r.URL.Query()
		answer(rw, w.issues)
	default:
		w.t.Errorf("Sentry asked for: %s", path)
	}
}

func (w *sentryWorld) run(args ...string) result { return w.track("sentry-issues", args...) }

func sentryIssue(id int, but ...obj) obj {
	i := obj{"id": fmt.Sprint(id), "shortId": fmt.Sprint("API-", id), "level": "error", "substatus": "ongoing", "priority": "high",
		"count": "12", "userCount": 3, "permalink": fmt.Sprint("https://acme.sentry.io/issues/", id), "culprit": "Orders#create",
		"firstSeen": "2026-12-01T10:00:00.123456Z", "lastSeen": "2026-12-02T10:00:00Z", "isUnhandled": true,
		"project":  obj{"slug": "api"},
		"metadata": obj{"type": "KeyError", "value": "no such\nkey", "filename": "orders.rb", "function": "create"},
		"stats":    obj{"24h": []any{[]any{1, 2}, []any{2, 5}}}}
	for _, b := range but {
		maps.Copy(i, b)
	}
	return i
}

func sentryNotice(urgency, title, body string, id int) string {
	return fmt.Sprintf("%s|Sentry: API-%d%s|KeyError: no such key %s|https://acme.sentry.io/issues/%d|-|-", urgency, id, title, body, id)
}

func TestSentryIssuesNotifies(t *testing.T) {
	w := newSentryWorld(t, sentrySettings)
	list := func(all ...obj) { w.issues = all }
	regressed, escalating := obj{"substatus": "regressed"}, obj{"substatus": "escalating"}

	list(sentryIssue(1), sentryIssue(2, regressed))
	w.fine(w.run(), "the first run", "normal|Sentry followed|Its issues show in deck|https://acme.sentry.io/issues/views/42/|-|-")
	w.fine(w.run(), "the same")
	list(sentryIssue(1), sentryIssue(3))
	w.fine(w.run(), "a new one", sentryNotice("normal", "", "Orders#create", 3))
	list(sentryIssue(1, regressed), sentryIssue(3))
	w.fine(w.run(), "regressed", sentryNotice("critical", " regressed", "7 events today", 1))
	w.fine(w.run(), "regressed still")
	list(sentryIssue(1, escalating))
	w.fine(w.run(), "escalating", sentryNotice("critical", " escalating", "7 events today", 1))
	list(sentryIssue(1, regressed))
	w.fine(w.run(), "regressed again", sentryNotice("critical", " regressed", "7 events today", 1))
	list()
	w.fine(w.run(), "gone")
	list(sentryIssue(1))
	w.fine(w.run(), "back", sentryNotice("normal", "", "Orders#create", 1))
}

func TestSentryIssuesRows(t *testing.T) {
	w := newSentryWorld(t, sentrySettings)
	who := func(kind, id, name string) obj { return obj{"assignedTo": obj{"type": kind, "id": id, "name": name}} }
	at := func(day int) obj { return obj{"lastSeen": fmt.Sprintf("2026-12-%02dT10:00:00Z", day)} }
	w.issues = []obj{
		sentryIssue(1, at(2)),
		sentryIssue(2, at(5), who("user", "7", "Me")),
		sentryIssue(3, at(4), who("user", "8", "Ada")),
		sentryIssue(4, at(3), who("team", "7", "core"), obj{"isUnhandled": false, "stats": nil, "metadata": obj{}, "title": "A title",
			"substatus": nil, "culprit": ""}),
	}
	w.prs = []obj{
		{"number": 9, "body": "Fixes API-2", "repository": obj{"nameWithOwner": "acme/api"}},
		{"number": 8, "body": "https://acme.sentry.io/issues/2/ and https://acme.sentry.io/issues/3", "repository": obj{"nameWithOwner": "acme/api"}}}
	r := w.run()
	w.same("last seen first", r.columns("id", "assignee", "day", "unhandled", "prs"),
		"2 me 7 yes acme/api#8,acme/api#9", "3 Ada 7 yes acme/api#8", "4 #core 0 no -", "1 - 7 yes -")
	w.same("their fields", r.columns("last", "short", "level", "substatus", "events", "users", "first", "project", "title", "message", "culprit", "file", "func")[2:],
		"1796292000 API-4 error - 12 3 1796119200 api A title - - - -",
		"1796205600 API-1 error ongoing 12 3 1796119200 api KeyError no such key Orders#create orders.rb create")

	w.offline = true
	w.same("GitHub down: their pull requests kept", w.run().columns("id", "prs"),
		"2 acme/api#8,acme/api#9", "3 acme/api#8", "4 -", "1 -")
	w.offline, w.prs = false, nil
	w.same("back", w.run().columns("id", "prs"), "2 -", "3 -", "4 -", "1 -")
}

// The view's: its search, sort, projects, environments and dates
func TestSentryIssuesAsked(t *testing.T) {
	w := newSentryWorld(t, sentrySettings)
	for _, c := range []struct {
		view obj
		want string
	}{
		{obj{"id": "42", "query": "is:unresolved"}, "limit=100 query=is:unresolved sort=date statsPeriod=14d"},
		{obj{"id": "42", "query": "", "querySort": "freq", "projects": []any{5, 6}, "environments": []any{"production"},
			"timeFilters": obj{"period": "7d"}}, "environment=production limit=100 project=5 project=6 query= sort=freq statsPeriod=7d"},
		{obj{"id": "42", "timeFilters": obj{"start": "2026-12-01", "end": "2026-12-02", "period": nil}},
			"end=2026-12-02 limit=100 query= sort=date start=2026-12-01"},
	} {
		w.view = c.view
		w.run()
		got, _ := url.QueryUnescape(strings.ReplaceAll(w.asked.Encode(), "&", " "))
		if got != c.want {
			t.Errorf("%v: asked %s, want %s", c.view, got, c.want)
		}
	}
}

func TestSentryIssuesFails(t *testing.T) {
	w := newSentryWorld(t, sentrySettings)
	w.issues = []obj{sentryIssue(1)}
	w.run()
	kept := func(when, why string) {
		t.Helper()
		r := w.run()
		w.stale(r, w.dir, when, why)
		w.same(when, r.columns("id"), "1")
	}
	w.status = http.StatusUnauthorized
	kept("signed out", "token rejected · renew sentry.token in ")
	w.status = http.StatusTooManyRequests
	kept("too often", "rate limited · retrying")
	w.status = 0
	w.issues = obj{"detail": "odd"}
	kept("an odd answer", "unexpected answer to sentry-issues")
	w.issues = []obj{sentryIssue(1, obj{"lastSeen": "yesterday"})}
	kept("an odd date", "unexpected answer to sentry-issues")
	view := w.view
	w.view = obj{"id": "43"}
	kept("its view gone", "no view 42 in acme · fix sentry.view in ")
	w.view, w.issues = view, []obj{sentryIssue(1)}
	w.fine(w.run(), "back: not told again")
}

// My id not told: asked again, never taken for one
func TestSentryIssuesMe(t *testing.T) {
	w := newSentryWorld(t, sentrySettings)
	w.issues = []obj{sentryIssue(1, obj{"assignedTo": obj{"type": "user", "id": "7", "name": "Me"}})}
	w.me = ""
	w.same("not told", w.run().columns("assignee"), "Me")
	w.me = "7"
	w.same("told", w.run().columns("assignee"), "me")
	w.me = "8"
	w.same("not asked again", w.run().columns("assignee"), "me")
}

func TestSentryIssuesUnconfigured(t *testing.T) {
	w := newSentryWorld(t, `{}`)
	for i, want := range [][]string{{"notify-send"}, nil} {
		r := w.run()
		if r.code != 2 || !strings.Contains(r.errs, "missing view in ") {
			t.Errorf("run %d: exit %d, %q", i, r.code, r.errs)
		}
		w.same("told", r.told, want...)
	}
	if _, err := os.Stat(filepath.Join(w.dir, ".misconfigured")); err != nil {
		t.Error(err)
	}
}
