package agents

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"deck/agentd/wire"
	"deck/source"
)

// Harness: the harness of agents told no other (the one spawning them):
// $AGENT_HARNESS, else claude
func Harness() string { return cmp.Or(os.Getenv("AGENT_HARNESS"), "claude") }

// HarnessDo: harness's what (see the contract in the package's doc),
// failing when it has none, or it failed
func HarnessDo(harness, what string, args ...string) (string, error) {
	out, ok := do(harness, what, args...)
	if !ok {
		return out, errors.New(harness + "_" + what + " failed")
	}
	return out, nil
}

// Title: agent session's title, its first line (see title in the
// contract): "" when its harness tells none
func Title(session string) string {
	a, _ := readFile(file(session))
	title, _ := do(a["harness"], "title", a["transcript"])
	first, _, _ := strings.Cut(title, "\n")
	return first
}

// alive: whether pid is a live session of harness's
func alive(pid, harness string) bool { return aliveAs(pid, harness) }

// Runs: whether pid is a process of harness h's, running
func Runs(pid, h string) bool { return alive(pid, h) }

// InDaemon: whether deck's daemon runs agent session (see deck/agentd):
// all it's told goes through the daemon
func InDaemon(session string) bool { return source.ReadAgent(session).Get("daemon") == "yes" }

// InTerminal: whether agent session was started by hand, past the daemon:
// followed (its hooks, its transcript), told nothing until it's taken over
// (see deck agentd adopt)
func InTerminal(session string) bool {
	a, ok := readFile(file(session))
	return ok && a["daemon"] != "yes"
}

// imageTypes: the images an agent takes, by their extension
var imageTypes = map[string]string{"png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "webp": "image/webp", "gif": "image/gif"}

// ImageType: an image file's type, those an agent takes ("": not one)
func ImageType(file string) string { return imageTypes[file[strings.LastIndex(file, ".")+1:]] }

// Send: agent session told prompt, by deck's daemon
func Send(session, prompt string) error {
	if InTerminal(session) {
		return errors.New("it's in a terminal (T in deck takes it over)")
	}
	return wire.Do(wire.Request{Do: "prompt", Agent: session, Prompt: prompt})
}

// Alive: whether agent session runs, wherever it does
func Alive(session string) bool {
	a, ok := readFile(file(session))
	return ok && alive(a["pid"], a["harness"])
}

// Stop: agent session stopped: SIGTERM to its harness. Fails when it's gone already: agent_stop
func Stop(session string) error {
	a := source.ReadAgent(session)
	if !alive(a.Get("pid"), a.Get("harness")) {
		return errors.New("gone")
	}
	if a.Get("daemon") == "yes" {
		return wire.Do(wire.Request{Do: "stop", Agent: session})
	}
	pid, _ := strconv.Atoi(a.Get("pid"))
	return syscall.Kill(pid, syscall.SIGTERM)
}

// wants: how much an agent in each state wants me
var wants = map[string]int{"attention": 4, "done": 3, "running": 2, "monitoring": 2, "idle": 1}

// listed: the agents as agent-list tells them
func listed() ([]source.Record, error) {
	out, code := source.Run("agent-list")
	if code != 0 {
		return nil, fmt.Errorf("agent-list failed (exit %d)", code)
	}
	return source.Parse(out), nil
}

// PRAgent: the session of the agent working on pull request pr
// (<owner/repo>#<number>), the one wanting me the most of several; "":
// none: pr_agent
func PRAgent(pr string) (string, error) {
	all, err := listed()
	if err != nil {
		return "", err
	}
	best, rank := "", 0
	for _, a := range all {
		if a.Get("pr") == pr && wants[a.Get("state")] > rank {
			best, rank = a.Get("session"), wants[a.Get("state")]
		}
	}
	return best, nil
}

// Free: whether agent session can take a prompt: its turn over (done,
// idle, monitoring). Else what it's at, in words (also as the error):
// agent_free
func Free(session string) (string, error) {
	all, err := listed()
	if err != nil {
		return "", err
	}
	state := ""
	for _, a := range all {
		if a.Get("session") == session {
			state = a.Get("state")
			break
		}
	}
	busy := "gone"
	switch state {
	case "done", "idle", "monitoring":
		return "", nil
	case "running":
		busy = "still working"
	case "attention":
		busy = "waiting on you"
	}
	return busy, errors.New(busy)
}

// PromptTold: a prompt a script sends an agent recorded as what it stands
// for (label): deck tells it so (see source.TaskPrompts), by its key (see
// source.PromptKey); the latest 500 kept: agent_prompt_told
func PromptTold(text, label string) error {
	if err := os.MkdirAll(source.AgentsDir(), 0o755); err != nil {
		return err
	}
	told := filepath.Join(source.AgentsDir(), ".prompts")
	f, err := os.OpenFile(told, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(source.PromptKey(text) + "\t" + label + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	data, _ := os.ReadFile(told)
	if lines := bytes.SplitAfter(bytes.TrimSuffix(data, []byte("\n")), []byte("\n")); len(lines) > 600 {
		kept := append(bytes.Join(lines[len(lines)-500:], nil), '\n')
		if err := os.WriteFile(told+".new", kept, 0o644); err != nil {
			return err
		}
		return os.Rename(told+".new", told)
	}
	return nil
}

// SpawningNow: whether pull request pr's spawn is under way (its mark,
// see spawningMark, under 15 minutes old)
func SpawningNow(pr string) bool {
	info, err := os.Stat(filepath.Join(source.AgentsDir(), ".spawning."+strings.Replace(pr, "/", ":", 1)))
	return err == nil && time.Since(info.ModTime()) < 15*time.Minute
}
