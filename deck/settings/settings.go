// Package settings: deck's settings, what ties it and the scripts to a
// workplace, kept out of the dotfiles in ~/.config/deck/settings.json
// (created missing, every setting unset, to fill in: see Ensure). Beside
// it, agent-setup/<repository>: scripts preparing an agent's worktree (see
// agents.Spawn). Read again at each Load: the file changes while deck runs
// (see watchSettings). Also read by the git hooks (config/git/hooks) and
// awesome (widgets/agents.lua), with jq
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Settings: the file's, by their JSON names (github.repos, say)
type Settings struct {
	GitHub struct {
		// repos: the repositories watched (owner/repo)
		Repos []string
		// review_teams: my teams, one at least to ask for a review
		// (owner/slug)
		ReviewTeams []string `json:"review_teams"`
		// ignored_checks: checks the CI leaves out: no say on merging
		IgnoredChecks []string `json:"ignored_checks"`
		// review_workflows: prefixes of the workflows a bot reviews
		// with: no CI
		ReviewWorkflows []string `json:"review_workflows"`
		// bots: reviewers that are bots, though GitHub sees users
		Bots []string
		// muted: those whose words deck ignores (logins, Linear's bot
		// say): not counted on rows, not shown in the details
		Muted []string
		// deploy.workflow: the workflow deploying the default branch;
		// deploy.tested: the one testing it (see merge-queue's deploys)
		Deploy struct{ Workflow, Tested string }
		// noise: files I don't read in a pull request, by repository
		// (owner/repo: patterns, as .gitattributes has them): last in
		// its Code tab, faded (h: hidden). Seeded once, a repository
		// first seen, from its .gitattributes linguist-generated ones
		// (see deck's noise.go): this list alone after that
		Noise map[string][]string
		// specs: what's a spec, whatever the repository (patterns, as
		// noise's; unset: DefaultSpecs): in a pull request's Code tab,
		// a line each by the code it tests, S beside it in full (see
		// deck's specs.go)
		Specs []string
	} `json:"github"`
	Sentry struct {
		// view: the issues view followed
		// (https://<org>.sentry.io/issues/views/<id>/)
		View string
		// token: the token reaching Sentry's API (the file: mine alone,
		// 600)
		Token string
	}
	Linear struct {
		// mcp: the MCP portal reaching Linear (see deck/mcp)
		MCP string `json:"mcp"`
		// pinned: projects (or teams) I focus on, by name: first in
		// deck's projects view, in this order (gp in deck)
		Pinned []string
		// mine: my areas' labels (Backend, say): a ticket of another
		// area's (one of others, none of these) faded, under the others,
		// in the projects view; others: the other areas' labels
		// (Frontend, say)
		Mine, Others []string
		// glyphs: labels' glyphs, the glyph itself ({"Bug": "󰃤"}): the
		// projects view's rows show those, not names
		Glyphs map[string]string
		// agents: Linear's agents (app users) to delegate a ticket to, by
		// name: in deck's assign picker (a)
		Agents []string
	}
	Agents struct {
		// projects: projects in order, [{name, short}]: the short name
		// shown, when any (see agent-list, deck)
		Projects []struct{ Name, Short string }
	}
}

// ShortNames: agents.projects' short names, by their projects' names
// (those with none left out)
func (s Settings) ShortNames() map[string]string {
	names := map[string]string{}
	for _, p := range s.Agents.Projects {
		if p.Name != "" && p.Short != "" {
			names[p.Name] = p.Short
		}
	}
	return names
}

// DefaultSpecs: github.specs, unset (as unset has them)
var DefaultSpecs = []string{"*_spec.rb", "**/spec/**", "*.spec.ts", "*.spec.tsx", "*.test.ts", "*.test.tsx",
	"*.spec.js", "*.spec.jsx", "*.test.js", "*.test.jsx", "**/__tests__/**", "*_test.go"}

// SpecPatterns: github.specs, else DefaultSpecs
func (s Settings) SpecPatterns() []string {
	if s.GitHub.Specs == nil {
		return DefaultSpecs
	}
	return s.GitHub.Specs
}

// unset: the file, every setting there unset (empty), as Ensure creates it
const unset = `{
  "github": {
    "repos": [],
    "review_teams": [],
    "ignored_checks": [],
    "review_workflows": [],
    "bots": [],
    "muted": [],
    "deploy": {
      "workflow": "",
      "tested": ""
    },
    "noise": {},
    "specs": ["*_spec.rb", "**/spec/**", "*.spec.ts", "*.spec.tsx", "*.test.ts", "*.test.tsx",
      "*.spec.js", "*.spec.jsx", "*.test.js", "*.test.jsx", "**/__tests__/**", "*_test.go"]
  },
  "sentry": {
    "view": "",
    "token": ""
  },
  "linear": {
    "mcp": "",
    "pinned": [],
    "mine": [],
    "others": [],
    "glyphs": {},
    "agents": []
  },
  "agents": {
    "projects": []
  }
}
`

// Ensure: the file created when missing, every setting unset, to fill
// in; mine alone (a token goes there). One there already (another
// creating it meanwhile, say): left as it is
func Ensure() error {
	file := File()
	if _, err := os.Stat(file); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(file), filepath.Base(file)+".")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(unset)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := os.Link(f.Name(), file); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return nil
}

// File: where they're kept ($XDG_CONFIG_HOME/deck/settings.json)
func File() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "deck", "settings.json")
}

// Shown: File as told ("missing <setting> in ~/.config/deck/settings.json")
func Shown() string {
	file := File()
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(file, home+"/") {
		return "~" + file[len(home):]
	}
	return file
}

// Load: the settings as the file has them now (unreadable, not JSON: none
// set)
func Load() Settings {
	var s Settings
	if data, err := os.ReadFile(File()); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	return s
}

// Set: a setting (path: its keys, as jq's .linear.pinned) given its value
// (JSON), the file written over in one go (mine alone still), the rest of
// it as it was: its keys in their order, laid out as jq lays it out
// (deck_set_setting)
func Set(path string, value json.RawMessage) error {
	return SetKeys(strings.Split(strings.TrimPrefix(path, "."), "."), value)
}

// SetKeys: Set, the setting's path its keys (one with dots: a
// repository's, owner/some.repo)
func SetKeys(keys []string, value json.RawMessage) error {
	file := File()
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if !json.Valid(value) || slices.Contains(keys, "") {
		return errors.New("not a setting and its JSON value: " + strings.Join(keys, ".") + " " + string(value))
	}
	set, err := setIn(data, keys, value)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, set, "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	tmp, err := os.CreateTemp(filepath.Dir(file), filepath.Base(file)+".*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(out.Bytes())
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// setIn: obj (JSON: an object, else null) with keys' value set, compact,
// its keys in order (a new one last)
func setIn(obj json.RawMessage, keys []string, value json.RawMessage) (json.RawMessage, error) {
	if len(keys) == 0 {
		return compact(value)
	}
	type kv struct {
		k string
		v json.RawMessage
	}
	var fields []kv
	if t := bytes.TrimSpace(obj); len(t) > 0 && string(t) != "null" {
		d := json.NewDecoder(bytes.NewReader(t))
		if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
			return nil, errors.New("not an object, where " + keys[0] + " goes")
		}
		for d.More() {
			tok, err := d.Token()
			if err != nil {
				return nil, err
			}
			var v json.RawMessage
			if err := d.Decode(&v); err != nil {
				return nil, err
			}
			fields = append(fields, kv{tok.(string), v})
		}
	}
	i := slices.IndexFunc(fields, func(f kv) bool { return f.k == keys[0] })
	if i < 0 {
		fields = append(fields, kv{k: keys[0]})
		i = len(fields) - 1
	}
	v, err := setIn(fields[i].v, keys[1:], value)
	if err != nil {
		return nil, err
	}
	fields[i].v = v
	var b bytes.Buffer
	b.WriteByte('{')
	for j, f := range fields {
		if j > 0 {
			b.WriteByte(',')
		}
		enc := json.NewEncoder(&b) // (no HTML escapes, as jq)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(f.k)
		b.Truncate(b.Len() - 1) // (its line break)
		b.WriteByte(':')
		c, err := compact(f.v)
		if err != nil {
			return nil, err
		}
		b.Write(c)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func compact(v json.RawMessage) (json.RawMessage, error) {
	var b bytes.Buffer
	err := json.Compact(&b, v)
	return b.Bytes(), err
}
