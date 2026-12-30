package track

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// patched.tsv is awk's output. The cycle kept where the patch can't tell it
func TestPatchRows(t *testing.T) {
	want, err := os.ReadFile("testdata/patched.tsv")
	if err != nil {
		t.Fatal(err)
	}
	got := joinLines(patchRows(Lines("testdata/projects.tsv"), Lines("testdata/patches")))
	if got != string(want) {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestSortRows(t *testing.T) {
	rows := []string{"2\tb", "10\ta", "2\ta", "-\tz"}
	if got := sortLines(rows, "-rn"); !slices.Equal(got, []string{"10\ta", "2\tb", "2\ta", "-\tz"}) {
		t.Errorf("sort -rn: got %q", got)
	}
}

// A page of tickets that doesn't read: told, not taken for an empty one
func TestTicketPage(t *testing.T) {
	rows, next, err := ticketPage(`{"rows": "[[\"INV-1\", 2]]", "next": "c2"}`)
	if err != nil || len(rows) != 1 || next == nil || *next != "c2" {
		t.Errorf("got %v, %v, %v", rows, next, err)
	}
	for _, bad := range []string{"", "oops", `{"rows": "[[", "next": "-"}`} {
		if _, _, err := ticketPage(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func newProjectsWorld(t *testing.T) *linearWorld {
	w := newLinearWorld(t, "projects")
	w.db["projects"] = []obj{
		{"id": "p2", "name": "Later", "status": obj{"type": "planned", "name": "Planned"}, "url": "https://linear.app/p2"},
		{"id": "p1", "name": "Billing", "status": obj{"type": "started", "name": "In Progress"}, "url": "https://linear.app/p1", "teams": []obj{{"name": "Core"}, {"name": "Data"}}},
		{"id": "p0", "name": "Over", "status": obj{"type": "completed", "name": "Done"}}}
	w.db["cycles"] = obj{"t1": "c5", "t2": "c6"}
	return w
}

func (w *linearWorld) projects(args ...string) result { return w.track("linear-projects", args...) }

func (r result) tickets(names ...string) []string {
	r.rows = slices.DeleteFunc(slices.Clone(r.rows), func(l string) bool { return !strings.HasPrefix(l, "ticket\t") })
	return r.columns(names...)
}

func inProject(id string) obj { return obj{"projectId": id, "project": "Name of " + id} }

func on(day int) obj { return obj{"updatedAt": fmt.Sprintf("2026-12-%02dT10:00:00.000Z", day)} }

func TestLinearProjectsRows(t *testing.T) {
	w := newProjectsWorld(t)
	w.db["page"] = 1 // a ticket a page
	w.db["issues"] = []obj{
		ticket("INV-1", inProject("p1"), on(3), obj{"cycleId": "c5"}),
		ticket("INV-2", inProject("p1"), on(9), obj{"teamId": "t2", "cycleId": "c6", "assigneeId": "u2", "assignee": "Ada"}), // another team's
		ticket("INV-3", on(8), obj{"cycleId": "c4", "labels": []string{"bug", "api"}, "estimate": 0}),
		ticket("INV-4", obj{"updatedAt": ago(time.Hour)}, noOnes, obj{"statusType": "completed", "status": "Done", "teamId": "t1"}),
		ticket("INV-7", on(4), obj{"statusType": "completed"}), // long ago
		ticket("INV-5", on(6), inProject("p9")),                // in a project not mine, of a team of mine
		ticket("INV-8", on(7), inProject("p9"), obj{"teamId": "t2"}),
		ticket("INV-6", on(5), obj{"teamId": "t3"}), // a sub-team's
	}
	w.db["under"] = obj{"t1": []string{"t3"}}
	r := w.fine(w.projects(), "all")
	w.same("spaces", slices.DeleteFunc(r.columns("kind", "id", "title", "state", "team", "space"), func(l string) bool { return strings.HasPrefix(l, "ticket") }),
		"project p1 Billing In Progress Core,Data project:p1", "project p2 Later Planned - project:p2",
		"project p9 Name of p9 - Core project:p9", "team t1 Core - INV team:t1")
	w.same("tickets, the last updated first", r.tickets("id", "space", "type", "assignee", "cycle", "labels", "estimate"),
		"INV-4 team:t1 completed - no - -", "INV-2 project:p1 started Ada yes - -", "INV-3 team:t1 started me no bug,api 0",
		"INV-5 project:p9 started me no - -",
		"INV-1 project:p1 started me yes - -")
}

// More than a call answers: its next ones asked for
func TestLinearProjectsMany(t *testing.T) {
	w := newProjectsWorld(t)
	var all []obj
	for i := range 95 {
		all = append(all, ticket(fmt.Sprint("INV-", i), inProject("p1")))
	}
	w.db["issues"] = all
	if got := w.fine(w.projects(), "all").tickets("id"); len(got) != len(all) {
		t.Errorf("%d tickets, want %d", len(got), len(all))
	}
}

func TestLinearProjectsPatched(t *testing.T) {
	w := newProjectsWorld(t)
	in := func(id string, but ...obj) obj {
		return ticket(id, append([]obj{inProject("p1"), {"cycleId": "c5"}}, but...)...)
	}
	w.db["issues"] = []obj{in("INV-1", on(3)), in("INV-2", on(2))}
	w.fine(w.projects(), "all")

	w.db["issues"] = []obj{in("INV-1", on(3), obj{"status": "Blocked", "delegate": "Robot"}), in("INV-2", on(2), inProject("p9"), obj{"teamId": "t2"}), in("INV-3", on(4))}
	w.same("one changed, one moved away, one new", w.fine(w.projects("--ticket", "INV-1", "INV-2", "INV-3"), "patched").tickets("id", "state", "cycle", "delegate"),
		"INV-1 Blocked yes Robot", "INV-3 In Progress - -")
	w.db["issues"] = []obj{in("INV-3", on(4), inProject("p9"))}
	w.same("in a project not mine", w.fine(w.projects("--ticket", "INV-3"), "moved").tickets("id", "space"), "INV-1 project:p1", "INV-3 project:p9")
	projects := func(r result) []string {
		return slices.DeleteFunc(r.columns("kind", "id"), func(l string) bool { return !strings.HasPrefix(l, "project") })
	}
	w.same("that project listed", projects(w.projects("--cached")), "project p1", "project p2", "project p9")
	w.db["issues"] = []obj{in("INV-3", on(4))}
	w.same("its last ticket out of it: gone", projects(w.fine(w.projects("--ticket", "INV-3"), "moved back")), "project p1", "project p2")
	w.db["issues"] = []obj{in("INV-1", on(3), obj{"statusType": "completed"}), in("INV-3", obj{"updatedAt": ago(time.Hour), "statusType": "completed"})}
	w.same("one done long ago, one lately", w.fine(w.projects("--ticket", "INV-1", "INV-3"), "done").tickets("id", "type"), "INV-3 completed")
}

// Patched while all are asked for: what was read before it doesn't undo it
func TestLinearProjectsPatchedMeanwhile(t *testing.T) {
	w := newProjectsWorld(t)
	at := func(state string) { w.db["issues"] = []obj{ticket("INV-1", inProject("p1"), obj{"status": state})} }
	at("Todo")
	w.fine(w.projects(), "all")
	var once sync.Once
	patches := filepath.Join(w.dir, "patches")
	w.before = func() {
		once.Do(func() {
			row := strings.Join([]string{"ticket", "1", "INV-1", "T", "Blocked", "started"}, "\t")
			write(t, patches, fmt.Sprintf("INV-1\t%d\t%s\n", time.Now().Unix()+1, row))
		})
	}
	w.same("kept", w.fine(w.projects(), "patched meanwhile").tickets("id", "state"), "INV-1 Blocked")
	write(t, patches, fmt.Sprintf("INV-1\t%d\tticket\t1\tINV-1\tT\tOld\n", time.Now().Unix()-60))
	w.same("an older one: read since", w.fine(w.projects(), "after").tickets("id", "state"), "INV-1 Todo")
	if left := Lines(patches); left != nil {
		t.Errorf("patches left: %q", left)
	}
}

func TestLinearProjectsFails(t *testing.T) {
	w := newProjectsWorld(t)
	w.db["issues"] = []obj{ticket("INV-1")}
	w.projects()
	kept := func(when, why string) {
		t.Helper()
		r := w.projects()
		w.stale(r, w.dir, when, why)
		w.same(when, r.tickets("id"), "INV-1")
	}
	w.err = errors.New("could not reach the portal")
	kept("offline", "offline · retrying")
	w.failed = `"team","t1","team:t1","canceled"` // one page of one space
	kept("a page missing", "offline · retrying")
	if r := w.projects("--cached"); r.code != 1 || len(r.tickets("id")) != 1 {
		t.Errorf("--cached: exit %d, %q", r.code, r.rows)
	}
	w.failed = ""
	if r := w.projects("--ticket", "INV-1"); r.code != 1 || len(r.tickets("id")) != 1 {
		t.Errorf("--ticket: exit %d, %q", r.code, r.rows)
	}
	w.err = refused{"not signed in"}
	for _, args := range [][]string{nil, {"--ticket", "INV-1"}, {"--cached"}} {
		if r := w.projects(args...); r.code != 2 {
			t.Errorf("signed out, %q: exit %d", args, r.code)
		}
	}
	w.err = nil
	w.fine(w.projects(), "back")
	w.fine(w.projects("--cached"), "back, --cached")
	if r := w.projects("--ticket"); r.code != 2 || !strings.HasPrefix(r.errs, "Usage: ") {
		t.Errorf("--ticket alone: exit %d, %q", r.code, r.errs)
	}
}

// On duty: new tickets notified; not those open as it starts, nor as a
// project joins, nor mine
func TestLinearProjectsDuty(t *testing.T) {
	w := newProjectsWorld(t)
	duty := func(until, projects string) {
		write(t, filepath.Join(w.home, "config", "deck", "settings.json"), `{"linear": {"duty": [`+projects+`], "duty_until": "`+until+`"}}`)
	}
	in := func(id, project, name string, but ...obj) obj {
		return ticket(id, append([]obj{{"projectId": project, "project": name}, noOnes}, but...)...)
	}
	all := []obj{in("SUP-1", "p1", "Billing"), in("SUP-2", "p2", "Later")}
	more := func(tickets ...obj) { all = append(all, tickets...); w.db["issues"] = all }
	more()
	w.fine(w.projects(), "off duty")
	duty("forever", `"billing"`)
	w.fine(w.projects(), "duty starts")
	more(in("SUP-3", "p1", "Billing"), in("SUP-4", "p2", "Later"), in("SUP-5", "p1", "Billing", obj{"assigneeId": "u1", "assignee": "Me"}),
		in("SUP-6", "p1", "Billing", on(20), obj{"statusType": "completed"}))
	w.fine(w.projects(), "new ones", linearNotice("New in Billing", "SUP-3", "In Progress"))
	w.fine(w.projects(), "told once")
	duty("forever", `"Billing", "Later"`)
	w.fine(w.projects(), "a project joins")
	more(in("SUP-7", "p2", "Later"))
	w.fine(w.projects(), "a new one there", linearNotice("New in Later", "SUP-7", "In Progress"))
	duty("2026-01-01T00:00:00Z", `"Billing"`)
	more(in("SUP-8", "p1", "Billing"))
	w.fine(w.projects(), "over")
	duty("forever", `"Billing"`)
	w.fine(w.projects(), "on again")
}
