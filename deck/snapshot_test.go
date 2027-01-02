package main

import "testing"

func TestTabNamed(t *testing.T) {
	for name, want := range map[string]int{"agent": tabAgent, "Code": tabDiff, "new": tabNew, "diff": tabDiff,
		"Threads": tabActivity, "checks": tabMain, "overview": tabMain, "nope": -1} {
		if got := tabNamed(name); got != want {
			t.Errorf("%s: %d, want %d", name, got, want)
		}
	}
}

func TestSnapshotRefuses(t *testing.T) {
	for _, o := range []snapshotOf{{size: "bad"}, {size: "80x24", detail: "nope"}} {
		if code := newDemo("").snapshot(o); code != 2 {
			t.Errorf("%+v: exit %d, want 2", o, code)
		}
	}
}
