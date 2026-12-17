package sentry

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// to: every request sent to srv, whatever its host (the host kept, in X-Host)
type to struct{ srv *httptest.Server }

func (t to) RoundTrip(r *http.Request) (*http.Response, error) {
	u, _ := url.Parse(t.srv.URL)
	r = r.Clone(r.Context())
	r.Header.Set("X-Host", r.URL.Host)
	r.URL.Scheme, r.URL.Host = u.Scheme, u.Host
	return http.DefaultTransport.RoundTrip(r)
}

// fake: a client on a fake Sentry: answers by host and path (and query)
func fake(t *testing.T, answers map[string]string) (*Client, *[]string) {
	t.Helper()
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-Host") + r.URL.Path
		if r.URL.RawQuery != "" {
			key += "?" + r.URL.RawQuery
		}
		calls = append(calls, r.Method+" "+key)
		if r.Header.Get("Authorization") != "Bearer t0ken" {
			t.Errorf("%s: %q", key, r.Header.Get("Authorization"))
		}
		answer, ok := answers[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if head, body, ok := strings.Cut(answer, "\n\n"); ok && strings.HasPrefix(head, "Link:") {
			w.Header().Set("Link", strings.TrimPrefix(head, "Link: "))
			answer = body
		}
		fmt.Fprint(w, answer)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	return &Client{Org: "acme", Token: "t0ken", HTTP: &http.Client{Transport: to{srv}}}, &calls
}

// The region: found once (us answering), kept
func TestBase(t *testing.T) {
	c, calls := fake(t, map[string]string{"de.sentry.io/api/0/organizations/acme/": "{}",
		"de.sentry.io/api/0/organizations/acme/issues/1/": `{"id": "1"}`})
	if _, err := c.Issue(context.Background(), "1"); err != nil {
		t.Fatal(err)
	}
	kept, _ := os.ReadFile(filepath.Join(os.Getenv("XDG_STATE_HOME"), "sentry", "region.acme"))
	if string(kept) != "https://de.sentry.io\n" || !reflect.DeepEqual(*calls, []string{"GET us.sentry.io/api/0/organizations/acme/",
		"GET de.sentry.io/api/0/organizations/acme/", "GET de.sentry.io/api/0/organizations/acme/issues/1/"}) {
		t.Errorf("%q %v", kept, *calls)
	}
	c2 := &Client{Org: "acme", Token: "t0ken", HTTP: c.HTTP}
	if c2.base(context.Background()) != "https://de.sentry.io" {
		t.Error("not kept")
	}
	if _, _, err := (&Client{Org: "acme", HTTP: c.HTTP}).call(context.Background(), "GET", "x", nil); err == nil ||
		!strings.HasPrefix(err.Error(), "missing token in ") {
		t.Errorf("%v", err)
	}
}

func TestIssue(t *testing.T) {
	c, _ := fake(t, map[string]string{
		"us.sentry.io/api/0/organizations/acme/": "{}",
		"us.sentry.io/api/0/organizations/acme/issues/1/": `{"id": "1", "shortId": "API-1", "title": "Boom", "level": "error",
		  "count": "1234", "userCount": 7, "firstSeen": "2026-01-01T00:00:00Z", "isUnhandled": true, "project": {"slug": "api"},
		  "metadata": {"value": "it blew", "filename": "a.rb"}, "assignedTo": {"type": "user", "id": "42", "name": "Ada"},
		  "permalink": "https://acme.sentry.io/issues/1/", "extra": "dropped"}`,
		"us.sentry.io/api/0/organizations/acme/issues/2/": `{"id": "2", "title": "T", "count": "lots", "metadata": {"type": "KeyError"},
		  "assignedTo": {"type": "team", "name": "core"}}`,
		"us.sentry.io/api/0/organizations/acme/issues/3/": `{"id": "3", "assignedTo": {"type": "user", "id": "9", "name": "Bea"}, "count": 5}`,
		"us.sentry.io/api/0/organizations/acme/issues/1/events/latest/": `{"tags": [{"key": "release", "value": "v1"}, {"key": "environment", "value": "prod"},
		  {"key": "release", "value": "v2"}], "entries": [{"type": "message"}, {"type": "exception", "data": {"values": [
		    {"type": "Cause", "value": "first", "stacktrace": {"frames": [
		      {"inApp": true, "module": "m", "lineNo": 3, "function": "f", "context": [[2, "a"], [3, "b"]]},
		      {"inApp": false, "filename": "lib.rb"},
		      {"inApp": true, "absPath": "/x.rb", "lineNo": 9, "function": "g"}]}},
		    {"type": "Boom", "value": "then", "stacktrace": null}]}}]}`,
	})
	_ = os.MkdirAll(issuesDir(), 0o755)
	_ = os.WriteFile(filepath.Join(issuesDir(), ".me"), []byte("42\n"), 0o644)
	ctx := context.Background()
	for id, want := range map[string]string{
		"1": `{"id":"1","shortId":"API-1","title":"Boom","level":"error","substatus":null,"priority":null,"culprit":null,"permalink":"https://acme.sentry.io/issues/1/","count":1234,"userCount":7,"firstSeen":"2026-01-01T00:00:00Z","isUnhandled":true,"project":"api","type":"Boom","value":"it blew","filename":"a.rb","function":null,"assignee":"me"}`,
		"2": `{"id":"2","shortId":null,"title":"T","level":null,"substatus":null,"priority":null,"culprit":null,"permalink":null,"count":0,"userCount":null,"firstSeen":null,"isUnhandled":null,"project":null,"type":"KeyError","value":null,"filename":null,"function":null,"assignee":"#core"}`,
		"3": `{"id":"3","shortId":null,"title":null,"level":null,"substatus":null,"priority":null,"culprit":null,"permalink":null,"count":5,"userCount":null,"firstSeen":null,"isUnhandled":null,"project":null,"type":null,"value":null,"filename":null,"function":null,"assignee":"Bea"}`,
	} {
		if got, err := c.Issue(ctx, id); err != nil || got != want {
			t.Errorf("%s: %v\n%s\nwant\n%s", id, err, got, want)
		}
	}
	want := `{"tags":{"release":"v2","environment":"prod"},"exceptions":[{"type":"Boom","value":"then","frames":[]},{"type":"Cause","value":"first","frames":[{"file":"/x.rb","line":9,"function":"g","context":[]},{"file":"m","line":3,"function":"f","context":[{"line":2,"code":"a"},{"line":3,"code":"b"}]}]}]}`
	if got, err := c.IssueEvent(ctx, "1"); err != nil || got != want {
		t.Errorf("%v\n%s\nwant\n%s", err, got, want)
	}
}

// Assignees: me (sentry.io's users/me), my teams' members (page after
// page), my teams; a team's members unreadable: the organization's users
func TestAssignees(t *testing.T) {
	answers := map[string]string{
		"us.sentry.io/api/0/organizations/acme/": "{}",
		"sentry.io/api/0/users/me/":              `{"id": "1", "name": "Me Myself"}`,
		"us.sentry.io/api/0/organizations/acme/teams/?per_page=100": `Link: <x>; rel="previous"; results="false"; cursor="0", <y>; rel="next"; results="true"; cursor="100:1:0"

[{"id": "20", "slug": "web", "isMember": true}, {"id": "10", "slug": "core", "isMember": true}]`,
		"us.sentry.io/api/0/organizations/acme/teams/?per_page=100&cursor=100:1:0": `Link: <y>; rel="next"; results="false"; cursor="100:2:0"

[{"id": "30", "slug": "ops", "isMember": false}, {"id": "10", "slug": "core", "isMember": true}]`,
		"us.sentry.io/api/0/teams/acme/core/members/?per_page=100": `[{"user": {"id": "1", "name": "Me Myself"}}, {"user": {"id": "3", "email": "jane.doe@acme.example"}}]`,
		"us.sentry.io/api/0/teams/acme/web/members/?per_page=100":  `[{"user": {"id": "2", "name": "Ada\tL"}}, {"id": "4", "username": "élise.x@acme.example"}]`,
	}
	c, _ := fake(t, answers)
	got, err := c.Assignees(context.Background())
	want := []string{"user:1\tMe Myself\tyes", "user:2\tAda\\tL\t-", "user:3\tJane Doe\t-", "user:4\télise X\t-", "team:10\t#core\t-", "team:20\t#web\t-"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%v\n%q\nwant\n%q", err, got, want)
	}
	delete(answers, "us.sentry.io/api/0/teams/acme/web/members/?per_page=100")
	answers["us.sentry.io/api/0/organizations/acme/users/?per_page=100"] = `[{"id": "5", "name": "Zed"}]`
	c, _ = fake(t, answers)
	got, err = c.Assignees(context.Background())
	want = []string{"user:1\tMe Myself\tyes", "user:5\tZed\t-", "team:10\t#core\t-", "team:20\t#web\t-"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%v\n%q\nwant\n%q", err, got, want)
	}
}

// Misconfigured: said, the file telling it written once
func TestNew(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("PATH", t.TempDir()) // (no notify-send)
	_ = os.MkdirAll(cfg+"/deck", 0o755)
	_ = os.WriteFile(cfg+"/deck/settings.json", []byte(`{"sentry": {"view": "https://acme.sentry.io/issues/"}}`), 0o600)
	if _, err := New("sentry_issue"); err == nil || !strings.Contains(err.Error(), "sentry_issue: invalid view in ") {
		t.Errorf("%v", err)
	}
	said, _ := os.ReadFile(filepath.Join(issuesDir(), ".misconfigured"))
	if !strings.HasPrefix(string(said), "sentry_issue: invalid view in ") {
		t.Errorf("%q", said)
	}
	_ = os.WriteFile(cfg+"/deck/settings.json", []byte(`{"sentry": {"view": "https://acme.sentry.io/issues/views/12/", "token": "t"}}`), 0o600)
	if c, err := New("sentry_issue"); err != nil || c.Org != "acme" || c.Token != "t" {
		t.Errorf("%v %v", c, err)
	}
	if _, err := os.Stat(filepath.Join(issuesDir(), ".misconfigured")); err == nil {
		t.Error("still misconfigured")
	}
}
