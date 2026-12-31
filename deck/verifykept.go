package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	codecheck "deck/check"
	"deck/files"
	"deck/source"
	"deck/work"
)

// A file each verify, for deck started again to go on from. Several deck may
// show one: it's pushed by the one that removes its file.

type keptVerify struct {
	Key, Sync, Dir, Name string
	Began                time.Time
	State                verifyState
	Why                  string
	File                 string
	Base, Purpose        string
	Sent                 bool
}

// verifyKeptFor: as long as its report
const verifyKeptFor = 30 * 24 * time.Hour

// verifyDir: "": none kept, as in tests
var verifyDir string

func verifyKeptDir() string { return filepath.Join(source.StateHome(), "deck", "verifies") }

// keepVerify: v kept from now on
func (m *model) keepVerify(v *verify) {
	if verifyDir == "" {
		return
	}
	err := os.MkdirAll(verifyDir, 0o700)
	if err == nil {
		v.path = filepath.Join(verifyDir, strconv.FormatInt(v.began.UnixNano(), 10)+".json")
		err = v.write()
	}
	if err != nil {
		v.path = ""
		m.failed("Verified until deck quits: %v", err)
	}
}

func (v *verify) write() error {
	data, err := json.Marshal(keptVerify{v.key, v.sync, v.dir, v.name, v.began, v.state, v.why, v.file, v.base, v.purpose, v.sent})
	if err != nil {
		return err
	}
	return files.Write(v.path, data, 0o600)
}

// save: what it has become, unless another deck is done with it
func (v *verify) save() {
	if v.path != "" && !v.gone() {
		_ = v.write()
	}
}

func (v *verify) gone() bool {
	if v.path == "" {
		return false
	}
	_, err := os.Stat(v.path)
	return errors.Is(err, fs.ErrNotExist)
}

// forget: false: another deck did first
func (v *verify) forget() bool {
	if v == nil || v.path == "" {
		return true
	}
	err := os.Remove(v.path)
	v.path = ""
	return !errors.Is(err, fs.ErrNotExist)
}

// pushVerified: v over, its push. false: not to be, told
func (m *model) pushVerified(v *verify, did string) (tea.Cmd, bool) {
	push := v.push
	if push == nil {
		for _, r := range m.everyRow() {
			if r.Key == v.key {
				push = func() tea.Cmd { return m.agentPR(r, "push") }
				break
			}
		}
	}
	if push == nil {
		m.holdPush(v, verifyFailed, "its pull request isn't listed anymore")
		m.failed("%s: not pushed: %s", v.name, v.why)
		return nil, false
	}
	m.unhold(v)
	delete(m.verifies, v.key)
	if !v.forget() {
		m.say("%s: pushed or let go of in another deck", v.name)
		return nil, false
	}
	if did != "" {
		v.log(did)
	}
	return push(), true
}

// loadVerifies: those of before deck was started, once its rows are there
func (m *model) loadVerifies() {
	paths, _ := filepath.Glob(filepath.Join(verifyDir, "*.json")) // by when they began
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var k keptVerify
		v := &verify{path: path, resumed: true}
		if json.Unmarshal(data, &k) != nil {
			v.forget()
			continue
		}
		v.key, v.sync, v.dir, v.name, v.began, v.state, v.why = k.Key, k.Sync, k.Dir, k.Name, k.Began, k.State, k.Why
		v.file, v.base, v.purpose, v.sent = k.File, k.Base, k.Purpose, k.Sent
		if v.file != "" {
			v.report, err = codecheck.Read(v.file)
		}
		if err != nil || m.overFor(v.key) || time.Since(v.began) > verifyKeptFor { // its report gone, its pull request over
			v.forget()
			continue
		}
		if m.verifies == nil {
			m.verifies = map[string]*verify{}
		}
		if was := m.verifies[v.key]; was != nil {
			m.unhold(was)
			was.forget()
		}
		m.verifies[v.key] = v
		if v.state != verifying && v.state != verifyTold && !v.sent {
			m.needMe(v)
		}
	}
}

func (m *model) overFor(key string) bool {
	for _, r := range m.rows {
		if r.Key == key {
			return stateOf(r).Over
		}
	}
	return false
}

// resumeVerifies: those that ran as deck was closed, followed again
func (m *model) resumeVerifies() tea.Cmd {
	var all []tea.Cmd
	for _, v := range m.verifies {
		switch {
		case v.state != verifying:
		case v.file == "":
			all = append(all, m.startVerify(v))
		default:
			all = append(all, m.readVerify(v, 0))
		}
	}
	return tea.Batch(all...)
}

func checkTree(dir string) (string, error) {
	ctx, done := context.WithTimeout(context.Background(), time.Minute)
	defer done()
	return work.Tree(ctx, dir)
}
