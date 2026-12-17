// Package agents: deck's helpers about the agents (those of
// scripts/lib/agents.sh it calls, their names in each comment): their
// terminals (kitty's remote control), their states (agent-list's), the
// prompts told, the spawns under way. The harness adapters' parts they
// need: Claude's here (claude.go), another's through its shell adapter
// (lib/harness/<name>.sh, harness_do)
package agents

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"deck/source"
)

// Harness: the harness of agents told no other (the one spawning them):
// $AGENT_HARNESS, else claude (default_harness)
func Harness() string { return cmp.Or(os.Getenv("AGENT_HARNESS"), "claude") }

// shell: a harness's part, through its shell adapter (harness_do); fails
// when it has none
func shell(harness, what string, args ...string) (string, error) {
	return source.Shell("harness_do", append([]string{harness, what}, args...)...)
}

// HarnessDo: harness's what (see the contract in lib/agents.sh): Claude's
// skills here, the rest through its shell adapter: harness_do
func HarnessDo(harness, what string, args ...string) (string, error) {
	if harness == "claude" && what == "skills" {
		dir := ""
		if len(args) > 0 {
			dir = args[0]
		}
		return strings.Join(claudeSkills(dir), "\n"), nil
	}
	return shell(harness, what, args...)
}

// alive: whether pid is a live session of harness's
func alive(pid, harness string) bool {
	if harness == "claude" {
		return claudeAlive(pid)
	}
	_, err := shell(harness, "alive", pid)
	return err == nil
}

// terminal: agent session's terminal: its kitty socket and window (a
// background one's: the first terminal showing it, see terminals in the
// contract): agent_terminal
func terminal(session string) (socket, id string, err error) {
	a := source.ReadAgent(session)
	if a.Get("window") == "-" {
		var shown string
		if a.Get("harness") == "claude" {
			if t := claudeTerminals(session, a.Get("transcript")); len(t) > 0 {
				shown = t[0]
			}
		} else {
			shown, _ = shell(a.Get("harness"), "terminals", session, a.Get("transcript"))
			shown, _, _ = strings.Cut(shown, "\n")
		}
		if f := strings.Fields(shown); len(f) >= 3 {
			socket, id = f[1], f[2]
		}
	} else {
		socket, id = a.Get("listen_on"), a.Get("kitty_window")
	}
	if socket == "" || socket == "-" || id == "" || id == "-" {
		return "", "", errors.New("its terminal unknown")
	}
	return socket, id, nil
}

// kitty: kitty's remote control, on socket (stdin: what it reads)
func kitty(socket, stdin string, args ...string) error {
	cmd := exec.Command("kitty", append([]string{"@", "--to", socket}, args...)...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	return cmd.Run()
}

// Paste: text pasted in agent session's terminal, bracketed (its lines
// don't each submit it), nothing pressed after. Bracketed here, not by
// kitty (--bracketed-paste brackets each 2048 bytes --stdin reads: pastes
// apart); its escapes dropped (one could end the paste): agent_paste
func Paste(session, text string) error {
	socket, id, err := terminal(session)
	if err != nil || text == "" {
		return err
	}
	return kitty(socket, "\x1b[200~"+strings.ReplaceAll(text, "\x1b", "")+"\x1b[201~", "send-text", "--match", "id:"+id, "--stdin")
}

// Type: text typed in agent session's terminal, as keys, not pasted (a
// shell command's !: a paste wouldn't turn its mode on): agent_type
func Type(session, text string) error {
	socket, id, err := terminal(session)
	if err != nil {
		return err
	}
	if err := kitty(socket, text, "send-text", "--match", "id:"+id, "--stdin"); err != nil {
		return err
	}
	time.Sleep(200 * time.Millisecond)
	return nil
}

// imageTypes: the images an agent takes, by their extension
var imageTypes = map[string]string{"png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "webp": "image/webp", "gif": "image/gif"}

// PasteImage: agent session given image file, as pasting one does: put in
// the clipboard, then ctrl+v sent to its terminal (its harness reading the
// clipboard). The clipboard then holds it: agent_paste_image
func PasteImage(session, file string) error {
	socket, id, err := terminal(session)
	if err != nil {
		return err
	}
	ext := file[strings.LastIndex(file, ".")+1:]
	mime, ok := imageTypes[ext]
	if !ok {
		return errors.New("not an image: " + file)
	}
	// (xclip stays, serving the clipboard: none of our output to hold)
	clip := exec.Command("xclip", "-selection", "clipboard", "-t", mime, "-i", file)
	if err := clip.Run(); err != nil {
		return err
	}
	time.Sleep(200 * time.Millisecond)
	return kitty(socket, "", "send-key", "--match", "id:"+id, "ctrl+v")
}

// Send: agent session given prompt, as if typed in its terminal: pasted,
// then Enter once the paste is in: agent_send
func Send(session, prompt string) error {
	socket, id, err := terminal(session)
	if err != nil {
		return err
	}
	if err := Paste(session, prompt); err != nil {
		return err
	}
	time.Sleep(500 * time.Millisecond)
	return kitty(socket, "", "send-text", "--match", "id:"+id, `\r`)
}

// Stop: agent session stopped: SIGTERM to its harness (its window then
// goes as on any exit). Fails when it's gone already: agent_stop
func Stop(session string) error {
	a := source.ReadAgent(session)
	if !alive(a.Get("pid"), a.Get("harness")) {
		return errors.New("gone")
	}
	pid, _ := strconv.Atoi(a.Get("pid"))
	return syscall.Kill(pid, syscall.SIGTERM)
}

// wants: how much an agent in each state wants me (agent_wants)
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
// see pr_spawning, under 15 minutes old): pr_spawning_now
func SpawningNow(pr string) bool {
	info, err := os.Stat(filepath.Join(source.AgentsDir(), ".spawning."+strings.Replace(pr, "/", ":", 1)))
	return err == nil && time.Since(info.ModTime()) < 15*time.Minute
}
