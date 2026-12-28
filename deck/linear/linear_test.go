package linear

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sent: each call as "tool <args as JSON>", answered with answer.
func sent(t *testing.T, answer string) *[]string {
	t.Helper()
	var calls []string
	was := Call
	Call = func(_ context.Context, tool string, args any) (string, error) {
		b, _ := json.Marshal(args)
		calls = append(calls, tool+" "+string(b))
		return answer, nil
	}
	t.Cleanup(func() { Call = was })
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
	if _, err := Describe(context.Background(), "ABC-1", `{"description": "New"}`, was); err != nil || len(*calls) != 2 || !strings.Contains((*calls)[1], "UpdateIssue") {
		t.Errorf("%v %q", err, *calls)
	}
	if _, err := Describe(context.Background(), "ABC-1", `{"description": "New"}`, "Else"); err == nil || len(*calls) != 3 {
		t.Errorf("changed since: %v %q", err, *calls)
	}
}
