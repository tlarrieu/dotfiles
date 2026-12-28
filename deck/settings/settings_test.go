package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The file's settings, by their JSON names; missing: none set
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

// Set: the value set, the rest as it was (its order, jq's layout)
func TestSet(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	_ = os.MkdirAll(dir+"/deck", 0o755)
	was := "{\n  \"github\": {\n    \"repos\": [],\n    \"bots\": [\n      \"robot\"\n    ]\n  },\n  \"linear\": {\n    \"mcp\": \"https://x\",\n    \"glyphs\": {\n      \"Bug\": \"<&>\"\n    },\n    \"pinned\": [\n      \"A\"\n    ],\n    \"agents\": []\n  }\n}\n"
	_ = os.WriteFile(File(), []byte(was), 0o600)
	if err := Set(".linear.pinned", json.RawMessage(`["Billing", "Café"]`)); err != nil {
		t.Fatal(err)
	}
	if err := Set(".agents.projects", json.RawMessage(`[]`)); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(File())
	want := strings.Replace(was, "\"pinned\": [\n      \"A\"\n    ]", "\"pinned\": [\n      \"Billing\",\n      \"Café\"\n    ]", 1)
	want = strings.TrimSuffix(want, "}\n") + ",\n  \"agents\": {\n    \"projects\": []\n  }\n}\n"
	want = strings.Replace(want, "  }\n,\n", "  },\n", 1)
	if string(got) != want {
		t.Errorf("%s\nwant\n%s", got, want)
	}
	if info, _ := os.Stat(File()); info.Mode().Perm() != 0o600 {
		t.Errorf("%v", info.Mode())
	}
	if Set(".linear.pinned", json.RawMessage(`[`)) == nil || Set("..x", json.RawMessage(`1`)) == nil {
		t.Error("taken")
	}
}

// Ensure: missing, the file created, every setting unset, mine alone;
// there, left as it is
func TestEnsure(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := Ensure(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(File())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", info, err)
	}
	data, _ := os.ReadFile(File())
	var v map[string]map[string]any
	if json.Unmarshal(data, &v) != nil || len(v) != 4 || len(v["github"]) != 10 || len(v["linear"]) != 8 {
		t.Errorf("created:\n%s", data)
	}
	_ = os.WriteFile(File(), []byte(`{"github": {"repos": ["o/r"]}}`), 0o600)
	if err := Ensure(); err != nil || Load().GitHub.Repos[0] != "o/r" {
		t.Errorf("there: %v %v", err, Load())
	}
	if files, _ := filepath.Glob(filepath.Join(filepath.Dir(File()), "*")); len(files) != 1 {
		t.Errorf("left behind: %q", files)
	}
}

// The specs' patterns: the conventions, unset (as the file's created);
// set, those (none too)
func TestSpecPatterns(t *testing.T) {
	var s Settings
	if !slices.Equal(s.SpecPatterns(), DefaultSpecs) {
		t.Errorf("unset: %q", s.SpecPatterns())
	}
	var v struct{ GitHub struct{ Specs []string } }
	if json.Unmarshal([]byte(unset), &v) != nil || !slices.Equal(v.GitHub.Specs, DefaultSpecs) {
		t.Errorf("the file's: %q", v.GitHub.Specs)
	}
	s.GitHub.Specs = []string{}
	if len(s.SpecPatterns()) != 0 {
		t.Errorf("none: %q", s.SpecPatterns())
	}
}

func TestOnDuty(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	var s Settings
	s.Linear.Duty = []string{"Support"}
	for until, on := range map[string]bool{"": false, Forever: true, "oops": false,
		"2026-12-28T10:00:00Z": false, "2026-12-28T10:00:01Z": true, "2026-12-28T10:30:00+01:00": false} {
		s.Linear.DutyUntil = until
		if d := s.OnDuty(now); d.On() != on || on && d.Until.IsZero() != (until == Forever) {
			t.Errorf("%q: %+v", until, d)
		}
	}
	s.Linear.Duty, s.Linear.DutyUntil = nil, Forever
	if s.OnDuty(now).On() {
		t.Error("on duty for nothing")
	}
}
