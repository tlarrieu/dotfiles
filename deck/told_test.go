package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"deck/board"
)

// What's asked for gives a notification and nothing in the bottom line; why
// a key did nothing stays there, with no notification.
func TestTold(t *testing.T) {
	m, s := demoModel(t)
	m.Update(doneMsg{note: "#1: approved"})
	m.Update(doneMsg{note: "#1: not\x1b[31m approved", failed: true})
	m.Update(noteMsg{"Pins: not saved", true})
	m.Update(doneMsg{})
	if len(s.told) != 1 || s.told[0] != "#1: approved" || len(s.failed) != 2 || strings.Contains(s.failed[0], "\x1b") || m.note != "" {
		t.Errorf("told %q, failed %q, said %q", s.told, s.failed, m.note)
	}
	m.Update(doneMsg{note: "nothing to acknowledge", nothing: true})
	if m.note != "nothing to acknowledge" || len(s.told) != 1 {
		t.Errorf("said %q, told %q", m.note, s.told)
	}
	m.Update(noteMsg{"Yanked it", false})
	if m.note != "Yanked it" || len(s.told) != 1 {
		t.Errorf("said %q, told %q", m.note, s.told)
	}
	m.Update(toldNote{true, "not shown"})
	if m.note != "not shown" || !m.noteFailed || len(s.failed) != 2 {
		t.Errorf("said %q, failed %q", m.note, s.failed)
	}
}

// With no notifications (the demo), what's told goes to the bottom line.
func TestToldNowhere(t *testing.T) {
	m := newModel(nil, board.Status{}, "")
	if m.told("Saved"); m.note != "Saved" || m.noteFailed {
		t.Errorf("said %q", m.note)
	}
	if m.failed("Not saved"); m.note != "Not saved" || !m.noteFailed {
		t.Errorf("said %q", m.note)
	}
}

// Each notification replaces the last, in order. One not shown is handed
// back, and the next replaces the last one shown.
func TestNotifier(t *testing.T) {
	sent, missed := make(chan string, 4), make(chan toldNote, 4)
	notify := notifier(func(id string, failed bool, text string) (string, error) {
		sent <- id + ">" + text
		if failed {
			return "", errors.New("no notify-send")
		}
		return text, nil
	}, func(n toldNote) { missed <- n })
	notify(false, "a")
	notify(true, "b")
	notify(false, "c")
	for _, want := range []string{">a", "a>b", "a>c"} {
		select {
		case got := <-sent:
			if got != want {
				t.Errorf("sent %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%q not sent", want)
		}
	}
	if n := <-missed; n != (toldNote{true, "b"}) {
		t.Errorf("missed %+v", n)
	}
}
