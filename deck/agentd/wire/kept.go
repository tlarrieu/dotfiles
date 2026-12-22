package wire

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Kept: what the daemon keeps of an agent of its, to resume it once it's
// back (it crashed, or was stopped): in the runtime directory (its
// environment may hold secrets: never on a disk), gone as I log out
type Kept struct {
	ID, Harness, Dir string
	Session          string // (the one to resume: not its ID, after a /clear)
	Env, Own, Args   []string
	Context, Row     string
	Model, Mode      string
	Effort           string // those it was on ("": as Args says)
	Titled           bool   // its session has a title, or won't
	State            string // as it was; Busy: with something running behind it
	Busy             bool
	Adopted          bool // from a terminal, being resumed here (its turn cut short by that, not a restart)
	Started          int64
	PID              int
}

func keptDir() string { return filepath.Join(filepath.Dir(Socket()), "agents") }

func keptFile(id string) string { return filepath.Join(keptDir(), filepath.Base(id)+".json") }

// Keep: k kept
func (k Kept) Keep() error {
	if err := os.MkdirAll(keptDir(), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(k)
	if err != nil {
		return err
	}
	file := keptFile(k.ID)
	if err := os.WriteFile(file+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(file+".tmp", file)
}

// Forget: agent id over: resumed no more
func Forget(id string) { _ = os.Remove(keptFile(id)) }

// AllKept: every agent kept
func AllKept() []Kept {
	files, _ := filepath.Glob(filepath.Join(keptDir(), "*.json"))
	var out []Kept
	for _, f := range files {
		var k Kept
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &k) == nil && k.ID == strings.TrimSuffix(filepath.Base(f), ".json") {
			out = append(out, k)
		}
	}
	return out
}
