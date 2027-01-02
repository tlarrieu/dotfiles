package agents

import (
	"io"
	"testing"
	"time"

	"deck/agentd/wire"
)

func TestLimits(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir()) // no awesome-client
	check := func(what string, session, sessionResets, week, weekResets int64) {
		t.Helper()
		l := readLimits()
		if int64(percent(l.Session)) != session || l.Session.Resets != sessionResets || int64(percent(l.Week)) != week || l.Week.Resets != weekResets {
			t.Errorf("%s: %+v", what, l)
		}
	}
	line := func(args ...string) {
		t.Helper()
		if code := Limits(args, io.Discard); code != 0 {
			t.Errorf("%q: %d", args, code)
		}
	}
	check("none", 0, 0, 0, 0)
	line("17.4", "1000", "2", "9000")
	check("a terminal's first", 17, 1000, 2, 9000)
	line("12", "1001", "3", "9000")
	check("a stale session, a newer week", 17, 1000, 3, 9000)
	line("-", "-", "-", "-")
	check("not told", 17, 1000, 3, 9000)
	line("1", "19000", "1", "500")
	check("a later window, an earlier one", 1, 19000, 3, 9000)
	later := time.Now().Unix() + 10
	if err := KeepLimits(wire.Limits{Session: wire.Limit{Used: 0, Resets: 19000}, Week: wire.Limit{Used: 0.01, Resets: 9000}, At: later}); err != nil {
		t.Fatal(err)
	}
	check("the daemon's, as it is", 0, 19000, 1, 9000)
	if err := KeepLimits(wire.Limits{Session: wire.Limit{Used: 0.5, Resets: 19000}, At: later - 1}); err != nil {
		t.Fatal(err)
	}
	check("the daemon's, told before", 0, 19000, 1, 9000)
	if Limits([]string{"1"}, io.Discard) != 2 || Limits([]string{"x", "1", "1", "1"}, io.Discard) != 2 {
		t.Error("misused, taken")
	}
}
