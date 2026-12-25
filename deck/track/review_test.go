package track

import (
	"encoding/json"
	"testing"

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
