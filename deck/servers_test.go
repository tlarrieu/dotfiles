package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"deck/agentd/wire"
)

// /mcp: its servers, what needs something first; one picked: what to do
// with it; done, or said at once
func TestServers(t *testing.T) {
	m, s, _ := liveModel(t)
	optionsTold(t, s)
	b, _ := json.Marshal(wire.Reply{Servers: []wire.Server{{Name: "docs", Status: "connected", Transport: "http", Tools: []string{"search", "fetch"}},
		{Name: "old", Status: "disabled"}, {Name: "crash", Status: "failed", Error: "ENOENT\nat x"}, {Name: "tracker", Status: "needs-auth", Transport: "http"}}})
	s.replies["agent_mcp"] = string(b)
	say := func(text string) {
		t.Helper()
		m.picker = nil
		press(m, "i", "/")
		m.ask.input.SetValue(text)
		m.ask.sel = -1
		press(m, "enter")
		if m.ask != nil || len(m.pending["1"]) > 0 {
			t.Fatalf("%s: sent it: %v", text, m.pending)
		}
	}
	told := s.replies["agent_options"]
	s.replies["agent_options"] = "!not yet" // (its commands not told: caught all the same)
	say("/mcp")
	s.replies["agent_options"] = told
	if m.picker == nil {
		t.Fatalf("no picker: %s", m.note)
	}
	var got []string
	for _, i := range m.picker.items {
		got = append(got, i.label+" "+i.note)
	}
	if want := "tracker to sign in to|crash ENOENT|docs 2 tools|old off"; strings.Join(got, "|") != want {
		t.Errorf("servers %q", got)
	}
	press(m, "3")
	if v := ansi.Strip(m.View()); m.picker == nil || !strings.Contains(v, "MCP server docs") || !strings.Contains(v, "Its tools") || !strings.Contains(v, "Sign out") {
		t.Fatalf("one picked:\n%s", v)
	}
	press(m, "1")
	if m.picker == nil || len(m.picker.items) != 2 || m.picker.items[0].label != "search" {
		t.Fatalf("its tools: %+v", m.picker)
	}

	say("/mcp")
	press(m, "4", "1")
	if s.last(s.called) != "agent_mcp 1 enable old" || !strings.Contains(s.last(s.told), "Turned on old") {
		t.Errorf("called %q, said %q", s.last(s.called), s.last(s.told))
	}
	say("/mcp disable docs")
	if s.last(s.called) != "agent_mcp 1 disable docs" {
		t.Errorf("said: %q", s.last(s.called))
	}
	n := len(s.called)
	say("/mcp enable all")
	if s.last(s.called) != "agent_mcp 1 enable old" || !strings.Contains(s.last(s.told), "Turned on 1 server") || len(s.called) < n+2 {
		t.Errorf("all: %q, said %q", s.called[n:], s.last(s.told))
	}
	say("/mcp eat docs")
	if !strings.Contains(m.note, "/mcp alone, or") {
		t.Errorf("said %q", m.note)
	}
	s.replies["agent_mcp"] = "!Server not found: x"
	say("/mcp reconnect x")
	if len(s.failed) == 0 || !strings.Contains(s.last(s.failed), "Server not found: x") {
		t.Errorf("refused: %q", s.last(s.failed))
	}
}

// Signed in to: its page opened, asked till it's connected
func TestServerSignIn(t *testing.T) {
	m, s, _ := liveModel(t)
	s.replies["agent_mcp"] = `{"url":"https://tracker.example/authorize"}`
	msg, ok := m.signInMCP("1", "tracker")().(mcpSignedMsg)
	if !ok || s.last(s.ran) != "browser-kiosk https://tracker.example/authorize" {
		t.Fatalf("opened %q", s.ran)
	}
	if m.gotSigned(msg) == nil {
		t.Error("not looked at")
	}
	msg.server = &wire.Server{Name: "tracker", Status: "needs-auth"}
	if m.gotSigned(msg) == nil {
		t.Error("not signed in to yet: given up")
	}
	msg.server = &wire.Server{Name: "tracker", Status: "connected", Tools: []string{"a"}}
	if m.gotSigned(msg) != nil || !strings.Contains(s.last(s.told), "Signed in to tracker: 1 tool") {
		t.Errorf("said %q", s.last(s.told))
	}
	msg.server, msg.since = nil, time.Now().Add(-time.Hour)
	if m.gotSigned(msg) != nil || len(s.failed) == 0 {
		t.Error("for ever")
	}
	s.replies["agent_mcp"] = `{"url":"file:///etc/passwd"}`
	if d, ok := m.signInMCP("1", "tracker")().(doneMsg); !ok || !d.failed {
		t.Error("opened anything")
	}
}
