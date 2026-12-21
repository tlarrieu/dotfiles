package agents

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

// Main: deck agent <state|list|displayed|sweep|worktree|hold|warm|freshen|spawn|jump|pr|close-window|notify|claude-hook|claude-ask|claude-changed|setup|setup-wait|spawn-times|fake> [<argument>…]: the agent
// scripts of that name (agent-state, agent-list, agent-displayed), their
// wrappers on it
func Main(args []string, out, errs io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(errs, "usage: deck agent <state|list|displayed|sweep|worktree|hold|warm|freshen|spawn|jump|pr|close-window|notify|claude-hook|claude-ask|claude-changed|setup|setup-wait|spawn-times|fake> [<argument>…]")
		return 2
	}
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return "-"
	}
	switch args[0] {
	case "state":
		return State(args[1:], errs)
	case "list":
		return List(out)
	case "displayed":
		if Displayed(arg(1), arg(2), arg(3)) {
			return 0
		}
		return 1
	case "sweep":
		wait := 0
		if arg(1) == "--wait" {
			wait, _ = strconv.Atoi(arg(2))
		}
		Sweep(time.Duration(wait) * time.Second)
		return 0
	case "hold":
		if len(args) < 4 || args[3] != "--" {
			fmt.Fprintln(errs, "usage: agent-hold <worktree> <owner/repo>#<number> -- [<nvim argument>…]")
			return 2
		}
		return Hold(args[1], args[2], args[4:], errs)
	case "warm":
		if len(args) < 2 {
			fmt.Fprintln(errs, "usage: agent-warm <repository>")
			return 1
		}
		if err := Warm(args[1], out); err != nil {
			fmt.Fprintln(errs, err)
			return 1
		}
		return 0
	case "freshen":
		if len(args) < 2 {
			fmt.Fprintln(errs, "usage: agent-freshen <repository>")
			return 1
		}
		if err := Freshen(args[1], out); err != nil {
			fmt.Fprintln(errs, err)
			return 1
		}
		return 0
	case "worktree":
		if len(args) < 2 {
			fmt.Fprintln(errs, "usage: agent-worktree <repository> [<commit> [<branch>]]")
			return 1
		}
		commit, branch := "", ""
		if len(args) > 2 {
			commit = args[2]
		}
		if len(args) > 3 {
			branch = args[3]
		}
		slot, worktree, _, err := Worktree(args[1], commit, branch)
		if err != nil {
			fmt.Fprintln(errs, err)
			return 1
		}
		fmt.Fprintln(out, slot, worktree)
		return 0
	case "spawn":
		return Spawn(strings.Join(args[1:], " "), errs)
	case "jump":
		target := ""
		if len(args) > 1 {
			target = args[1]
		}
		return Jump(target)
	case "pr":
		return PR(args[1:], errs)
	case "notify": // (a notification about agents in general, under the default harness's branding)
		notifyAgents(strings.Join(args[1:], " "))
		return 0
	case "claude-ask":
		return ClaudeAsk(os.Stdin, out)
	case "claude-changed":
		return ClaudeChanged(os.Stdin, out)
	case "close-window":
		return CloseWindow()
	case "claude-hook":
		return ClaudeHook(args[1:], os.Stdin, errs)
	case "setup":
		return Setup(args[1:])
	case "setup-wait":
		return SetupWait()
	case "spawn-times":
		return SpawnTimes(args[1:], out)
	case "fake":
		return FakeAgent(args[1:], os.Stdin, out, errs)
	}
	fmt.Fprintln(errs, "deck agent: no such script: "+args[0])
	return 2
}
