package pullrequest

import (
	"strings"
	"testing"
)

// As GitHub's sidebar shows them: to the team asked just before them, if
// they're a member. Asked long after: to none
func TestAssignedBy(t *testing.T) {
	asks := []teamAsk{{"tax-return", "2026-12-08T14:42:43Z"}, {"meta", "2026-12-08T14:42:43Z"},
		{"tax-connect", "2026-12-08T14:42:44Z"}, {"back-end", "2026-12-08T14:42:49Z"}}
	members := map[string][]string{"tilde": {"tax-return"}, "marie": {"tax-connect", "back-end"}, "ann": {"tax-connect"}}
	requests := []rawRequest{
		{Team: "tax-connect", Name: "Tax Connect", CodeOwner: true, At: "2026-12-08T14:42:44Z"},
		{Login: "tilde", Name: "tilde", At: "2026-12-08T14:42:44Z"},
		{Login: "marie", Name: "marie", At: "2026-12-08T14:42:45Z"},
		{Login: "ann", Name: "ann", At: "2026-12-08T14:42:46Z"},
		{Team: "back-end", Name: "Back-End only", At: "2026-12-08T14:42:49Z"},
		{Login: "later", Name: "later", At: "2026-12-09T10:00:00Z"},
	}
	reviews := []rawReview{{Login: "vinc", State: "APPROVED", Teams: []struct{ Slug, Name string }{{"tax-return", "Tax return"}}}}
	var got []string
	for _, r := range reviewers(requests, reviews, asks, members) {
		var under []string
		for _, m := range r.Members {
			under = append(under, m.Name)
		}
		got = append(got, r.Name+"["+strings.Join(under, " ")+"]")
	}
	want := "Tax Connect[marie ann] Back-End only[] Tax return[tilde vinc] later[]"
	if strings.Join(got, " ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, " "), want)
	}
}
