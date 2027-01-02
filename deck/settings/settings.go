// Package settings: deck's settings, the workplace's, kept in
// ~/.config/deck/settings.json (outside the dotfiles). Read again at each
// Load: the file changes while deck runs. agent-setup/<repository> beside
// it: scripts preparing an agent's worktree. The git hooks and awesome
// (widgets/agents.lua) read it too, with jq.
package settings

import (
	"bytes"
	"deck/files"
	"deck/jq"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Settings: the file's, by their JSON names (github.repos, say)
type Settings struct {
	GitHub struct {
		// repositories watched, owner/repo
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
		// muted: those whose words need nothing of me: a dimmed line each in
		// the Activity tab, not counted (logins, Linear's bot say)
		Muted []string
		// deploy.workflow: the workflow deploying the default branch;
		// deploy.tested: the one testing it
		// deploy.job, deploy.step: its job and that one's step to have
		// succeeded for a run to have deployed, by name (unset: any run that
		// succeeded has)
		Deploy Deploy
		// flags: where a repository declares its feature flags
		// (owner/repo: {file, flag}): those a pull request of mine adds go
		// to its ticket's note, to enable once deployed. flag: a regexp, its
		// first group the name, its second, if any, the description
		Flags map[string]FlagsIn
		// noise: files I don't read, by repository (owner/repo: patterns, as
		// .gitattributes has them): last in the Code tab, faded (h: hidden).
		// Seeded once, from the linguist-generated ones of a repository first
		// seen; this list alone after
		Noise map[string][]string
		// specs: what's a spec, whatever the repository (patterns, as
		// noise's; unset: DefaultSpecs)
		Specs []string
	} `json:"github"`
	Sentry struct {
		// view: the issues view followed
		// (https://<org>.sentry.io/issues/views/<id>/)
		View string
		// token: Sentry's API token (the file: mine alone, 600)
		Token string
	}
	Linear struct {
		// mcp: the MCP portal reaching Linear; without one, Linear's own
		// server: https://mcp.linear.app/mcp (needs node)
		MCP string `json:"mcp"`
		// pinned: projects (or teams) I focus on, by name: first in
		// deck's projects view, in this order (gp in deck)
		Pinned []string
		// duty: projects (or teams), by name, I'm on duty for at times (gD in
		// deck): then their open tickets go to the inbox, whoever's, new ones
		// notified, and they come before the pinned ones
		Duty []string
		// duty_until: on duty until then (RFC 3339), or "forever"; "": off
		// duty (gd in deck)
		DutyUntil string `json:"duty_until"`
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
		// projects: projects in order, [{name, short, path}]: the short name
		// shown, when any; path: its checkout (~/…), for ctrl+b to list it
		Projects []struct{ Name, Short, Path string }
	}
	// checks: by repository (owner/repo), what deck agentd check's agents may
	// run besides reading the code
	Checks map[string]Checks
}

// Checks: allow: commands, by how they start (a query on a copy of
// production's data, say); about: told to the agents, how to use them
type Checks struct {
	Allow []string
	About string
}

type FlagsIn struct{ File, Flag string }

type Deploy struct{ Workflow, Tested, Job, Step string }

func (s Settings) ShortNames() map[string]string {
	names := map[string]string{}
	for _, p := range s.Agents.Projects {
		if p.Name != "" && p.Short != "" {
			names[p.Name] = p.Short
		}
	}
	return names
}

// Forever: linear.duty_until's, no end
const Forever = "forever"

// Duty: Projects: those I'm on duty for now, none off duty. Until: zero: no
// end
type Duty struct {
	Projects []string
	Until    time.Time
}

func (d Duty) On() bool { return len(d.Projects) > 0 }

// Has: a ticket's, by its project, else (in none) its team
func (d Duty) Has(project, team string) bool {
	name := project
	if name == "" || name == "-" {
		name = team
	}
	return slices.ContainsFunc(d.Projects, func(p string) bool { return strings.EqualFold(p, name) })
}

// OnDuty: an end that doesn't read: off
func (s Settings) OnDuty(now time.Time) Duty {
	d := Duty{Projects: s.Linear.Duty}
	if s.Linear.DutyUntil == Forever {
		return d
	}
	until, err := time.Parse(time.RFC3339, s.Linear.DutyUntil)
	if err != nil || !now.Before(until) {
		return Duty{}
	}
	d.Until = until.Local()
	return d
}

var DefaultSpecs = []string{"*_spec.rb", "**/spec/**", "*.spec.ts", "*.spec.tsx", "*.test.ts", "*.test.tsx",
	"*.spec.js", "*.spec.jsx", "*.test.js", "*.test.jsx", "**/__tests__/**", "*_test.go"}

func (s Settings) SpecPatterns() []string {
	if s.GitHub.Specs == nil {
		return DefaultSpecs
	}
	return s.GitHub.Specs
}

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
      "tested": "",
      "job": "",
      "step": ""
    },
    "flags": {},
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
    "duty": [],
    "duty_until": "",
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

// Ensure: the file created when missing, mine alone (a token goes there).
// One created meanwhile by another is left as it is.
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

func File() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "deck", "settings.json")
}

func Shown() string {
	file := File()
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(file, home+"/") {
		return "~" + file[len(home):]
	}
	return file
}

func Load() Settings {
	var s Settings
	if data, err := os.ReadFile(File()); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	return s
}

// Set: path: its keys, as jq's, .linear.pinned.
func Set(path string, value json.RawMessage) error {
	return SetKeys(strings.Split(strings.TrimPrefix(path, "."), "."), value)
}

// SetKeys: for a key with dots (a repository's, owner/some.repo)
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
	return files.Write(file, out.Bytes(), 0o600)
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
		b.WriteString(jq.Lit(f.k) + ":")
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
