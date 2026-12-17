package settings

import (
	"os"
	"path/filepath"
	"testing"
)

// The file's settings, by lib/settings.sh's names; missing: none set
func TestLoad(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if s := Load(); len(s.GitHub.Repos) != 0 {
		t.Errorf("missing: %+v", s)
	}
	file := filepath.Join(dir, "deck", "settings.json")
	if File() != file {
		t.Fatalf("%s", File())
	}
	_ = os.MkdirAll(filepath.Dir(file), 0o755)
	_ = os.WriteFile(file, []byte(`{"github": {"repos": ["o/r"], "review_teams": ["o/t"], "ignored_checks": ["x"],
	  "review_workflows": ["Bot"], "deploy": {"workflow": "d.yml", "tested": "t.yml"}},
	  "sentry": {"view": "https://acme.sentry.io/issues/views/1/"}, "linear": {"mcp": "https://m/mcp", "glyphs": {"Bug": "b"}},
	  "agents": {"projects": [{"name": "api", "short": "a"}]}}`), 0o600)
	s := Load()
	if s.GitHub.Repos[0] != "o/r" || s.GitHub.ReviewTeams[0] != "o/t" || s.GitHub.IgnoredChecks[0] != "x" ||
		s.GitHub.ReviewWorkflows[0] != "Bot" || s.GitHub.Deploy.Tested != "t.yml" || s.Sentry.View == "" ||
		s.Linear.MCP != "https://m/mcp" || s.Linear.Glyphs["Bug"] != "b" || s.Agents.Projects[0].Short != "a" {
		t.Errorf("%+v", s)
	}
}
