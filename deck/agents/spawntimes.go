package agents

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"deck/source"
)

// A spawn's phases, timed: each a line of spawnTimesFile, "<unix ms> <its
// id> <phase>", the id in DECK_SPAWN (set by agent-pr or agent-spawn, the
// first of them; its agent's shell exporting it, its harness's hooks read
// it too, see ClaudeHook). Told by deck agent spawn-times

// spawnTimesFile: where spawns' phases are kept
func spawnTimesFile() string { return filepath.Join(source.StateHome(), "deck", "spawn-times") }

// spawnTimesKept: the lines kept, the oldest dropped past them
const spawnTimesKept = 2000

// spawnID: this spawn's id (DECK_SPAWN), one made and set if none yet
func spawnID() string {
	if id := os.Getenv("DECK_SPAWN"); id != "" {
		return id
	}
	id := strconv.FormatInt(time.Now().UnixMilli(), 36) + "-" + strconv.Itoa(os.Getpid())
	_ = os.Setenv("DECK_SPAWN", id)
	return id
}

// spawnMark: phase reached now, for this spawn (none: nothing kept)
func spawnMark(phase string) {
	id := os.Getenv("DECK_SPAWN")
	if id == "" {
		return
	}
	file := spawnTimesFile()
	_ = os.MkdirAll(filepath.Dir(file), 0o755)
	f, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	fmt.Fprintf(f, "%d %s %s\n", time.Now().UnixMilli(), id, phase)
	info, _ := f.Stat()
	f.Close()
	if info != nil && info.Size() > spawnTimesKept*60 { // (about twice what's kept: cut back)
		if b, err := os.ReadFile(file); err == nil {
			lines := strings.SplitAfter(strings.TrimSuffix(string(b), "\n"), "\n")
			if len(lines) > spawnTimesKept {
				_ = replaceFile(file, []byte(strings.Join(lines[len(lines)-spawnTimesKept:], "")+"\n"))
			}
		}
	}
}

// spawnMarked: whether this spawn reached phase already
func spawnMarked(phase string) bool {
	id := os.Getenv("DECK_SPAWN")
	if id == "" {
		return false
	}
	b, err := os.ReadFile(spawnTimesFile())
	return err == nil && strings.Contains(string(b), " "+id+" "+phase+"\n")
}

// replaceFile: file written anew whole, never seen half written
func replaceFile(file string, data []byte) error {
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// SpawnTimes: deck agent spawn-times [n]: the last n spawns (5), each its
// phases, how long after its first, how long after the one before
func SpawnTimes(args []string, out io.Writer) int {
	n := 5
	if len(args) > 0 {
		if v, err := strconv.Atoi(args[0]); err == nil && v > 0 {
			n = v
		}
	}
	f, err := os.Open(spawnTimesFile())
	if err != nil {
		fmt.Fprintln(out, "No spawn timed yet")
		return 0
	}
	defer f.Close()
	type mark struct {
		at    int64
		phase string
	}
	var order []string
	byID := map[string][]mark{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 3 {
			continue
		}
		at, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			continue
		}
		if _, ok := byID[fields[1]]; !ok {
			order = append(order, fields[1])
		}
		byID[fields[1]] = append(byID[fields[1]], mark{at, fields[2]})
	}
	order = slices.DeleteFunc(order, func(id string) bool { // (agent-pr's sent to an agent on it: no spawn)
		return !slices.ContainsFunc(byID[id], func(m mark) bool { return m.phase == "spawn" })
	})
	for _, id := range order[max(len(order)-n, 0):] {
		marks := byID[id]
		slices.SortStableFunc(marks, func(a, b mark) int { return int(a.at - b.at) })
		fmt.Fprintf(out, "%s  %s\n", time.UnixMilli(marks[0].at).Format("2006-01-02 15:04:05"), id)
		for i, m := range marks {
			step := ""
			if i > 0 {
				step = fmt.Sprintf("+%.1fs", float64(m.at-marks[i-1].at)/1000)
			}
			fmt.Fprintf(out, "  %7.1fs %7s  %s\n", float64(m.at-marks[0].at)/1000, step, m.phase)
		}
	}
	return 0
}
