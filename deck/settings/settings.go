// Package settings: deck's settings, what ties it and the scripts to a
// workplace, kept out of the dotfiles in ~/.config/deck/settings.json (see
// scripts/lib/settings.sh, which documents each and creates the file
// missing). Read again at each Load: the file changes while deck runs
// (see watchSettings)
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

// Settings: the file's, as lib/settings.sh lists them
type Settings struct {
	GitHub struct {
		Repos           []string // owner/repo, those watched
		ReviewTeams     []string `json:"review_teams"`     // owner/slug
		IgnoredChecks   []string `json:"ignored_checks"`   // no say on merging
		ReviewWorkflows []string `json:"review_workflows"` // prefixes of a bot's review workflows
		Bots            []string // reviewers that are bots, users to GitHub
		Muted           []string // those whose words deck ignores
		Deploy          struct{ Workflow, Tested string }
	} `json:"github"`
	Sentry struct{ View, Token string }
	Linear struct {
		MCP          string `json:"mcp"`
		Pinned       []string
		Mine, Others []string
		Glyphs       map[string]string
		Agents       []string
	}
	Agents struct {
		Projects []struct{ Name, Short string }
	}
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

// Shown: File as told ("missing <setting> in ~/.config/deck/settings.json",
// as deck_settings_shown)
func Shown() string {
	file := File()
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(file, home+"/") {
		return "~" + file[len(home):]
	}
	return file
}

// Load: the settings as the file has them now (unreadable, not JSON: none
// set, as deck_settings' {})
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
	file := File()
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	keys := strings.Split(strings.TrimPrefix(path, "."), ".")
	if !json.Valid(value) || slices.Contains(keys, "") {
		return errors.New("not a setting and its JSON value: " + path + " " + string(value))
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
