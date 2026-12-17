package agents

import (
	"bytes"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"deck/source"
)

// Jump: agent-jump, an agent's terminal focused: its awesome client, then
// its kitty tab (a background session: a terminal showing it, else a new
// one attached to it). No session: the agent wanting me the most (the
// first one needing attention, else the first done one, else the one I
// last focused, else the newest one). Fails, saying so, without such an
// agent
//
// Its usage: deck help agent-jump (help/text/agent-jump.txt)
func Jump(target string) int {
	fail := func(why string) int {
		notifyAgents(why)
		return 1
	}
	if target == "" {
		target = pick()
	}
	if target == "" {
		return fail("No agent to jump to (spawn one with 'ai' in rofi-search)")
	}
	a, ok := readFile(file(target))
	if !ok {
		return fail("This agent is gone")
	}
	h, window := a["harness"], a["window"]
	// A background session: a terminal showing it, else a new one
	// attaching to it, in the agents' kitty
	if window == "-" && background(h, a["pid"]) {
		shownFocused := func() bool {
			shown, _ := do(h, "terminals", target, a["transcript"])
			for _, l := range strings.Split(shown, "\n") {
				f := strings.Fields(l)
				if len(f) < 3 || !focus(f[0]) {
					continue
				}
				if f[1] != "-" && f[2] != "-" {
					kittyFocus(f[1], f[2])
				}
				return true
			}
			return false
		}
		if shownFocused() {
			return 0
		}
		attach, ok := do(h, "attach", target)
		if !ok {
			return fail("Can't open a terminal on this agent: its harness doesn't tell how")
		}
		dir, _ := os.UserHomeDir()
		if info, err := os.Stat(a["root"]); err == nil && info.IsDir() {
			dir = a["root"] // (its worktree may be gone)
		}
		if exec.Command("setsid", "-f", "kitty", "--single-instance", "--instance-group", "agents", "--name", "agent",
			"--directory", dir, "fish", "-c", attach).Run() != nil {
			return fail("Could not open a terminal on this agent")
		}
		// Hidden, without a tag, as all agent windows: shown once there, as
		// an attached one
		for range 50 {
			time.Sleep(100 * time.Millisecond)
			if shownFocused() {
				return 0
			}
		}
		return fail("The terminal on this agent didn't show up")
	}
	if window == "" || strings.Trim(window, "0123456789") != "" {
		return fail("Can't find this agent's terminal")
	}
	if !focus(window) {
		return fail("This agent's terminal is gone")
	}
	// Kitty comes second (background agents' windows must have a tag by
	// the time it asks awesome to activate it)
	if a["listen_on"] != "-" && a["kitty_window"] != "-" {
		kittyFocus(a["listen_on"], a["kitty_window"])
	}
	// The panel turns the done agent just displayed into an idle one
	_ = exec.Command("awesome-client", `awesome.emit_signal("agents::update")`).Run()
	return 0
}

// pick: the agent wanting me the most (see Jump), "": none. Not one
// without a transcript: nothing happened there
func pick() string {
	var out bytes.Buffer
	List(&out)
	first := map[string]string{}
	windows := map[string]string{}
	var order []string // (the windows, as known: awesome's table)
	newest, newestStarted := "", int64(0)
	for _, r := range source.Parse(out.Bytes()) {
		session := r.Get("session")
		a, _ := readFile(file(session))
		if info, err := os.Stat(a["transcript"]); err != nil || !info.Mode().IsRegular() {
			continue
		}
		if _, ok := first[r.Get("state")]; !ok {
			first[r.Get("state")] = session
		}
		if s, _ := strconv.ParseInt(r.Get("started"), 10, 64); s > newestStarted {
			newest, newestStarted = session, s
		}
		add := func(w string) {
			if _, ok := windows[w]; !ok {
				order = append(order, w)
			}
			windows[w] = session
		}
		if w := a["window"]; w != "" && strings.Trim(w, "0123456789") == "" {
			add(w)
		}
		if a["window"] == "-" { // (a background one's: those showing it)
			shown, _ := do(a["harness"], "terminals", session, a["transcript"])
			for _, l := range strings.Split(shown, "\n") {
				if f := strings.Fields(l); len(f) > 0 {
					add(f[0])
				}
			}
		}
	}
	if t := orElse(first["attention"], first["done"]); t != "" {
		return t
	}
	if len(windows) > 0 {
		var known strings.Builder
		for _, w := range order {
			known.WriteString("[" + w + "]=true,")
		}
		said, _ := exec.Command("awesome-client", `
      local agents = { `+known.String()+` }
      for _, c in ipairs(require('awful').client.focus.history.list) do
        if c.valid and agents[c.window] then return tostring(c.window) end
      end
    `).Output()
		if m := quoted.FindSubmatch(said); m != nil {
			if t := windows[string(m[1])]; t != "" {
				return t
			}
		}
	}
	return newest
}

var quoted = regexp.MustCompile(`"([^"]*)"`)

// focus: X window focused (given a tag, if it has none); false: gone. The
// other agents' windows sent back to the background (off every tag), one
// agent at a time showing
func focus(window string) bool {
	out, _ := exec.Command("awesome-client", `
    local target
    for _, c in ipairs(client.get()) do
      if c.window == `+window+` then target = c end
    end
    if not target then return false end
    for _, c in ipairs(client.get()) do
      if c ~= target and c.instance == 'agent' and #c:tags() > 0 then c:tags({}) end
    end
    if #target:tags() == 0 then require('helpers').create_tag_and_attach_to(target, false) end
    target:jump_to()
    return true
  `).Output()
	return strings.Contains(string(out), "true")
}

// kittyFocus: kitty window id of the kitty on socket focused
func kittyFocus(socket, id string) {
	_ = exec.Command("kitty", "@", "--to", socket, "focus-window", "--match", "id:"+id).Run()
}

// background: whether harness h's process pid runs a background session
func background(h, pid string) bool {
	_, ok := do(h, "background", pid)
	return ok
}
