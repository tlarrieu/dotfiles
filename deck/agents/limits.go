package agents

import (
	"deck/agentd/wire"
	"deck/files"
	"deck/source"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The account's usage limits, as last told by any agent, kept for awesome's
// panel (widgets/limits.lua): they outlive the agents, the daemon and a
// reboot. Percents used, unix seconds.

func limitsFile() string { return filepath.Join(source.StateHome(), "deck", "limits.tsv") }

const limitsHeader = "#session\tsession_resets\tweek\tweek_resets\tat"

// KeepLimits: as Claude told them: taken as they are, unless told since
func KeepLimits(l wire.Limits) error {
	return keepLimits(func(was wire.Limits) (wire.Limits, bool) { return l, l.At >= was.At })
}

// keepLimits: pick: those to keep, given those kept; false: left as they are
func keepLimits(pick func(was wire.Limits) (wire.Limits, bool)) error {
	path := limitsFile()
	moved := false
	err := files.Locked(path+".lock", func() error {
		l, ok := pick(readLimits())
		if !ok {
			return nil
		}
		moved = true
		return files.Write(path, fmt.Appendf(nil, "%s\n%d\t%d\t%d\t%d\t%d\n", limitsHeader,
			percent(l.Session), l.Session.Resets, percent(l.Week), l.Week.Resets, l.At), 0o600)
	})
	if moved && err == nil {
		detach("awesome-client", `awesome.emit_signal("limits::update")`)
	}
	return err
}

func percent(l wire.Limit) int { return min(max(int(math.Round(l.Used*100)), 0), 100) }

// readLimits: zero: none kept, or not reading
func readLimits() wire.Limits {
	data, _ := os.ReadFile(limitsFile())
	_, line, _ := strings.Cut(string(data), "\n")
	var n [5]int64
	fields := strings.Split(strings.TrimSpace(line), "\t")
	if len(fields) != len(n) {
		return wire.Limits{}
	}
	for i, f := range fields {
		v, err := strconv.ParseInt(f, 10, 64)
		if err != nil {
			return wire.Limits{}
		}
		n[i] = v
	}
	return wire.Limits{Session: wire.Limit{Used: float64(n[0]) / 100, Resets: n[1]},
		Week: wire.Limit{Used: float64(n[2]) / 100, Resets: n[3]}, At: n[4]}
}

// sameWindow: resets this close, in seconds, are one window's
const sameWindow = 60

// newer: l tells more than was: a later window's, or more used of the same
func newer(was, l wire.Limit) bool {
	if d := l.Resets - was.Resets; d > sameWindow || d < -sameWindow {
		return d > 0
	}
	return percent(l) > percent(was)
}

// Limits: from a terminal's status line, drawn again at any time with what
// its session last heard: only what's newer is taken. "-": not told
func Limits(args []string, errs io.Writer) int {
	var n [4]float64
	if len(args) != len(n) {
		fmt.Fprintln(errs, "usage: deck agent limits <session %> <resets> <week %> <resets>")
		return 2
	}
	for i, a := range args {
		if a == "-" {
			continue
		}
		v, err := strconv.ParseFloat(a, 64)
		if err != nil {
			fmt.Fprintln(errs, "agent-limits: not a number: "+a)
			return 2
		}
		n[i] = v
	}
	session, week := wire.Limit{Used: n[0] / 100, Resets: int64(n[1])}, wire.Limit{Used: n[2] / 100, Resets: int64(n[3])}
	err := keepLimits(func(l wire.Limits) (wire.Limits, bool) {
		s, w := newer(l.Session, session), newer(l.Week, week)
		if s {
			l.Session = session
		}
		if w {
			l.Week = week
		}
		l.At = time.Now().Unix()
		return l, s || w
	})
	if err != nil {
		fmt.Fprintln(errs, "agent-limits:", err)
		return 1
	}
	return 0
}
