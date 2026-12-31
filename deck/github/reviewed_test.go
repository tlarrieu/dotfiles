package github

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestLastReviewed(t *testing.T) {
	review := func(mine bool, state, body, oid string, answers ...bool) string {
		var said []string
		for _, answer := range answers {
			said = append(said, map[bool]string{true: `{"replyTo": {"id": "c"}}`, false: `{"replyTo": null}`}[answer])
		}
		return fmt.Sprintf(`{"viewerDidAuthor": %t, "state": %q, "body": %q, "commit": {"oid": %q}, "comments": {"nodes": [%s]}}`,
			mine, state, body, oid, strings.Join(said, ","))
	}
	first := review(true, "COMMENTED", "", "a", false)
	for name, c := range map[string]struct {
		reviews []string
		want    string
	}{
		"none":                {nil, ""},
		"another's":           {[]string{first, review(false, "APPROVED", "", "b")}, "a"},
		"the last":            {[]string{first, review(true, "APPROVED", "", "b")}, "b"},
		"not submitted":       {[]string{first, review(true, "PENDING", "", "b", false)}, "a"},
		"an answer":           {[]string{first, review(true, "COMMENTED", "", "b", true)}, "a"},
		"answers alone":       {[]string{review(true, "COMMENTED", "", "b", true, true)}, ""},
		"answers and more":    {[]string{first, review(true, "COMMENTED", "", "b", true, false)}, "b"},
		"an answer, a body":   {[]string{first, review(true, "COMMENTED", "Read", "b", true)}, "b"},
		"approved, an answer": {[]string{first, review(true, "APPROVED", "", "b", true)}, "b"},
		"its commit gone":     {[]string{first, `{"viewerDidAuthor": true, "state": "APPROVED", "body": "", "commit": null, "comments": {"nodes": []}}`}, "a"},
	} {
		gh := fake(t, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"data": {"repository": {"pullRequest": {"reviews": {"nodes": [%s]}}}}}`, strings.Join(c.reviews, ","))
		})
		if got, err := gh.LastReviewed(context.Background(), "acme/api", 7); err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", name, got, err, c.want)
		}
	}
}
