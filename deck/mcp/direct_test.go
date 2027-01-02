package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeLinear: Linear's own server, its tools answering as answer tells;
// signed in there
func fakeLinear(t *testing.T, answer func(tool, args string) (text string, ok bool)) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m struct {
			Method string
			ID     *int64
			Params struct {
				Name      string
				Arguments json.RawMessage
			}
		}
		_ = json.NewDecoder(r.Body).Decode(&m)
		if r.Header.Get("Authorization") != "Bearer a1" {
			w.WriteHeader(401)
			return
		}
		result := any(map[string]any{})
		if m.Method == "initialize" {
			t.Error("a session opened: it keeps none")
		}
		if m.Method == "tools/call" {
			text, ok := answer(m.Params.Name, string(m.Params.Arguments))
			told := map[string]any{"content": []any{map[string]string{"type": "text", "text": text}}, "isError": !ok}
			if ok {
				told["content"] = []any{map[string]string{"type": "text", "text": "tool: for a model to read"}}
				told["structuredContent"] = json.RawMessage(text)
			}
			result = told
		} else if m.ID == nil {
			w.WriteHeader(202)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
	}))
	client0, host0 := client, directHost
	client, directHost = srv.Client(), strings.TrimPrefix(srv.URL, "https://")
	t.Cleanup(func() { srv.Close(); client, directHost = client0, host0 })
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	_ = os.MkdirAll(cfg+"/deck", 0o755)
	_ = os.WriteFile(cfg+"/deck/settings.json", []byte(`{"linear": {"mcp": "`+srv.URL+`/mcp"}}`), 0o600)
	signedIn(t, srv.URL+"/mcp", "a1", time.Now().Add(time.Hour))
}

func run(code string) (string, error) {
	return Call(context.Background(), codemode, map[string]string{"code": code})
}

// The code run here, its tools called on Linear by their own names, several at
// once; told as the portal does
func TestDirect(t *testing.T) {
	var mu sync.Mutex
	met, both := 0, make(chan struct{})
	fakeLinear(t, func(tool, args string) (string, bool) {
		switch tool {
		case "Meet": // answered once two are there
			mu.Lock()
			if met++; met == 2 {
				close(both)
			}
			mu.Unlock()
			select {
			case <-both:
			case <-time.After(5 * time.Second):
				return "alone", false
			}
		case "Fail":
			return "no such thing", false
		case "Long":
			return `{"text": "` + strings.Repeat("é", 200000) + `"}`, true
		}
		return fmt.Sprintf(`{"tool": %q, "args": %s}`, tool, args), true
	})
	for _, c := range []struct{ code, want, err string }{
		{`async () => {
			const ask = async (tool, args) => await codemode['linear_mcp_server_' + tool](args);
			const all = await Promise.all([ask('Meet', {n: 1}), ask('Meet', {n: 2})]);
			return all.map(r => [r.tool, r.args.n]);
		}`, `[["Meet",1],["Meet",2]]`, ""},
		{`async () => "as\nis"`, "as\nis", ""},
		{`async () => {}`, "", ""},
		{`async () => (await codemode.linear_mcp_server_Long({})).text.length`, "200000", ""},
		{`async () => await codemode.linear_mcp_server_Fail({}).catch(e => e.message)`, "no such thing", ""},
		{`async () => await codemode.linear_mcp_server_Fail({})`, "", "mcp-portal: Error: no such thing"},
		{`async () => { throw new Error('no ticket X-1') }`, "", "mcp-portal: Error: no ticket X-1"},
		{`async () => {{`, "", "SyntaxError"},
		{`async () => process.exit(3)`, "", "mcp-portal: node: "},
	} {
		out, err := run(c.code)
		if out != c.want || (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %.200q %v", c.code, out, err)
		}
	}
}

// Signed out: told so, however the code puts it; no node: what's missing
func TestDirectUnconfigured(t *testing.T) {
	fakeLinear(t, func(string, string) (string, bool) { return "{}", true })
	u, _ := portal()
	signedIn(t, u, "revoked", time.Now().Add(time.Hour))
	if _, err := run(`async () => { try { await codemode.linear_mcp_server_A({}) } catch { throw new Error('hidden') } }`); !errors.Is(err, ErrUnconfigured) || !strings.Contains(err.Error(), "signed out") {
		t.Errorf("signed out: %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := run(`async () => 1`); !errors.Is(err, ErrUnconfigured) || !strings.Contains(err.Error(), "node") {
		t.Errorf("no node: %v", err)
	}
}
