package agents

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// A slot held by neovim, not an agent: t on a pull request checked out
// nowhere (see deck's nvimAt) takes one, its worktree detached at the pull
// request's head, neovim run in it by Hold. Its marker (<slot>.held:
// "<pid> <owner/repo>#<number>") keeps the sweep off it while that pid
// lives; neovim over, its slot freed at once (as the sweep would: kept
// when it holds uncommitted changes or commits on no branch, told). Hold
// itself gone without freeing it (killed, its machine down): the pid
// dead, the sweep frees it on its next round

// held: whether slot's marker names a live process (see above)
func held(slot string) bool {
	b, err := os.ReadFile(slot + ".held")
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.Fields(string(b) + " x")[0])
	return err == nil && pid > 0 && syscall.Kill(pid, 0) == nil
}

// SlotIn: the slot file naming worktree ("": none)
func SlotIn(worktree string) string {
	slots, _ := filepath.Glob(filepath.Join(slotsDir(), "*", "[0-9]*"))
	for _, slot := range slots {
		if wt, _ := slotLine(slot); slotName.MatchString(filepath.Base(slot)) && wt == worktree {
			return slot
		}
	}
	return ""
}

// HeldFor: the worktree of the slot held for pull request pr (owner/repo
// #number), by a neovim still running ("": none)
func HeldFor(pr string) string {
	markers, _ := filepath.Glob(filepath.Join(slotsDir(), "*", "[0-9]*.held"))
	for _, m := range markers {
		slot := strings.TrimSuffix(m, ".held")
		b, _ := os.ReadFile(m)
		if f := strings.Fields(string(b)); len(f) == 2 && strings.EqualFold(f[1], pr) && held(slot) {
			if wt, _ := slotLine(slot); wt != "" {
				return wt
			}
		}
	}
	return ""
}

// Hold: agent-hold, neovim (its arguments: args) run in worktree, the
// slot naming it held for pull request pr meanwhile, freed once it's over
// (see above). Neovim's status
//
// Its usage: deck help agent-hold (help/text/agent-hold.txt)
func Hold(worktree, pr string, args []string, errs io.Writer) int {
	slot := SlotIn(worktree)
	if slot == "" {
		fmt.Fprintln(errs, "agent-hold: no slot names "+worktree)
		return 2
	}
	if err := os.WriteFile(slot+".held", []byte(strconv.Itoa(os.Getpid())+" "+pr+"\n"), 0o644); err != nil {
		fmt.Fprintln(errs, "agent-hold:", err)
		return 1
	}
	// Its window closed: neovim told (SIGHUP), this process kept on to free
	// the slot (a handler, not ignored: neovim would inherit that)
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	cmd := exec.Command("nvim", args...)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = worktree, os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	_ = os.WriteFile(slot+".held", []byte("0 "+pr+"\n"), 0o644) // (held no more, its marker telling whose it was: see freeKept)
	_, base := slotLine(slot)
	freeKept(slot, worktree, base, ours(), true)
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit):
		return exit.ExitCode()
	}
	fmt.Fprintln(errs, "agent-hold:", err)
	return 1
}
