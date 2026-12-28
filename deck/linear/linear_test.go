package linear

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sent: each call as "tool <args as JSON>", answered with answer.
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

// Each asks the portal word for word what the old script asked (testdata
// recorded from it).
func TestPortalCalls(t *testing.T) {
	home(t)
	ctx := context.Background()
	text := "Quote \"this\", it's <b>\\n</b>\ttab\nline, $HOME `x` ${y}"
	for i, c := range []struct {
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
		want := golden(t, fmt.Sprintf("%d-%s", i, c.fn))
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
			t.Errorf("%s %q: %s\n%s\nwant: %s\n%s", c.fn, c.args, gt, g.Code, wt, w.Code)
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

// Acknowledge: the latest 200 kept.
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
	want := strings.Join(append(lines[6:], "ABC-7\tc1"), "\n") + "\n" // its line added, the oldest 6 gone
	if err := Acknowledge("ABC-7", "c1"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(file)
	if string(got) != want || strings.Count(string(got), "\n") != 200 {
		t.Errorf("%d lines:\n%s", strings.Count(string(got), "\n"), got)
	}
	if Acknowledge("", "c1") == nil {
		t.Error("no ticket, taken")
	}
}

// golden: testdata/<name>.golden, what the old shell version gave.
func golden(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name+".golden"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A long answer comes packed; one cut off is told, not taken for one that
// makes no sense
func TestLongAnswer(t *testing.T) {
	text := strings.Repeat(`{"title": "Déclarer <b>"}`+"\n", 3000)
	var zipped bytes.Buffer
	z := gzip.NewWriter(&zipped)
	_, _ = z.Write([]byte(text))
	_ = z.Close()
	whole := packed + base64.StdEncoding.EncodeToString(zipped.Bytes())
	advice := "\n" + cutOff + "Response was ~7,510 tokens. Use more specific code to filter results."
	for name, c := range map[string]struct {
		answer, want string
		fails        bool
	}{
		"packed":           {whole, text, false},
		"short":            {`{"a":1}`, `{"a":1}`, false},
		"cut off":          {`{"title": "annotate operatio` + advice, "", true},
		"packed, cut off":  {whole[:len(whole)-40] + advice, "", true},
		"packed, broken":   {whole[:len(whole)-40], "", true},
		"told in its text": {"x" + cutOff + strings.Repeat("y", 400), "x" + cutOff + strings.Repeat("y", 400), false},
	} {
		sent(t, c.answer)
		if got, err := JS(context.Background(), "async () => 1"); got != c.want || (err != nil) != c.fails {
			t.Errorf("%s: %.80q %v", name, got, err)
		}
	}
}

// Refused once changed since; an uploaded file's link signed anew isn't a
// change
func TestDescribe(t *testing.T) {
	home(t)
	calls := sent(t, "Look: ![](https://uploads.linear.app/a/b?signature=new)\r\nthere\n")
	was := "Look: ![](https://uploads.linear.app/a/b?signature=old)\nthere"
	if _, err := Describe(context.Background(), "ABC-1", `{"description": "New"}`, was); err != nil || len(*calls) != 2 || !strings.Contains((*calls)[1], "save_issue") {
		t.Errorf("%v %q", err, *calls)
	}
	if _, err := Describe(context.Background(), "ABC-1", `{"description": "New"}`, "Else"); err == nil || len(*calls) != 3 {
		t.Errorf("changed since: %v %q", err, *calls)
	}
}
