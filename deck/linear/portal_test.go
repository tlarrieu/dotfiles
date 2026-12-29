package linear_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"deck/linear"
	"deck/linear/lineartest"
)

type obj map[string]any

// world: a Linear of a team, Core, and its ticket INV-1; what changes it told
func world(t *testing.T) (db obj, calls *[]string) {
	h := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", h+"/config")
	t.Setenv("XDG_STATE_HOME", h+"/state")
	for path, data := range map[string]string{
		"/config/deck/settings.json":  `{"linear": {"agents": ["robot", "Nobody"]}}`,
		"/state/linear/users.json":    `{"u2": "ada"}`,
		"/state/linear/members/Core":  "u3\tBob Martin\t-\tbob.martin\nu4\tNameless\t-\t-\n",
		"/state/linear/issues/.empty": "",
	} {
		_ = os.MkdirAll(h+path[:strings.LastIndex(path, "/")], 0o755)
		_ = os.WriteFile(h+path, []byte(data), 0o600)
	}
	ada := `<user id="u2" label="Ada" />`
	db = obj{"me": obj{"id": "u1", "name": "Me", "displayName": "me"},
		"teams": []obj{{"id": "t0", "name": "Core tools"}, {"id": "t1", "name": "Parent › Core", "issueStates": []obj{
			{"id": "s4", "name": "Done", "stateType": "completed"}, {"id": "s3", "name": "In review", "stateType": "started"},
			{"id": "s2", "name": "Doing", "stateType": "started"}, {"id": "s1", "name": "Todo", "stateType": "unstarted"}}}},
		"labels": []obj{{"id": "l1", "name": "Kind › Bug", "team": "t9"}, {"id": "l2", "name": "Kind › Bug", "team": "t1"}, {"id": "l3", "name": "api"}},
		"users": []obj{{"id": "u2", "name": "Ada", "displayName": "ada", "team": "t1", "role": "user"}, {"id": "u5", "name": "Cleo", "displayName": "cleo", "role": "user"},
			{"id": "u6", "name": "Guest", "team": "t1", "role": "guest"}, {"id": "r1", "name": "Robot", "displayName": "robot", "email": "x@oauthapp.linear.app", "role": "app"},
			{"id": "r2", "name": "robot", "email": "robot@example.com", "role": "user"}},
		"issues": []obj{{"id": "INV-1", "title": "One", "teamId": "t1", "team": "Core", "statusType": "started", "description": "What for",
			"priority": obj{"name": "High"}, "labels": []string{"Old", "api"}, "relations": []obj{{"type": "blocks", "id": "INV-2"}, {"type": "related", "id": "INV-3", "title": "Three", "status": "Done", "statusType": "completed"}, {"type": "duplicateOf", "id": "INV-4"}},
			"attachments": []obj{{"title": "Doc", "url": "https://example.com/doc"}, {"title": "Fix", "url": "https://github.com/acme/api/pull/1", "linked": true},
				{"title": "Unlinked", "url": "https://github.com/acme/api/pull/2"}}}},
		"comments": obj{"INV-1": []obj{
			{"id": "c1", "author": obj{"id": "u5", "name": "Cleo"}, "createdAt": "2026-12-01T10:00:00Z", "body": "First", "resolvedAt": "2026-12-04T10:00:00Z"},
			{"id": "c2", "author": nil, "botActor": obj{"name": "Sync"}, "createdAt": "2026-12-02T10:00:00Z", "body": "From a bot"},
			{"id": "c3", "author": obj{"id": "u1", "name": "Me"}, "createdAt": "2026-12-03T10:00:00Z", "body": "A reply", "parentId": "c1"}}},
		"history": obj{"INV-1": []obj{
			{"at": "2026-12-05T10:00:00Z", "type": "relation_change", "actor": "Linear", "description": `Blocking issue <issue id="i2" label="INV-2" /> was resolved`},
			{"at": "2026-12-04T10:00:00Z", "type": "title_change", "actor": ada, "description": `Changed title from "A "big" one" to "One"`},
			{"at": "2026-12-03T10:00:00Z", "type": "label_change", "actor": ada, "description": `Added labels: <issue-label id="l1" label="Kind › Bug" />, <issue-label id="l3" label="R&amp;D" />`},
			{"at": "2026-12-02T10:00:00Z", "type": "assignee_change", "actor": "GitHub", "description": "Assigned to " + ada},
			{"at": "2026-12-01T12:00:00Z", "type": "status_change", "actor": ada, "description": `Changed status from "Todo" to "Doing"`},
			{"at": "2026-12-01T11:00:00Z", "type": "assignee_change", "actor": ada, "description": "Assigned to " + ada},
			{"at": "2026-12-01T10:00:00Z", "type": "description_update", "actor": nil, "description": "Updated description"}}},
	}
	calls = &[]string{}
	lineartest.Start(t, func() any { return db }, func(string) error { return nil }, func(c string) { *calls = append(*calls, c) })
	return db, calls
}

func TestIssueTold(t *testing.T) {
	world(t)
	out, err := linear.Issue(context.Background(), "INV-1")
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Issue struct {
			ID, Team, Description string
			Priority              struct{ Value int }
			Labels                []string
			Attachments           []struct{ Title string }
			Relations             struct {
				Blocks, BlockedBy, Related []struct{ ID, Type, Title, Status, StatusType string }
			}
		}
		Comments []struct {
			ID, ParentID, ResolvedAt string
			Mine                     bool
			Author                   struct{ Name, DisplayName string }
		}
	}
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatal(err)
	}
	i := d.Issue
	if i.ID != "INV-1" || i.Team != "Core" || i.Description != "What for" || i.Priority.Value != 2 || !slices.Equal(i.Labels, []string{"Old", "api"}) ||
		len(i.Attachments) != 2 || len(i.Relations.Blocks) != 1 || i.Relations.Blocks[0].ID != "INV-2" || len(i.Relations.BlockedBy) != 0 {
		t.Errorf("%+v", i)
	}
	if got := fmt.Sprint(i.Relations.Related); got != "[{INV-3 related Three Done completed} {INV-4 duplicateOf   }]" {
		t.Errorf("related: %s", got)
	}
	c := d.Comments
	if len(c) != 3 || c[0].Author.DisplayName != "cleo" || c[0].ResolvedAt == "" || c[0].Mine || c[1].Author.Name != "Sync" || c[2].ParentID != "c1" || !c[2].Mine {
		t.Errorf("%+v", c)
	}
	if _, err := linear.Issue(context.Background(), "INV-404"); err == nil || !strings.Contains(err.Error(), "no ticket INV-404") {
		t.Errorf("none such: %v", err)
	}
}

// The oldest first, their values apart from their words
func TestHistory(t *testing.T) {
	db, _ := world(t)
	history := func() string {
		out, err := linear.Issue(context.Background(), "INV-1")
		var d struct {
			Comments []any
			States   map[string]string
			History  []struct {
				Kind, By, At string
				Said         []string
			}
		}
		if err != nil || json.Unmarshal([]byte(out), &d) != nil || len(d.Comments) != 3 || d.States["In review"] != "started" {
			t.Fatalf("%v %s", err, out)
		}
		var lines []string
		for _, e := range d.History {
			lines = append(lines, e.At[:10]+" "+e.Kind+" "+e.By+": "+strings.Join(e.Said, "|"))
		}
		return strings.Join(lines, "\n")
	}
	want := `2026-12-01 description_update someone: Updated the description
2026-12-01 assignee_change Ada: Self-assigned it
2026-12-01 status_change Ada: Moved from |Todo| to |Doing|
2026-12-02 assignee_change GitHub: Assigned it to |Ada|
2026-12-03 label_change Ada: Added labels |Bug|, |R&D|
2026-12-04 title_change Ada: Changed title from |A "big" one| to |One|
2026-12-05 relation_change : Blocking issue |INV-2| was resolved`
	if got := history(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	db["down"] = []string{"QueryIssueActivity"}
	if got := history(); got != "" {
		t.Errorf("down: %s", got)
	}
}

func TestChanges(t *testing.T) {
	_, calls := world(t)
	ctx := context.Background()
	for _, c := range []struct {
		name string
		run  func() (string, error)
		want string
	}{
		{"state", func() (string, error) { return linear.Save(ctx, "INV-1", `{"state": "s1", "priority": 0}`) },
			`UpdateIssue {"issue":{"id":"uuid-INV-1"},"priority":0,"state":{"id":"s1"}}`},
		{"to me", func() (string, error) { return linear.Save(ctx, "INV-1", `{"assignee": "me"}`) },
			`UpdateIssue {"issue":{"id":"uuid-INV-1"},"assignee":{"id":"u1"}}`},
		{"no one's, in no project", func() (string, error) {
			return linear.Save(ctx, "INV-1", `{"assignee": null, "project": null, "delegate": "r1"}`)
		},
			`UpdateIssue {"issue":{"id":"uuid-INV-1"},"delegate":{"id":"r1"},"project":null,"assignee":null}`},
		{"labels: its team's", func() (string, error) {
			return linear.Save(ctx, "INV-1", `{"addLabels": ["Bug"], "removeLabels": ["Old", "Gone"]}`)
		}, `UpdateIssue {"issue":{"id":"uuid-INV-1"},"labels":[{"type":"add","ids":["l2"]},{"type":"remove","ids":["label-Old"]}]}`},
		{"description", func() (string, error) { return linear.Describe(ctx, "INV-1", `{"description": "New"}`, "What for") },
			`UpdateIssue {"issue":{"id":"uuid-INV-1"},"description":"New"}`},
		{"comment", func() (string, error) {
			return linear.Comment(ctx, "INV-1", "@ada, (@bob.martin). @who `@ada` a@ada.example", "")
		}, `PostComment {"target":{"type":"Issue","id":"uuid-INV-1"},"body":"<user id=\"u2\" notify />, (<user id=\"u3\" notify />). @who ` + "`@ada`" + ` a@ada.example"}`},
		{"reply", func() (string, error) { return linear.Comment(ctx, "INV-1", "Yes\n\"$x\" `y`", "c1") },
			`PostComment {"target":{"type":"Comment","id":"c1"},"body":"Yes\n\"$x\" ` + "`y`" + `"}`},
		{"edited", func() (string, error) { return linear.EditComment(ctx, "c3", "No") }, `EditComment {"comment":{"id":"c3"},"body":"No"}`},
	} {
		*calls = nil
		if _, err := c.run(); err != nil || len(*calls) != 1 || (*calls)[0] != c.want {
			t.Errorf("%s: %v\n%s\nwant: %s", c.name, err, strings.Join(*calls, "\n"), c.want)
		}
	}
	*calls = nil
	if _, err := linear.Save(ctx, "INV-1", `{"addLabels": ["Nope"]}`); err == nil || len(*calls) > 0 {
		t.Errorf("an unknown label: %v, %q", err, *calls)
	}
}

func TestLists(t *testing.T) {
	db, _ := world(t)
	db["page"] = 1 // one a page
	for name, c := range map[string]struct {
		run  func(context.Context, string) (string, error)
		want string
	}{
		"labels":  {linear.Labels, "api\nBug"},
		"members": {linear.Members, "u1\tMe\tyes\tme\nu2\tAda\t-\tada\nr1\tRobot\tagent\trobot"},
		"states":  {linear.States, "s1\tTodo\tunstarted\ns2\tDoing\tstarted\ns3\tIn review\tstarted\ns4\tDone\tcompleted"},
	} {
		if got, err := c.run(context.Background(), "Core"); err != nil || got != c.want {
			t.Errorf("%s: %v\n%s\nwant:\n%s", name, err, got, c.want)
		}
		if _, err := c.run(context.Background(), "Gone"); err == nil {
			t.Errorf("%s: no error for no team", name)
		}
	}
}
