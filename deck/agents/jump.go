package agents

import (
	"bytes"
	"os"
	"strconv"

	"deck/source"
)

// Jump: agent-jump, deck brought up on an agent (see Show). No session:
// the agent wanting me the most (the first one needing attention, else the
// first done one, else the newest one). Fails, saying so, without such an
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
	if _, ok := readFile(file(target)); !ok {
		return fail("This agent is gone")
	}
	if Show(target) != nil {
		return fail("Could not bring deck up on this agent")
	}
	return 0
}

// pick: the agent wanting me the most (see Jump), "": none. Not one
// without a transcript: nothing happened there
func pick() string {
	var out bytes.Buffer
	List(&out)
	first := map[string]string{}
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
	}
	return orElse(orElse(first["attention"], first["done"]), newest)
}
