package linear

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// sent: what the portal is asked (its tool, its arguments, as JSON),
// answering answer
func sent(t *testing.T, answer string) *[]string {
	t.Helper()
	var calls []string
	was := call
	call = func(_ context.Context, tool string, args any) (string, error) {
		b, _ := json.Marshal(args)
		calls = append(calls, tool+" "+string(b))
		return answer, nil
	}
	t.Cleanup(func() { call = was })
	return &calls
}

// shellSent: what linear.sh's function asks the portal (a fake
// mcp-portal beside a copy of the libraries, telling it), state and
// settings home's
func shellSent(t *testing.T, home, fn string, args ...string) string {
	t.Helper()
	dir := t.TempDir()
	_ = os.MkdirAll(dir+"/lib", 0o755)
	libs, _ := filepath.Glob("../../scripts/lib/*.sh")
	for _, l := range libs {
		b, _ := os.ReadFile(l)
		_ = os.WriteFile(filepath.Join(dir, "lib", filepath.Base(l)), b, 0o644)
	}
	_ = os.WriteFile(dir+"/mcp-portal", []byte("#!/bin/bash\nprintf '%s %s\\n' \"$2\" \"$3\" >>\"$SENT\"\necho '{}'\n"), 0o755)
	cmd := exec.Command("bash", append([]string{"-c", `. "$0"; "$@"`, dir + "/lib/linear.sh", fn}, args...)...)
	cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+home+"/config", "XDG_STATE_HOME="+home+"/state", "SENT="+dir+"/sent")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v %s", fn, err, out)
	}
	b, _ := os.ReadFile(dir + "/sent")
	return strings.TrimSuffix(string(b), "\n")
}

// home: settings and state of their own (agents to delegate to; the
// usernames known)
func home(t *testing.T) string {
	h := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", h+"/config")
	t.Setenv("XDG_STATE_HOME", h+"/state")
	_ = os.MkdirAll(h+"/config/deck", 0o755)
	_ = os.WriteFile(h+"/config/deck/settings.json", []byte(`{"linear": {"agents": ["Robot", "Helper <&>"]}}`), 0o600)
	_ = os.MkdirAll(h+"/state/linear", 0o755)
	_ = os.WriteFile(h+"/state/linear/users.json", []byte(`{"u1":"ada"}`+"\n"), 0o644)
	return h
}

// Each asks the portal what linear.sh's asks, word for word
func TestAsTheShell(t *testing.T) {
	h := home(t)
	ctx := context.Background()
	text := "Quote \"this\", it's <b>\\n</b>\ttab\nline, $HOME `x` ${y}"
	for _, c := range []struct {
		fn   string
		args []string
		run  func() (string, error)
	}{
		{"linear_issue", []string{"ABC-1"}, func() (string, error) { return Issue(ctx, "ABC-1") }},
		{"linear_save", []string{"ABC-1", `{"state": "s1", "addLabels": ["Bug"]}`}, func() (string, error) {
			return Save(ctx, "ABC-1", `{"state": "s1", "addLabels": ["Bug"]}`)
		}},
		{"linear_comment", []string{"ABC-1", text}, func() (string, error) { return Comment(ctx, "ABC-1", text, "") }},
		{"linear_comment", []string{"ABC-1", text, "c9"}, func() (string, error) { return Comment(ctx, "ABC-1", text, "c9") }},
		{"linear_edit_comment", []string{"c9", text}, func() (string, error) { return EditComment(ctx, "c9", text) }},
		{"linear_labels", []string{"Tax Connect"}, func() (string, error) { return Labels(ctx, "Tax Connect") }},
		{"linear_members", []string{"Support"}, func() (string, error) { return Members(ctx, "Support") }},
		{"linear_states", []string{"Support"}, func() (string, error) { return States(ctx, "Support") }},
	} {
		want := shellSent(t, h, c.fn, c.args...)
		calls := sent(t, "{}")
		if _, err := c.run(); err != nil {
			t.Fatalf("%s: %v", c.fn, err)
		}
		var g, w struct{ Code string }
		gt, gj, _ := strings.Cut((*calls)[0], " ")
		wt, wj, _ := strings.Cut(want, " ")
		_ = json.Unmarshal([]byte(gj), &g)
		_ = json.Unmarshal([]byte(wj), &w)
		if gt != wt || g.Code != w.Code || g.Code == "" {
			t.Errorf("%s %q: %s\n%s\nshell: %s\n%s", c.fn, c.args, gt, g.Code, wt, w.Code)
		}
	}
}

// Issue: the usernames found kept (with those known), not printed
func TestIssue(t *testing.T) {
	h := home(t)
	sent(t, `{"issue": {"id": "ABC-1", "n": 12345678901234567890}, "found": {"u2": "bea"}, "comments": []}`)
	out, err := Issue(context.Background(), "ABC-1")
	if err != nil || out != `{"comments":[],"issue":{"id":"ABC-1","n":12345678901234567890}}` {
		t.Errorf("%s %v", out, err)
	}
	users, _ := os.ReadFile(h + "/state/linear/users.json")
	if string(users) != `{"u1":"ada","u2":"bea"}`+"\n" {
		t.Errorf("%s", users)
	}
	if _, err := Save(context.Background(), "ABC-1", "[1]"); err == nil {
		t.Error("not an object, taken")
	}
}

// Acknowledge: as linear_acknowledge (the latest 200 kept)
func TestAcknowledge(t *testing.T) {
	h := home(t)
	file := h + "/state/linear/issues/acknowledged"
	_ = os.MkdirAll(filepath.Dir(file), 0o755)
	var lines []string
	for i := range 205 {
		lines = append(lines, "ABC-"+strings.Repeat("9", i%3+1)+"\tc"+string(rune('a'+i%26)))
	}
	was := strings.Join(lines, "\n") + "\n"
	_ = os.WriteFile(file, []byte(was), 0o644)
	shellSent(t, h, "linear_acknowledge", "ABC-7", "c1")
	want, _ := os.ReadFile(file)
	_ = os.WriteFile(file, []byte(was), 0o644)
	if err := Acknowledge("ABC-7", "c1"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(file)
	if string(got) != string(want) || strings.Count(string(got), "\n") != 200 {
		t.Errorf("%d lines, shell %d", strings.Count(string(got), "\n"), strings.Count(string(want), "\n"))
	}
	if Acknowledge("", "c1") == nil {
		t.Error("no ticket, taken")
	}
}
