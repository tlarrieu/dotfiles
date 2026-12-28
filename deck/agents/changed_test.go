package agents

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudeChanged(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("CLAUDE_CHANGED_DRY", "1")
	issues := filepath.Join(state, "linear", "issues")
	_ = os.MkdirAll(issues, 0o755)
	_ = os.WriteFile(filepath.Join(issues, "issues.tsv"), []byte("INV-1\n"), 0o600)
	for _, c := range []struct{ tool, input, want string }{
		{"Bash", `{"command": "git push"}`, "push"},
		{"Bash", `{"command": "git status"}`, ""},
		{"Bash", `{}`, ""},
		{"Read", `{"file_path": "/tmp/INV-2"}`, ""},
		{"mcp__portal__codemode_execute", `{"code": "codemode.linear_mcp_server_save_issue({id: 'INV-2'})"}`, "linear INV-2"},
		{"mcp__linear__save_issue", `{"id": "INV-2", "title": "Not UTF-8"}`, "linear INV-2"},
		{"mcp__claude_ai_Linear__save_comment", `{"issueId": "INV-3"}`, "linear INV-3"},
		{"mcp__portal__linear_mcp_server_save_issue", `{"id": "INV-4"}`, "linear INV-4"},
		{"mcp__linear__get_issue", `{"id": "INV-2"}`, ""},
		{"mcp__portal__codemode_execute", `{"code": "codemode.linear_mcp_server_UpdateIssue({issue: {id: 'INV-2'}})"}`, "linear INV-2"},
		{"mcp__portal__codemode_execute", `{"code": "codemode.linear_mcp_server_ListIssues({query: 'INV-2'})"}`, ""},
		{"mcp__linear__PostComment", `{"target": "INV-3"}`, "linear INV-3"},
		{"mcp__linear__RetrieveEntities", `{"id": "INV-3"}`, ""},
	} {
		var out bytes.Buffer
		ClaudeChanged(strings.NewReader(`{"session_id": "s1", "tool_name": "`+c.tool+`", "tool_input": `+c.input+`}`), &out)
		if got := strings.TrimSpace(out.String()); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.tool, c.input, got, c.want)
		}
	}
}
