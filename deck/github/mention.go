package github

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"deck/files"
	"deck/source"
)

// MentionQuery: what Mention reads, over CommentsQuery. A thread's comments
// by when they were published: createdAt is when they were drafted
const MentionQuery = `isDraft body
said: reviewThreads(last: 50) { nodes { comments(last: 20) { nodes {
  id author { __typename login } body isMinimized viewerDidAuthor state createdAt: publishedAt } } } }`

// MentionSearch: any of teams (org/slug), or me
func MentionSearch(teams []string) string {
	who := []string{"mentions:@me"}
	for _, t := range teams {
		who = append(who, "team:"+t)
	}
	return "(" + strings.Join(who, " OR ") + ")"
}

// quoted text and code: a name there mentions no one, or did in the comment
// quoted
var unsaid = regexp.MustCompile("(?s)```.*?```|`[^`\n]*`|(?m:^[ \t]*>.*$)")

func mentioning(me string, teams []string) *regexp.Regexp {
	names := []string{regexp.QuoteMeta(me)}
	for _, t := range teams {
		names = append(names, regexp.QuoteMeta(t))
	}
	return regexp.MustCompile(`(?i)(?:^|[^\w/@.-])@(?:` + strings.Join(names, "|") + `)(?:$|[^\w/-])`)
}

// Mention: the latest naming me or one of teams (org/slug): its id (the pull
// request's: its description) and when; "": none. answered: I said something
// since, or acknowledged it
func (p *PR) Mention(env DetailsEnv, me string, teams []string) (id string, at time.Time, answered bool) {
	names := mentioning(me, teams)
	var mine time.Time
	look := func(s *said, when *string) {
		t, ok := parseAt(when)
		switch {
		case !ok || Deref(s.State) == "PENDING":
		case s.ViewerDidAuthor:
			if t.After(mine) {
				mine = t
			}
		case t.After(at) && env.heard(s) && names.MatchString(unsaid.ReplaceAllString(Deref(s.Body), " ")):
			id, at = Deref(s.ID), t
		}
	}
	look(&said{ID: &p.ID, Author: p.Author, Body: p.Body, ViewerDidAuthor: p.Login() == me}, &p.CreatedAt)
	for i := range p.Reviews.Nodes {
		look(&p.Reviews.Nodes[i], p.Reviews.Nodes[i].SubmittedAt)
	}
	for i := range p.Conversation.Nodes {
		look(&p.Conversation.Nodes[i], p.Conversation.Nodes[i].CreatedAt)
	}
	for _, t := range p.Said.Nodes {
		for i := range t.Comments.Nodes {
			look(&t.Comments.Nodes[i], t.Comments.Nodes[i].CreatedAt)
		}
	}
	return id, at, !at.After(mine) || env.Acked[id] || MentionAcked(id)
}

// OrgTeams: mine, as org/slug
func (c *Client) OrgTeams(ctx context.Context) ([]string, error) {
	var out []string
	for page := 1; ; page++ {
		var teams []struct {
			Slug         string
			Organization struct{ Login string }
		}
		if err := c.REST(ctx, "GET", "user/teams?per_page=100&page="+strconv.Itoa(page), nil, &teams); err != nil {
			return nil, err
		}
		for _, t := range teams {
			out = append(out, t.Organization.Login+"/"+t.Slug)
		}
		if len(teams) < 100 {
			return out, nil
		}
	}
}

// Apart from AckedFile: e there forgets those acknowledged, once none is left
func mentionsFile() string {
	return filepath.Join(source.StateHome(), "github", "acknowledged-mentions")
}

func ackedMentions() []string {
	data, _ := os.ReadFile(mentionsFile())
	return strings.Fields(string(data))
}

func MentionAcked(id string) bool { return slices.Contains(ackedMentions(), id) }

// AcknowledgeMention: the latest 200 kept
func AcknowledgeMention(id string) error {
	if id == "" || strings.ContainsAny(id, " \t\n") {
		return errors.New("usage: github_acknowledge_mention <comment id>")
	}
	file := mentionsFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return files.Locked(file+".lock", func() error {
		ids := append(ackedMentions(), id)
		return files.Write(file, []byte(strings.Join(ids[max(len(ids)-200, 0):], "\n")+"\n"), 0o644)
	})
}
