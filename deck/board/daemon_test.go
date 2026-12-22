package board

import (
	"testing"

	"deck/source"
)

// An agent somewhere of mine, no work of its known: listed, in a terminal
// or not
func TestAgentListed(t *testing.T) {
	agent := func(s string) source.Record {
		return source.Record{"session": s, "state": "idle", "project": "notes", "pr": "-", "since": "-", "started": "1"}
	}
	rows := Build(Inputs{Agents: []source.Record{agent("terminal"), agent("daemon")}, AgentFiles: map[string]source.Record{
		"terminal": {"root": "/notes", "daemon": "-"}, "daemon": {"root": "/notes", "daemon": "yes"}}})
	if len(rows) != 2 {
		t.Errorf("%d rows: %+v", len(rows), rows)
	}
}
