package linear_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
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

// One acknowledged: those before it too, until it no longer is
func TestIssueAcked(t *testing.T) {
	world(t)
	acked := func() (ids string) {
		out, err := linear.Issue(context.Background(), "INV-1")
		var d struct {
			Comments []struct {
				ID    string
				Acked bool
			}
		}
		if err != nil || json.Unmarshal([]byte(out), &d) != nil || len(d.Comments) != 3 {
			t.Fatalf("%v %s", err, out)
		}
		for _, c := range d.Comments {
			if c.Acked {
				ids += c.ID + " "
			}
		}
		return ids
	}
	if got := acked(); got != "" {
		t.Errorf("none: %q", got)
	}
	for _, id := range []string{"INV-1", "INV-2"} {
		if err := linear.Acknowledge(id, map[string]string{"INV-1": "c2", "INV-2": "c3"}[id]); err != nil {
			t.Fatal(err)
		}
	}
	if got := acked(); got != "c1 c2 " {
		t.Errorf("up to c2: %q", got)
	}
	if err := linear.Unacknowledge("INV-1", "c1", "c2"); err != nil {
		t.Fatal(err)
	}
	if got := acked(); got != "" {
		t.Errorf("undone: %q", got)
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
				Mine         bool
			}
		}
		if err != nil || json.Unmarshal([]byte(out), &d) != nil || len(d.Comments) != 3 || d.States["In review"] != "started" {
			t.Fatalf("%v %s", err, out)
		}
		var lines []string
		for _, e := range d.History {
			mine := ""
			if e.Mine {
				mine = " (mine)"
			}
			lines = append(lines, e.At[:10]+" "+e.Kind+" "+e.By+mine+": "+strings.Join(e.Said, "|"))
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
	db["me"].(obj)["id"] = "u2"
	if got := history(); strings.Count(got, "Ada (mine): ") != 4 || strings.Count(got, "(mine)") != 4 {
		t.Errorf("Ada's, not mine:\n%s", got)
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

// projects: added to world's
func projects(db obj) {
	cleo, me := obj{"type": "User", "id": "u5", "name": "Cleo"}, obj{"type": "User", "id": "u1", "name": "Me"}
	at := func(day int) string { return fmt.Sprintf("2026-12-%02dT10:00:00Z", day) }
	db["projects"] = []obj{
		{"id": "p1", "name": "Billing", "url": "https://linear.app/acme/project/billing-1", "description": "Bills, sent", "content": "# Why",
			"status": obj{"id": "ps3", "name": "In Progress", "type": "started"}, "priority": "High", "health": "atRisk", "progressRatio": 0.426,
			"lead": me, "startDate": "2026-10-01", "targetDate": "2027-01-15", "createdAt": at(1), "creator": cleo,
			"teams": []obj{{"id": "t1", "name": "Core"}}, "labels": []obj{{"id": "pl1", "name": "Kind › Infra"}, {"id": "pl2", "name": "Old"}}, "members": []obj{cleo, me},
			"milestones": []obj{{"id": "m1", "name": "Beta", "status": "next", "progressRatio": 0.5, "targetDate": "2027-01-01"},
				{"id": "m2", "name": "Begun", "progressRatio": 0.004}, {"id": "m3", "name": "Nearly", "progressRatio": 0.996}, {"id": "m4", "name": "All", "progressRatio": 1}, {"id": "m5", "name": "None", "progressRatio": 0}},
			"documents": []obj{{"id": "d1", "title": "Specs", "url": "https://linear.app/acme/document/specs-1"}},
			"links":     []obj{{"id": "k1", "title": "Board", "url": "https://example.com/board"}},
			"updates": []obj{{"id": "up1", "createdAt": at(4), "author": cleo, "health": "atRisk", "body": "Late", "url": "https://linear.app/up1",
				"comments": []obj{{"id": "c8", "createdAt": at(6), "author": me, "body": "Why?", "replies": []obj{{"id": "c9", "createdAt": at(7), "author": cleo, "body": "Ill"}}}}}},
			"comments": []obj{{"id": "c7", "createdAt": at(5), "author": me, "body": "Hello"}}},
		{"id": "p2", "name": "Theirs", "others": true, "status": obj{"id": "ps5", "name": "Paused", "type": "planned"}},
		{"id": "p3", "name": "Later", "status": obj{"id": "ps2", "name": "Planned", "type": "planned"}}}
	db["history"].(obj)["project:p1"] = []obj{{"at": at(3), "type": "milestone_change", "actor": `<user id="u5" label="Cleo" />`,
		"description": `Added milestone <project-milestone id="m1" />`}}
	db["projectLabels"] = []obj{{"id": "pl1", "name": "Kind › Infra"}, {"id": "pl2", "name": "Old"}, {"id": "pl3", "name": "New"}}
}

// A project's page; its updates, their comments their replies, among its own
func TestProjectTold(t *testing.T) {
	db, _ := world(t)
	projects(db)
	out, err := linear.Project(context.Background(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Project struct {
			Name, Content, Status, Health, Lead string
			Priority, Progress                  int
			Labels, Members                     []string
			Milestones                          []struct {
				Name     string
				Progress int
			}
			Documents, Links []struct{ Title, URL string }
		}
		Comments []struct {
			ID, ParentID, Health, URL, Body string
			Update, Mine                    bool
			Author                          struct{ DisplayName string }
		}
		History []struct{ Said []string }
		Found   any
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	p := got.Project
	if told := fmt.Sprint(p.Name, p.Content, p.Status, p.Health, p.Lead, p.Priority, p.Progress, p.Labels, p.Members, p.Milestones, p.Documents, p.Links); told !=
		"Billing# WhyIn ProgressatRiskMe2 43 [Infra Old] [Cleo Me] [{Beta 50} {Begun 1} {Nearly 99} {All 100} {None 0}] [{Specs https://linear.app/acme/document/specs-1}] [{Board https://example.com/board}]" {
		t.Errorf("its page: %s", told)
	}
	var said []string
	for _, c := range got.Comments {
		said = append(said, fmt.Sprintf("%s<%s %s %v %v", c.ID, c.ParentID, c.Health, c.Update, c.Mine))
	}
	if want := []string{"update:up1< atRisk true false", "c7<  false true", "c8<update:up1  false true", "c9<update:up1  false false"}; !slices.Equal(said, want) {
		t.Errorf("said: %q\nwant %q", said, want)
	}
	if got.Comments[0].Author.DisplayName != "cleo" || got.Comments[0].URL != "https://linear.app/up1" || got.Found != nil {
		t.Errorf("an update: %+v, found %v", got.Comments[0], got.Found)
	}
	if len(got.History) != 1 || !strings.Contains(strings.Join(got.History[0].Said, ""), "Beta") {
		t.Errorf("history: %+v", got.History)
	}
	db["down"] = []string{"QueryProjectActivity"}
	if _, err := linear.Project(context.Background(), "p1"); err != nil {
		t.Errorf("its history not told: %v", err)
	}
	if _, err := linear.Project(context.Background(), "nope"); err == nil {
		t.Error("no such project: no error")
	}
}

func TestProjectChanges(t *testing.T) {
	db, calls := world(t)
	projects(db)
	ctx := context.Background()
	for _, c := range []struct {
		name string
		run  func() (string, error)
		want string
	}{
		{"status", func() (string, error) { return linear.SaveProject(ctx, "p1", `{"status": "ps2", "priority": 0}`) },
			`UpdateProject {"project":{"id":"p1"},"priority":0,"status":{"id":"ps2"}}`},
		{"led by me", func() (string, error) { return linear.SaveProject(ctx, "p1", `{"lead": "me"}`) },
			`UpdateProject {"project":{"id":"p1"},"lead":{"id":"u1"}}`},
		{"led by none", func() (string, error) { return linear.SaveProject(ctx, "p1", `{"lead": null}`) },
			`UpdateProject {"project":{"id":"p1"},"lead":null}`},
		{"labels, the others kept", func() (string, error) {
			return linear.SaveProject(ctx, "p1", `{"addLabels": ["pl3"], "removeLabels": ["Old"]}`)
		}, `UpdateProject {"project":{"id":"p1"},"labels":[{"id":"pl1"},{"id":"pl3"}]}`},
		{"description", func() (string, error) {
			return linear.DescribeProject(ctx, "p1", `{"name": "Bills", "content": "# How"}`, "# Why")
		}, `UpdateProject {"project":{"id":"p1"},"name":"Bills","content":[{"type":"replace","value":"# How"}]}`},
		{"update", func() (string, error) { return linear.UpdateProject(ctx, "p1", "onTrack", "Back on track, @ada") },
			`CreateProjectUpdate {"projectId":"p1","health":"onTrack","body":"Back on track, <user id=\"u2\" notify />"}`},
		{"comment", func() (string, error) { return linear.Comment(ctx, "project:p1", "Hi", "") },
			`PostComment {"target":{"type":"Project","id":"p1"},"body":"Hi"}`},
		{"on an update", func() (string, error) { return linear.Comment(ctx, "project:p1", "Hi", "update:up1") },
			`PostComment {"target":{"type":"ProjectUpdate","id":"up1"},"body":"Hi"}`},
		{"reply", func() (string, error) { return linear.Comment(ctx, "project:p1", "Hi", "c7") },
			`PostComment {"target":{"type":"Comment","id":"c7"},"body":"Hi"}`},
		{"update edited", func() (string, error) { return linear.EditComment(ctx, "update:up1", "On time") },
			`UpdateProjectUpdate {"id":"up1","body":"On time"}`},
	} {
		*calls = nil
		if _, err := c.run(); err != nil || len(*calls) != 1 || (*calls)[0] != c.want {
			t.Errorf("%s: %v\n%s\nwant: %s", c.name, err, strings.Join(*calls, "\n"), c.want)
		}
	}
	*calls = nil
	if _, err := linear.DescribeProject(ctx, "p1", `{"content": "x"}`, "# Before"); err == nil || len(*calls) > 0 {
		t.Errorf("changed since: %v, %q", err, *calls)
	}
	db["page"] = 1
	if got, err := linear.ProjectLabels(ctx, "Core"); err != nil || got != "pl1\tInfra\npl2\tOld\npl3\tNew" {
		t.Errorf("labels: %v\n%s", err, got)
	}
	if got, err := linear.ProjectStates(ctx); err != nil || got != "ps5\tPaused\tplanned\nps2\tPlanned\tplanned\nps3\tIn Progress\tstarted" {
		t.Errorf("states: %v\n%s", err, got)
	}
}

// By its own id, not its identifier; none such, or a portal without the tool:
// told, nothing deleted
func TestDelete(t *testing.T) {
	db, calls := world(t)
	if err := linear.Delete(context.Background(), "INV-1"); err != nil || strings.Join(*calls, "|") != `DeleteIssue {"issue":{"id":"uuid-INV-1"}}` {
		t.Errorf("%v %q", err, *calls)
	}
	*calls = nil
	if err := linear.Delete(context.Background(), "INV-9"); err == nil || !strings.Contains(err.Error(), "no ticket INV-9") {
		t.Errorf("none such: %v", err)
	}
	db["without"] = []string{"DeleteIssue"}
	if err := linear.Delete(context.Background(), "INV-1"); err == nil || !strings.Contains(err.Error(), "the MCP portal has no tool to delete tickets") {
		t.Errorf("no tool: %v", err)
	}
	if len(*calls) != 0 {
		t.Errorf("%q", *calls)
	}
}

// One deleted: told so, whatever its status; restored by its own id
func TestRestore(t *testing.T) {
	db, calls := world(t)
	db["issues"].([]obj)[0]["archivedAt"] = "2026-12-03T10:00:00.000Z"
	var told struct {
		Issue struct{ StatusType, UpdatedAt string }
	}
	out, err := linear.Issue(context.Background(), "INV-1")
	if _ = json.Unmarshal([]byte(out), &told); err != nil || told.Issue.StatusType != "trashed" || told.Issue.UpdatedAt != "2026-12-03T10:00:00.000Z" {
		t.Errorf("%v %+v", err, told)
	}
	if err := linear.Restore(context.Background(), "INV-1"); err != nil || strings.Join(*calls, "|") != `RestoreIssue {"issue":{"id":"uuid-INV-1"}}` {
		t.Errorf("%v %q", err, *calls)
	}
}

// Its team by name, its labels by id, me by mine; in the backlog, no status
// told. No such team, a portal without the tool: told, nothing created
func TestCreate(t *testing.T) {
	db, calls := world(t)
	id, err := linear.Create(context.Background(), `{"team":"Core","title":"New","description":"Why","assignee":"me","priority":2,"project":"p1","dueDate":"2027-01-08","labels":["Bug"]}`)
	if want := `CreateIssue {"title":"New","description":"Why","priority":2,"team":{"id":"t1"},"state":{"type":"backlog"},"project":{"id":"p1"},"dueDate":{"date":"2027-01-08"},"assignee":{"id":"u1"},"labels":[{"id":"l2"}]}`; err != nil || id != "INV-99" || !sameCall(strings.Join(*calls, "|"), want) {
		t.Errorf("%v %q %q", err, id, *calls)
	}
	*calls = nil
	if _, err := linear.Create(context.Background(), `{"team":"Core","title":"Bare","state":"s1"}`); err != nil || !sameCall(strings.Join(*calls, "|"), `CreateIssue {"title":"Bare","team":{"id":"t1"},"state":{"id":"s1"}}`) {
		t.Errorf("%v %q", err, *calls)
	}
	*calls = nil
	if _, err := linear.Create(context.Background(), `{"team":"None","title":"New"}`); err == nil || !strings.Contains(err.Error(), "no team None") {
		t.Errorf("no team: %v", err)
	}
	db["without"] = []string{"CreateIssue"}
	if _, err := linear.Create(context.Background(), `{"team":"Core","title":"New"}`); err == nil || !strings.Contains(err.Error(), "the MCP portal has no tool to create tickets") {
		t.Errorf("no tool: %v", err)
	}
	if len(*calls) != 0 {
		t.Errorf("%q", *calls)
	}
}

// sameCall: whatever the order of their arguments
func sameCall(got, want string) bool {
	tool, args, _ := strings.Cut(got, " ")
	wanted, wantedArgs, _ := strings.Cut(want, " ")
	var a, b any
	return tool == wanted && json.Unmarshal([]byte(args), &a) == nil && json.Unmarshal([]byte(wantedArgs), &b) == nil && reflect.DeepEqual(a, b)
}

// A due date set, or none
func TestSaveDue(t *testing.T) {
	_, calls := world(t)
	for fields, want := range map[string]string{`{"dueDate":"2027-01-08"}`: `{"date":"2027-01-08"}`, `{"dueDate":null}`: `null`} {
		*calls = nil
		if _, err := linear.Save(context.Background(), "INV-1", fields); err != nil || !sameCall(strings.Join(*calls, "|"), `UpdateIssue {"issue":{"id":"uuid-INV-1"},"dueDate":`+want+`}`) {
			t.Errorf("%v %q", err, *calls)
		}
	}
}
