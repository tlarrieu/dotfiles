package github

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
)

type member struct {
	Login string
	Name  *string
}

type myTeam struct {
	Slug    string
	Name    *string
	Members struct {
		TotalCount int
		Nodes      []member
	}
}

// People: who can review in org, for deck's ga on a pull request: its
// teams, then its people, a line each: their kind (team, user), id (a
// team's slug, a login), name (else the id), whose (mine: a team of mine,
// me; teammate: a member of a team of mine, but company-wide ones, over 50
// members; -: none of those), bot (bots: deck's github.bots; else -), tab
// separated. mine: my teams and teammates alone (and me), at once; else all
// of them, 100 at a time: github_people
func (c *Client) People(ctx context.Context, org string, mine bool, bots []string) ([]string, error) {
	var me member
	if err := c.REST(ctx, http.MethodGet, "user", nil, &me); err != nil {
		return nil, err
	}
	var a struct {
		Organization *struct {
			Teams struct{ Nodes []myTeam }
		}
	}
	if err := c.Query(ctx, `query($org: String!, $me: String!) { organization(login: $org) {
      teams(first: 100, userLogins: [$me]) { nodes { slug name members(first: 51) { totalCount nodes { login name } } } } } }`,
		map[string]any{"org": org, "me": me.Login}, &a); err != nil {
		return nil, err
	}
	var my []myTeam
	if a.Organization != nil {
		my = a.Organization.Teams.Nodes
	}
	type team struct {
		Slug string
		Name *string
	}
	var teams []team
	var all []member
	if mine {
		all = []member{me}
		for _, t := range my {
			teams = append(teams, team{t.Slug, t.Name})
			if t.Members.TotalCount <= 50 {
				all = append(all, t.Members.Nodes...)
			}
		}
	} else {
		var err error
		if teams, err = pages[team](ctx, c, 60*time.Second, `query($org: String!, $endCursor: String) { organization(login: $org) {
        teams(first: 100, after: $endCursor) { nodes { slug name } pageInfo { hasNextPage endCursor } } } }`, org, "teams"); err != nil {
			return nil, err
		}
		if all, err = pages[member](ctx, c, 120*time.Second, `query($org: String!, $endCursor: String) { organization(login: $org) {
        membersWithRole(first: 100, after: $endCursor) { nodes { login name } pageInfo { hasNextPage endCursor } } } }`, org, "membersWithRole"); err != nil {
			return nil, err
		}
	}
	var myTeams, mates []string
	for _, t := range my {
		myTeams = append(myTeams, t.Slug)
		if t.Members.TotalCount <= 50 {
			for _, m := range t.Members.Nodes {
				mates = append(mates, m.Login)
			}
		}
	}
	named := func(name *string, id string) string { return cmp.Or(deref(name), id) }
	var out, rest []string
	for _, t := range teams { // (mine first)
		line := tsv("team", t.Slug, named(t.Name, t.Slug), "mine", "-")
		if slices.Contains(myTeams, t.Slug) {
			out = append(out, line)
		} else {
			rest = append(rest, tsv("team", t.Slug, named(t.Name, t.Slug), "-", "-"))
		}
	}
	out = append(out, rest...)
	slices.SortStableFunc(all, func(a, b member) int { return strings.Compare(a.Login, b.Login) }) // (unique_by(.id))
	all = slices.CompactFunc(all, func(a, b member) bool { return a.Login == b.Login })
	var ranked [3][]string // (me, teammates, others)
	for _, m := range all {
		whose, rank := "-", 2
		if m.Login == me.Login {
			whose, rank = "me", 0
		} else if slices.Contains(mates, m.Login) {
			whose, rank = "teammate", 1
		}
		bot := "-"
		if slices.Contains(bots, m.Login) {
			bot = "bot"
		}
		ranked[rank] = append(ranked[rank], tsv("user", m.Login, named(m.Name, m.Login), whose, bot))
	}
	for _, r := range ranked {
		out = append(out, r...)
	}
	return out, nil
}

// pages: an organization's connection (field), page after page
func pages[T any](ctx context.Context, c *Client, limit time.Duration, query, org, field string) ([]T, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var out []T
	vars := map[string]any{"org": org, "endCursor": nil}
	for {
		var a struct {
			Organization map[string]struct {
				Nodes    []T
				PageInfo struct {
					HasNextPage bool
					EndCursor   string
				}
			}
		}
		if err := c.Query(ctx, query, vars, &a); err != nil {
			return nil, err
		}
		page := a.Organization[field]
		out = append(out, page.Nodes...)
		if !page.PageInfo.HasNextPage {
			return out, nil
		}
		vars["endCursor"] = page.PageInfo.EndCursor
	}
}

// tsv: fields as jq's @tsv joins them (tabs, line breaks, backslashes
// escaped)
func tsv(fields ...string) string {
	esc := strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`)
	for i, f := range fields {
		fields[i] = esc.Replace(f)
	}
	return strings.Join(fields, "\t")
}
