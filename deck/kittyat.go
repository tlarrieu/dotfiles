package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// kittyAt: deck kitty-at <dir> (see deck help kitty-at): focuses a kitty
// window open in dir (or below it), neovim's first, then a bare shell's,
// then any other's (an agent's), the one in its OS window's active tab
// breaking ties; else opens one there, running neovim (through fish, for
// its PATH)
func kittyAt(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: deck kitty-at <dir>")
		return 2
	}
	dir := strings.TrimSuffix(args[0], "/")
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		fmt.Fprintln(os.Stderr, "kitty-at: no such directory: "+args[0])
		return 2
	}
	if best, ok := kittyWindowAt(dir, kittySockets()); ok && jumpToX(best.window) {
		_ = exec.Command("kitty", "@", "--to", best.socket, "focus-window", "--match", fmt.Sprint("id:", best.id)).Run()
		return 0
	}
	cmd := exec.Command("kitty", "--directory", dir, "fish", "-c", "nvim")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "kitty-at:", err)
		return 1
	}
	_ = cmd.Process.Release()
	return 0
}

// kittyWindow: a kitty window: its kitty's socket, its OS window (an X
// window id), its own id
type kittyWindow struct {
	socket string
	window int64
	id     int
}

// kittySocket: a kitty's remote control socket (listen_on unix:@kitty in
// kitty.conf: @kitty-<pid>), in /proc/net/unix. Not the single instances'
// @kitty-ipc-* (handing new windows over to a running kitty): remote
// control gets no answer there, and waits for 10 seconds
var kittySocket = regexp.MustCompile(`(?m)@kitty-[0-9]+$`)

// kittySockets: the kittys' sockets (see kittySocket)
func kittySockets() []string {
	unix, _ := os.ReadFile("/proc/net/unix")
	sockets := kittySocket.FindAllString(string(unix), -1)
	slices.Sort(sockets)
	return slices.Compact(sockets)
}

// kittyWindowAt: the best kitty window, of those sockets' kittys, open in
// dir or below it (see kittyAt); ok false when there's none
func kittyWindowAt(dir string, sockets []string) (best kittyWindow, ok bool) {
	bestRank := 0
	seen := map[[2]int64]bool{}
	for _, s := range sockets {
		socket := "unix:" + s
		osWindows, ok := kittyLs(socket)
		if !ok {
			continue
		}
		for _, o := range osWindows {
			for _, t := range o.Tabs {
				for _, w := range t.Windows {
					if w.Cwd != dir && !strings.HasPrefix(w.Cwd, dir+"/") {
						continue
					}
					if key := [2]int64{o.Window, int64(w.ID)}; seen[key] {
						continue
					} else {
						seen[key] = true
					}
					rank := 4 // (a bare shell)
					for _, p := range w.Running {
						if len(p.Cmdline) == 0 {
							continue
						}
						switch filepath.Base(p.Cmdline[0]) {
						case "nvim":
							rank = 6
						case "fish", "bash", "zsh", "sh":
						default:
							rank = min(rank, 2)
						}
						if rank == 6 {
							break
						}
					}
					if t.Active {
						rank++
					}
					if rank > bestRank {
						best, bestRank = kittyWindow{socket, o.Window, w.ID}, rank
					}
				}
			}
		}
	}
	return best, bestRank > 0
}

// kittyOS: an OS window of a kitty's (kitty @ ls): its X window, its
// tabs, their windows, what runs in each (its foreground processes)
type kittyOS struct {
	Window int64 `json:"platform_window_id"`
	Tabs   []struct {
		Active  bool `json:"is_active"`
		Windows []struct {
			ID      int    `json:"id"`
			Cwd     string `json:"cwd"`
			Running []struct {
				Pid     int      `json:"pid"`
				Cmdline []string `json:"cmdline"`
			} `json:"foreground_processes"`
		} `json:"windows"`
	} `json:"tabs"`
}

// kittyLs: the OS windows of the kitty on socket (unix:…); ok false when
// it doesn't answer (in 3 seconds)
func kittyLs(socket string) (out []kittyOS, ok bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ls, err := exec.CommandContext(ctx, "kitty", "@", "--to", socket, "ls").Output()
	if err != nil || json.Unmarshal(ls, &out) != nil {
		return nil, false
	}
	return out, true
}

// jumpToX: whether awesome found X window window and jumped to it, given
// a tag first when it had none (agents' windows, see rules.lua)
func jumpToX(window int64) bool {
	out, _ := exec.Command("awesome-client", fmt.Sprintf(`
    for _, c in ipairs(client.get()) do
      if c.window == %d then
        if #c:tags() == 0 then require('helpers').create_tag_and_attach_to(c, false) end
        c:jump_to()
        return true
      end
    end
    return false
  `, window)).Output()
	return strings.Contains(string(out), "true")
}
