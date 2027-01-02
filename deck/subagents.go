package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"deck/board"
	"deck/transcript"
	"deck/ui"
)

// subagents: how many work for r's agent: those of the selected row as its
// transcript tells, read each second (killed ones at once), the others' as
// their hooks do
func (m *model) subagents(r *board.Row) int {
	if r != m.selected() || !m.detailShown() || !m.crewRead(r.Session) {
		return r.Subagents
	}
	n := 0
	for _, s := range m.crews[r.Session].Subagents {
		n += ui.B2i(s.State == transcript.SubRunning)
	}
	return n
}

func (m *model) withSubagents(r *board.Row) *board.Row {
	n := m.subagents(r)
	if n == r.Subagents {
		return r
	}
	x := *r
	x.Subagents = n
	return &x
}

func (m *model) subagentTime(s transcript.Subagent) string {
	to := s.Last
	if s.State == transcript.SubRunning {
		to = m.now
	}
	return lasted(to.Sub(s.Started))
}

// lasted: a duration, short ("42s", "2m09", "1h05")
func lasted(d time.Duration) string {
	n := max(int(d/time.Second), 0)
	switch {
	case n < 60:
		return fmt.Sprintf("%ds", n)
	case n < 3600:
		return fmt.Sprintf("%dm%02d", n/60, n%60)
	}
	return fmt.Sprintf("%dh%02d", n/3600, n/60%60)
}

// runSince: since when what an agent started may still run: its process's
// start, or now once that one's gone (zero: not known)
func runSince(pid string) time.Time {
	if n, err := strconv.Atoi(pid); err == nil && n > 1 {
		if _, err := os.Stat("/proc/" + pid); os.IsNotExist(err) {
			return time.Now()
		}
	}
	return startOf(pid)
}

func startOf(pid string) time.Time {
	if _, err := strconv.Atoi(pid); err != nil { // none: /proc/stat itself read
		return time.Time{}
	}
	stat, err := os.ReadFile("/proc/" + pid + "/stat")
	if err != nil {
		return time.Time{}
	}
	all, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}
	}
	f := strings.Fields(string(stat[strings.LastIndex(string(stat), ")")+1:])) // past its name: its state first
	_, boot, _ := strings.Cut(string(all), "\nbtime ")
	boot, _, _ = strings.Cut(boot, "\n")
	if len(f) < 20 {
		return time.Time{}
	}
	ticks, err1 := strconv.ParseInt(f[19], 10, 64) // since boot, a hundredth of a second each
	at, err2 := strconv.ParseInt(boot, 10, 64)
	if err1 != nil || err2 != nil {
		return time.Time{}
	}
	return time.Unix(at+ticks/100, 0)
}
