package main

import (
	"slices"
	"strings"
	"testing"

	"deck/board"
	"deck/glyphs"
)

const ticketStates = "s1\tBacklog\tbacklog\ns2\tTodo\tunstarted\n"

// Delete, the last of s on a ticket: nothing till confirmed, then out of the
// list at once; refused: back as it was, and why told
func TestDeleteTicket(t *testing.T) {
	for _, fails := range []bool{false, true} {
		m, s := demoModel(t)
		alicesTicket(t, m)
		s.replies["linear_states"] = ticketStates
		press(m, "s")
		wantIn(t, screen(m), glyphs.Delete+" Delete")
		press(m, "G", "enter", "n")
		if m.confirm != nil || s.times("linear_delete") != 0 {
			t.Fatal("deleted unconfirmed")
		}
		if fails {
			s.replies["linear_delete"] = "!the MCP portal has no tool to delete tickets"
		}
		press(m, "s", "down", "enter")
		wantIn(t, screen(m), "INV-33", "Delete it", "30 days", "zt")
		press(m, "y")
		if s.lastOf("linear_delete") != "linear_delete INV-33" {
			t.Errorf("ran %q", s.lastOf("linear_delete"))
		}
		r := m.rows[slices.IndexFunc(m.rows, func(r *board.Row) bool { return r.Key == "space:INV-33" })]
		if r.Ticket.Trashed() == fails {
			t.Errorf("fails %v: %+v", fails, r.Ticket)
		}
		if fails {
			if !m.shows(r) || r.Ticket.Type != "unstarted" {
				t.Errorf("refused, not as it was: %+v", r.Ticket)
			}
			wantIn(t, s.last(s.failed), "INV-33: not deleted: the MCP portal has no tool")
		} else if s.last(s.reran) != "linear-projects --ticket INV-33 linear-issues" {
			t.Errorf("reran %q", s.reran)
		}
	}
}

// Linear's trash: in the projects' view alone, by zt and not za; restored from
// there with s, to the state it had; nothing else done on it
func TestTrash(t *testing.T) {
	m, s := demoModel(t)
	s.replies["linear_states"] = ticketStates
	for _, r := range m.rows {
		if r.Ticket != nil && (r.Key == "space:INV-33" || r.Ticket.ID == "INV-31") {
			retype(r, "trashed")
		}
	}
	m.refilter()
	if m.visibleAt("linear:INV-31") >= 0 {
		t.Error("in the stages' view")
	}
	press(m, "g", "b")
	for _, done := range []bool{false, true} {
		if press(m, "z", "a"); m.visibleAt("space:INV-33") >= 0 {
			t.Errorf("unasked, za %v", done)
		}
	}
	press(m, "g", "b", "z", "t") // from the stages' view: there
	if m.mode != projectsMode || m.visibleAt("space:INV-33") < 0 || m.visibleAt("space:INV-26") >= 0 {
		t.Fatalf("zt: in view %v, %d", m.mode, m.visibleAt("space:INV-33"))
	}
	pickKey(t, m, "space:INV-33")
	wantIn(t, screen(m), glyphs.Delete)
	if press(m, "p"); m.picker != nil || !strings.Contains(m.note, "INV-33: deleted, s restores it") {
		t.Errorf("its priority: %q", m.note)
	}
	m.note = ""
	if press(m, "f"); len(s.ran) > 0 || s.times("agent_prompt_told") > 0 || !strings.Contains(m.note, "deleted") {
		t.Errorf("an agent on it: %q %q", s.ran, m.note)
	}
	press(m, "s")
	wantIn(t, screen(m), "Deleted  now", gTicketTodo+" Restore")
	press(m, "enter")
	if s.lastOf("linear_restore") != "linear_restore INV-33" || s.last(s.reran) != "linear-projects --ticket INV-33 linear-issues" {
		t.Errorf("ran %q, reran %q", s.lastOf("linear_restore"), s.reran)
	}
	if r := m.selected(); r.Ticket.ID != "INV-33" || r.Ticket.Type != "unstarted" {
		t.Errorf("restored: %+v", r.Ticket)
	}
	if press(m, "z", "t"); m.showTrash {
		t.Error("zt again: shown still")
	}
}

// None deleted: said so
func TestTrashEmpty(t *testing.T) {
	m, _ := demoModel(t)
	if press(m, "z", "t"); m.mode != projectsMode || !strings.Contains(m.note, "Nothing in Linear's trash") {
		t.Errorf("%q", m.note)
	}
}
