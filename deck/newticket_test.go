package main

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"deck/board"
	"deck/source"

	tea "github.com/charmbracelet/bubbletea"
)

func createdWith(t *testing.T, s *stubs, want string) {
	t.Helper()
	var got, wanted any
	_ = json.Unmarshal([]byte(strings.TrimPrefix(s.lastOf("linear_create"), "linear_create ")), &got)
	if err := json.Unmarshal([]byte(want), &wanted); err != nil || !reflect.DeepEqual(got, wanted) {
		t.Errorf("created %q, want %s", s.lastOf("linear_create"), want)
	}
}

func onRow(t *testing.T, key string) (*model, *stubs) {
	t.Helper()
	m, s := demoModel(t)
	press(m, "g", "b")
	pickKey(t, m, key)
	s.replies["linear_create"] = "INV-50\n"
	return m, s
}

// C, a title, ctrl+enter: mine, in the backlog, in the project of the ticket or
// the project under the cursor; the cursor on it once listed
func TestNewTicket(t *testing.T) {
	m, s := onRow(t, "space:INV-29")
	press(m, "C", "ctrl+enter")
	if m.newticket == nil || s.times("linear_create") != 0 || m.note != "No title" {
		t.Fatalf("created without a title: %q", m.note)
	}
	typed(m, "Say C and q")
	wantIn(t, screen(m), "new ticket in Invoicing", "Say C and q", "Add description…", "Backlog", "Priority", "Me", "Labels", "E-invoicing", "No due date", "Export invoices")
	press(m, "enter")
	typed(m, "Because")
	press(m, "enter")
	typed(m, "so")
	press(m, "ctrl+enter")
	createdWith(t, s, `{"title":"Say C and q","description":"Because\nso","team":"Invoicing","project":"p1","assignee":"me"}`)
	if m.newticket != nil || s.last(s.reran) != "linear-projects --ticket INV-50 linear-issues" || !strings.Contains(m.note, "INV-50: created") || len(m.syncing) > 0 {
		t.Errorf("after: %q %q %v", s.reran, m.note, m.syncing)
	}
	spaces, tickets := board.Spaces([]source.Record{
		{"kind": "project", "id": "p1", "title": "E-invoicing", "state": "In Progress", "team": "Invoicing", "space": "project:p1", "mine": "yes", "type": "started"},
		{"kind": "ticket", "id": "INV-29", "title": "Was", "state": "Todo", "type": "unstarted", "space": "project:p1", "team": "Invoicing", "updated": "1"},
		{"kind": "ticket", "id": "INV-50", "title": "Say C and q", "state": "Backlog", "type": "backlog", "space": "project:p1", "team": "Invoicing", "assignee": "me", "updated": "2"},
	}, nil, nil, nil, demoLabels, "/c/api")
	m.Update(boardMsg{tickets, board.Status{Spaces: spaces}})
	if m.selected().Ticket == nil || m.selected().Ticket.ID != "INV-50" {
		t.Errorf("not on it: %+v", m.selected())
	}
}

// On a project, in it; on a team's board, or nothing of Linear's: in no project
func TestNewTicketWhere(t *testing.T) {
	for key, project := range map[string]string{"p2": "Credit notes", "t1": ""} {
		m, _ := demoModel(t)
		press(m, "g", "b")
		m.cursor = slices.IndexFunc(m.visible, func(r *board.Row) bool { return r.Head != nil && r.Head.ID == key })
		if press(m, "C"); m.newticket == nil || m.newticket.row.Ticket.Project != project || m.newticket.row.Ticket.Team != "Invoicing" {
			t.Errorf("%s: %+v", key, m.newticket)
		}
	}
	m, _ := demoModel(t)
	m.cursor = slices.IndexFunc(m.visible, func(r *board.Row) bool { return linearTeam(r) == "" })
	if press(m, "C"); m.newticket == nil || m.newticket.row.Ticket.Project != "" || m.newticket.row.Ticket.Team != "Invoicing" {
		t.Errorf("nothing of Linear's: %+v", m.newticket)
	}
	m.newticket, m.status.Spaces = nil, nil
	if press(m, "C"); m.newticket != nil || !strings.Contains(m.note, "No Linear team") {
		t.Errorf("no team: %q", m.note)
	}
}

// Its fields: picked as on a row, its keys with alt, saved nowhere till it's
// created; unset by the same pickers
func TestNewTicketFields(t *testing.T) {
	m, s := onRow(t, "space:INV-29")
	s.replies["linear_states"] = ticketStates
	s.replies["linear_members"] = "u1\tAda Me\tyes\tada\nu2\tBob Durand\t-\tbob\n"
	s.replies["linear_labels"] = "Bug\nFeature\n"
	press(m, "C")
	typed(m, "spalPd")
	press(m, "alt+s")
	wantIn(t, screen(m), "status on new ticket", "Todo")
	if strings.Contains(screen(m), "Delete") {
		t.Error("Delete offered")
	}
	press(m, "down", "enter", "alt+p", "down", "down", "enter", "alt+a")
	wantIn(t, screen(m), "assignee on new ticket", "Ada Me")
	press(m, "down", "enter", "alt+l")
	wantIn(t, screen(m), "labels on new ticket")
	press(m, "tab", "enter", "tab", "alt+P")
	wantIn(t, screen(m), "project for new ticket", "Credit notes")
	press(m, "enter", "alt+d")
	wantIn(t, screen(m), "due date of new ticket")
	press(m, "enter")
	wantIn(t, screen(m), "Todo", "High", "Bob Durand", "Credit notes")
	if s.times("linear_save") != 0 || s.times("linear_create") != 0 {
		t.Fatalf("saved: %q", s.called)
	}
	due := m.newticket.row.Ticket.Due.Format("2006-01-02")
	label := m.newticket.row.Ticket.Labels
	press(m, "ctrl+enter")
	out, _ := json.Marshal(label)
	createdWith(t, s, `{"title":"spalPd","team":"Invoicing","project":"p2","assignee":"u2","state":"s2","priority":2,"labels":`+string(out)+`,"dueDate":"`+due+`"}`)
	if len(label) != 1 {
		t.Errorf("labels %q", label)
	}

	press(m, "C")
	typed(m, "Bare")
	press(m, "alt+a", "enter", "alt+d", "enter", "alt+d")
	wantIn(t, screen(m), "t today · ⌫ none")
	press(m, "backspace", "ctrl+enter")
	createdWith(t, s, `{"title":"Bare","team":"Invoicing","project":"p1","state":"s1"}`)
}

// esc keeps it for C; ctrl+c, ctrl+z: discarded, back; nothing typed: neither
func TestNewTicketLeft(t *testing.T) {
	m, _ := onRow(t, "space:INV-29")
	press(m, "C", "esc")
	if m.newticket != nil || len(m.leftTickets) != 0 {
		t.Error("nothing typed, kept")
	}
	press(m, "C")
	typed(m, "Half")
	press(m, "esc")
	wantIn(t, m.note, "C to go back to it")
	if press(m, "C"); m.newticket == nil || m.newticket.title.Input.Value() != "Half" || len(m.leftTickets) != 0 {
		t.Fatalf("not back: %+v", m.newticket)
	}
	press(m, "ctrl+c")
	if m.newticket != nil {
		t.Fatal("not closed")
	}
	if press(m, "ctrl+z"); m.newticket == nil || m.newticket.title.Input.Value() != "Half" {
		t.Error("ctrl+z: not back")
	}
	typed(m, "!")
	if got := m.newticket.title.Input.Value(); got != "Half!" {
		t.Errorf("not typed in: %q", got)
	}
}

// Refused: why told, its form back as it was
func TestNewTicketRefused(t *testing.T) {
	m, s := onRow(t, "space:INV-29")
	s.replies["linear_create"] = "!the MCP portal has no tool to create tickets"
	press(m, "C")
	typed(m, "Title")
	press(m, "ctrl+enter")
	wantIn(t, s.last(s.failed), "“Title”: not created: the MCP portal has no tool")
	if m.newticket == nil || m.newticket.title.Input.Value() != "Title" || len(m.syncing) > 0 {
		t.Errorf("not back: %+v", m.newticket)
	}
}

// Another team, several listed: what was the former's goes
func TestNewTicketTeam(t *testing.T) {
	m, s := onRow(t, "space:INV-29")
	m.status.Spaces = append(m.status.Spaces, board.Space{Key: "team:t2", ID: "t2", Name: "Payments", Team: true})
	press(m, "C")
	typed(m, "Title")
	m.newticket.row.Ticket.Labels = []string{"Bug"}
	press(m, "alt+T", "G", "enter")
	wantIn(t, screen(m), "new ticket in Payments", "No project")
	press(m, "ctrl+enter")
	createdWith(t, s, `{"title":"Title","team":"Payments","assignee":"me"}`)
}

// The mouse: a pill picked, a text focused; in a small window
func TestNewTicketMouse(t *testing.T) {
	m, s := onRow(t, "space:INV-29")
	resize(m, 80, 24)
	press(m, "C")
	typed(m, "Title")
	click := func(at int) {
		t.Helper()
		m.View()
		for _, p := range m.newticket.spots {
			if p.at == at {
				_, cmd := m.Update(tea.MouseMsg{X: p.x + 1, Y: p.y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
				drain(m, cmd)
				return
			}
		}
		t.Fatalf("no spot %d", at)
	}
	click(atPills + 1)
	wantIn(t, screen(m), "priority on new ticket")
	press(m, "esc")
	click(atBody)
	typed(m, "Why")
	press(m, "ctrl+enter")
	createdWith(t, s, `{"title":"Title","description":"Why","team":"Invoicing","project":"p1","assignee":"me"}`)
}

// Its pills on one line, whatever they hold, however narrow the window
func TestNewTicketOneLine(t *testing.T) {
	m, _ := onRow(t, "space:INV-29")
	press(m, "C")
	tk := m.newticket.row.Ticket
	tk.Labels = []string{"Feature", "Backend", "Improvement"}
	tk.Priority, tk.Assignee, tk.Due = 1, "Somebody With A Long Name", m.now
	for _, width := range []int{80, 110, 130, 170, 220} {
		resize(m, width, 30)
		v := screen(m)
		rows, last := map[int]bool{}, 0
		for _, s := range m.newticket.spots {
			if s.at >= atPills {
				rows[s.y], last = true, s.end
			}
		}
		if len(rows) != 1 || last > width-4 {
			t.Errorf("%d wide: on %d lines, up to %d:\n%s", width, len(rows), last, v)
		}
	}
	wantIn(t, screen(m), "Feature, Backend, Improvement", "Somebody With A Long Name", "E-invoicing")
}
