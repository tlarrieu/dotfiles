package work

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPush(t *testing.T) {
	h, ctx := home(t), context.Background()
	dir, up := filepath.Join(h, "dev", "repo"), filepath.Join(h, "up.git")
	run(t, h, "init", "-q", "--bare", "-b", "main", up)
	run(t, dir, "remote", "set-url", "origin", up)
	run(t, dir, "push", "-q", "-u", "origin", "main")
	run(t, dir, "remote", "set-head", "origin", "main")
	commit := func(file string) {
		t.Helper()
		_ = os.WriteFile(filepath.Join(dir, file), []byte(file), 0o644)
		run(t, dir, "add", file)
		run(t, dir, "commit", "-q", "-m", "Add "+file)
	}
	there := func(b string) string { return strings.TrimSpace(run(t, h, "-C", up, "rev-parse", b)) }
	told := func(when, branch, commits, replaced string) Push {
		t.Helper()
		p, err := ToPush(ctx, dir, branch)
		list := func(all []Commit) string {
			var s []string
			for _, c := range all {
				s = append(s, c.Subject)
			}
			return strings.Join(s, ", ")
		}
		if err != nil || list(p.Commits) != commits || list(p.Replaced) != replaced {
			t.Fatalf("%s: %+v, %v", when, p, err)
		}
		return p
	}
	send := func(when string, p Push) {
		t.Helper()
		if err := Send(ctx, dir, p); err != nil || there(p.Branch) != p.Tip {
			t.Errorf("%s: %v", when, err)
		}
	}

	told("nothing", "", "", "")
	run(t, dir, "switch", "-qc", "wip", "--track", "origin/main")
	commit("b")
	commit("c")
	_ = os.WriteFile(filepath.Join(dir, "draft"), nil, 0o644)
	p := told("new, off main", "", "Add c, Add b", "")
	if p.To != "origin/wip" || p.At != "" || p.Changed != 1 {
		t.Errorf("%+v", p)
	}
	was := there("main")
	send("new", p)
	if there("main") != was || strings.TrimSpace(run(t, dir, "rev-parse", "--abbrev-ref", "wip@{upstream}")) != "origin/wip" {
		t.Error("main pushed to, or its upstream not set")
	}

	_ = os.Remove(filepath.Join(dir, "draft"))
	commit("d")
	stale := told("one more", "", "Add d", "")
	commit("e")
	if err := Send(ctx, dir, stale); err == nil || there("wip") != p.Tip {
		t.Errorf("committed to since: pushed (%v)", err)
	}
	run(t, dir, "switch", "-q", "main")
	send("checked out nowhere", told("checked out nowhere", "wip", "Add e, Add d", ""))

	run(t, dir, "switch", "-q", "wip")
	run(t, dir, "commit", "-q", "--amend", "-m", "Reworded")
	p = told("amended", "", "Reworded", "Add e")
	run(t, h, "-C", up, "update-ref", "refs/heads/wip", was) // someone else's push
	if err := Send(ctx, dir, p); err == nil || !strings.Contains(err.Error(), "rejected") || there("wip") != was {
		t.Errorf("moved there since: pushed (%v)", err)
	}
	run(t, h, "-C", up, "update-ref", "refs/heads/wip", p.At)
	send("amended", p)

	run(t, dir, "switch", "-q", "main")
	run(t, dir, "commit", "-q", "--amend", "-m", "Rewritten")
	send("main too", told("main too", "", "Rewritten", "first"))
	run(t, dir, "switch", "-qc", "taken")
	commit("f")
	p = told("new", "", "Add f", "")
	run(t, h, "-C", up, "update-ref", "refs/heads/taken", was)
	if err := Send(ctx, dir, p); err == nil || there("taken") != was {
		t.Errorf("new here, there already: pushed (%v)", err)
	}
	run(t, dir, "switch", "-q", "--detach")
	if _, err := ToPush(ctx, dir, ""); err == nil || !strings.Contains(err.Error(), "detached") {
		t.Errorf("detached: %v", err)
	}
}

func TestPushRefusal(t *testing.T) {
	for said, want := range map[string]string{
		"remote: Resolving deltas\nremote: error: GH013: Rule violations\nerror: failed to push some refs": "remote: error:  GH013: Rule violations",
		"To up\n ! [rejected] wip -> wip (stale info)\nerror: failed to push some refs":                    "rejected wip -> wip (stale info)",
		"rspec failed\nerror: failed to push some refs to 'up'":                                            "error:  failed to push some refs to 'up'",
		"odd": "",
	} {
		if got := pushRefusal(said); strings.Join(strings.Fields(got), " ") != strings.Join(strings.Fields(want), " ") {
			t.Errorf("%q: %q", said, got)
		}
	}
}
