package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type portalSays struct {
	sessions   []string
	stream     bool     // its answers as event streams
	result     string   // tools/call's
	status     int      // tools/call's status, when not 200
	calls      []string // what it was asked: method (session, token)
	refreshed  bool
	newSession string
}

// fakePortal: a portal (on TLS) answering as says tells, deck's
// settings and mcp-portal's state of their own
func fakePortal(t *testing.T, says *portalSays) string {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource/mcp":
			http.NotFound(w, r)
		case "/.well-known/oauth-authorization-server":
			fmt.Fprintf(w, `{"token_endpoint": "https://%s/token"}`, r.Host)
		case "/token":
			_ = r.ParseForm()
			if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "r1" || r.Form.Get("client_id") != "c1" {
				t.Errorf("%v", r.Form)
			}
			says.refreshed = true
			fmt.Fprint(w, `{"access_token": "a2", "refresh_token": "r2", "expires_in": 600}`)
		case "/mcp":
			var m struct {
				Method string
				ID     *int64
			}
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &m)
			session := r.Header.Get("Mcp-Session-Id")
			says.calls = append(says.calls, fmt.Sprintf("%s (%s, %s)", m.Method, session, r.Header.Get("Authorization")))
			if r.Header.Get("User-Agent") != userAgent || r.Header.Get("MCP-Protocol-Version") != protocol {
				t.Errorf("%q %q", r.Header.Get("User-Agent"), r.Header.Get("MCP-Protocol-Version"))
			}
			if r.Header.Get("Authorization") == "Bearer revoked" {
				w.WriteHeader(401)
				return
			}
			result := `{}`
			switch m.Method {
			case "initialize":
				w.Header().Set("Mcp-Session-Id", says.newSession)
				says.sessions = append(says.sessions, says.newSession)
			case "notifications/initialized":
				w.WriteHeader(202)
				return
			default:
				known := false
				for _, s := range says.sessions {
					known = known || s == session
				}
				if !known {
					http.NotFound(w, r)
					return
				}
				if says.status != 0 {
					w.WriteHeader(says.status)
					fmt.Fprint(w, "busy")
					return
				}
				result = says.result
			}
			answer := fmt.Sprintf(`{"jsonrpc": "2.0", "id": %d, "result": %s}`, *m.ID, result)
			if says.stream {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\": \"2.0\", \"method\": \"notifications/progress\"}\n\nevent: message\ndata: %s\n\n", answer)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, answer)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	was := client
	client = srv.Client()
	t.Cleanup(func() { client = was })
	cfg, st := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_STATE_HOME", st)
	_ = os.MkdirAll(cfg+"/deck", 0o755)
	_ = os.WriteFile(cfg+"/deck/settings.json", []byte(`{"linear": {"mcp": "`+srv.URL+`/mcp"}}`), 0o600)
	return srv.URL + "/mcp"
}

func signedIn(t *testing.T, url, token string, expires time.Time) {
	t.Helper()
	if err := save(map[string]any{"portal": url, "client_id": "c1", "access_token": token, "refresh_token": "r1",
		"expires_at": float64(expires.Unix())}, filepath.Join(state(), "auth.json")); err != nil {
		t.Fatal(err)
	}
}

func keepSessions(t *testing.T, url, id string) {
	for slot := range Slots {
		if err := save(map[string]string{"portal": url, "id": id}, filepath.Join(state(), fmt.Sprintf("session.%d.json", slot))); err != nil {
			t.Fatal(err)
		}
	}
}

func openPortal(t *testing.T, says *portalSays, session string) string {
	t.Helper()
	url := fakePortal(t, says)
	signedIn(t, url, "a1", time.Now().Add(time.Hour))
	keepSessions(t, url, session)
	return url
}

// A call in the session kept; one expired: another opened, kept, the call
// made again
func TestCall(t *testing.T) {
	says := &portalSays{sessions: []string{"s1"}, result: `{"content": [{"type": "text", "text": "one"}, {"type": "image"}, {"type": "text", "text": "two"}]}`}
	url := openPortal(t, says, "s1")
	ctx := context.Background()
	if out, err := Call(ctx, "tool", map[string]string{"code": "x"}); err != nil || out != "one\ntwo" {
		t.Errorf("%q %v", out, err)
	}
	keepSessions(t, url, "gone")
	says.newSession, says.stream = "s2", true
	if out, err := Call(ctx, "tool", nil); err != nil || out != "one\ntwo" {
		t.Errorf("%q %v", out, err)
	}
	want := []string{"tools/call (s1, Bearer a1)", "tools/call (gone, Bearer a1)", "initialize (, Bearer a1)",
		"notifications/initialized (s2, Bearer a1)", "tools/call (s2, Bearer a1)"}
	if strings.Join(says.calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("%q", says.calls)
	}
	kept := 0
	for slot := range Slots {
		if load(filepath.Join(state(), fmt.Sprintf("session.%d.json", slot)))["id"] == "s2" {
			kept++
		}
	}
	if kept != 1 {
		t.Errorf("s2 kept in %d slots", kept)
	}
}

// A token expired: refreshed (the portal's metadata telling where), kept
func TestRefresh(t *testing.T) {
	says := &portalSays{newSession: "s1", result: `{"content": [], "structuredContent": {"a": 1}}`}
	url := fakePortal(t, says)
	signedIn(t, url, "a1", time.Now().Add(-time.Minute))
	if out, err := Call(context.Background(), "tool", nil); err != nil || out != `{"a": 1}` {
		t.Errorf("%q %v", out, err)
	}
	auth := load(filepath.Join(state(), "auth.json"))
	if !says.refreshed || auth["access_token"] != "a2" || auth["refresh_token"] != "r2" || auth["client_id"] != "c1" ||
		auth["expires_at"].(float64) < float64(time.Now().Add(500*time.Second).Unix()) {
		t.Errorf("%v %v", says.refreshed, auth)
	}
	if info, _ := os.Stat(filepath.Join(state(), "auth.json")); info.Mode().Perm() != 0o600 {
		t.Errorf("%v", info.Mode())
	}
	if !strings.HasSuffix(says.calls[len(says.calls)-1], "Bearer a2)") {
		t.Errorf("%q", says.calls)
	}
}

// Several at once, as the trackers run: refreshed once, the portal taking a
// refresh token no more than that
func TestRefreshOnce(t *testing.T) {
	url := fakePortal(t, &portalSays{})
	var refreshes atomic.Int32
	inner := client.Transport
	client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/token" {
			time.Sleep(50 * time.Millisecond)
			if refreshes.Add(1) > 1 {
				return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(`{"error": "invalid_grant"}`)), Request: r}, nil
			}
		}
		return inner.RoundTrip(r)
	})
	signedIn(t, url, "a1", time.Now().Add(-time.Minute))
	var all sync.WaitGroup
	for range 5 {
		all.Add(1)
		go func() {
			defer all.Done()
			if token, err := access(context.Background(), url); token != "a2" || err != nil {
				t.Errorf("%q %v", token, err)
			}
		}()
	}
	all.Wait()
	if n := refreshes.Load(); n != 1 {
		t.Errorf("refreshed %d times", n)
	}
}

func TestFailures(t *testing.T) {
	says := &portalSays{sessions: []string{"s1"}, result: `{"isError": true, "content": [{"type": "text", "text": "no such ticket"}]}`}
	url := openPortal(t, says, "s1")
	ctx := context.Background()
	if _, err := Call(ctx, "tool", nil); err == nil || err.Error() != "mcp-portal: no such ticket" || errors.Is(err, ErrUnconfigured) {
		t.Errorf("%v", err)
	}
	says.status = 503
	if _, err := Call(ctx, "tool", nil); err == nil || err.Error() != "mcp-portal: tools/call: 503 busy" {
		t.Errorf("%v", err)
	}
	signedIn(t, url, "revoked", time.Now().Add(time.Hour))
	if _, err := Call(ctx, "tool", nil); err == nil || err.Error() != "mcp-portal: signed out: run deck mcp-portal login" || !errors.Is(err, ErrUnconfigured) {
		t.Errorf("%v", err)
	}
	signedIn(t, "https://elsewhere/mcp", "a1", time.Now().Add(time.Hour))
	if _, err := Call(ctx, "tool", nil); err == nil || err.Error() != "mcp-portal: not signed in: run deck mcp-portal login" {
		t.Errorf("%v", err)
	}
	_ = os.WriteFile(os.Getenv("XDG_CONFIG_HOME")+"/deck/settings.json", []byte(`{"linear": {"mcp": "http://plain"}}`), 0o600)
	if _, err := Call(ctx, "tool", nil); err == nil || !strings.HasPrefix(err.Error(), "mcp-portal: invalid mcp in ") {
		t.Errorf("%v", err)
	}
}

// Slots: calls at once, each in a slot of its own while some are free
func TestSlots(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	var held []*session
	for range Slots {
		s := &session{}
		if err := s.take(); err != nil {
			t.Fatal(err)
		}
		held = append(held, s)
	}
	seen := map[int]bool{}
	for _, s := range held {
		seen[s.slot] = true
	}
	if len(seen) != Slots {
		t.Errorf("%d slots for %d calls", len(seen), Slots)
	}
	done := make(chan int)
	go func() {
		s := &session{}
		_ = s.take()
		done <- s.slot
		s.release()
	}()
	select {
	case <-done:
		t.Error("a slot taken, all of them busy")
	case <-time.After(100 * time.Millisecond):
	}
	for _, s := range held {
		s.release()
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("still waiting, the slots freed")
	}
	for _, s := range held {
		s.release()
	}
}

// tools: the portal's tools/list, page after page
func TestTools(t *testing.T) {
	says := &portalSays{newSession: "s9"}
	url := fakePortal(t, says)
	signedIn(t, url, "a1", time.Now().Add(time.Hour))
	pages := map[string]string{"": `{"tools": [{"name": "a", "description": "A", "inputSchema": {"type": "object"}}], "nextCursor": "p2"}`,
		"p2": `{"tools": [{"name": "b"}]}`}
	was := client
	client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		var m struct {
			Method string
			ID     int64
			Params struct{ Cursor string }
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &m)
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		if m.Method != "tools/list" {
			return was.Transport.RoundTrip(r)
		}
		answer := fmt.Sprintf(`{"jsonrpc": "2.0", "id": %d, "result": %s}`, m.ID, pages[m.Params.Cursor])
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(answer)), Request: r}, nil
	})}
	var out, errs strings.Builder
	if code := Main([]string{"tools"}, &out, &errs); code != 0 ||
		out.String() != `[{"name":"a","description":"A","input":{"type":"object"}},{"name":"b","description":"","input":{}}]`+"\n" {
		t.Errorf("%d %q %q", code, out.String(), errs.String())
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMain(t *testing.T) {
	says := &portalSays{sessions: []string{"s1"}, result: `{"content": [{"type": "text", "text": "{\"ok\": true}"}]}`}
	openPortal(t, says, "s1")
	for _, c := range []struct {
		args       []string
		code       int
		out, errs  string
		configured bool
	}{
		{[]string{"call", "tool", `{"code": "x"}`}, 0, "{\"ok\": true}\n", "", true},
		{[]string{"call", "tool", `nope`}, 1, "", "mcp-portal: not a JSON object: nope\n", true},
		{[]string{"what"}, 2, "", "mcp-portal: " + usage + "\n", true},
		{[]string{"call", "tool"}, 2, "", "mcp-portal: missing mcp in ", false},
	} {
		if !c.configured {
			_ = os.WriteFile(os.Getenv("XDG_CONFIG_HOME")+"/deck/settings.json", []byte(`{}`), 0o600)
		}
		var out, errs strings.Builder
		code := Main(c.args, &out, &errs)
		if code != c.code || out.String() != c.out || !strings.HasPrefix(errs.String(), c.errs) {
			t.Errorf("%q: %d %q %q", c.args, code, out.String(), errs.String())
		}
	}
}

// xdg-open answers the callback as a browser would, the portal having said
// yes
func TestLogin(t *testing.T) {
	says := &portalSays{}
	url := fakePortal(t, says)
	was := client
	var registered, exchanged map[string]any
	client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		answer := ""
		switch r.URL.Path {
		case "/.well-known/oauth-authorization-server":
			answer = `{"registration_endpoint": "https://portal/register", "authorization_endpoint": "https://portal/authorize",
			  "token_endpoint": "https://portal/token"}`
		case "/register":
			_ = json.NewDecoder(r.Body).Decode(&registered)
			answer = `{"client_id": "c7"}`
		case "/token":
			_ = r.ParseForm()
			exchanged = map[string]any{}
			for k := range r.Form {
				exchanged[k] = r.Form.Get(k)
			}
			answer = `{"access_token": "a7", "refresh_token": "r7", "expires_in": "3600"}`
		default:
			return was.Transport.RoundTrip(r)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(answer)), Request: r, Header: http.Header{}}, nil
	})}
	bin := t.TempDir()
	// (the page's state handed back, as the portal would, with a code)
	_ = os.WriteFile(bin+"/xdg-open", []byte(`#!/bin/bash
state=$(printf '%s' "$1" | sed 's/.*[?&]state=\([^&]*\).*/\1/')
sleep 0.2; curl -s "http://127.0.0.1:33418/callback?code=C1&state=$state" >/dev/null
`), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	var out, errs strings.Builder
	if code := Main([]string{"login"}, &out, &errs); code != 0 {
		t.Fatalf("%d %q", code, errs.String())
	}
	auth := load(filepath.Join(state(), "auth.json"))
	if auth["portal"] != url || auth["client_id"] != "c7" || auth["access_token"] != "a7" || auth["refresh_token"] != "r7" {
		t.Errorf("%v", auth)
	}
	if registered["token_endpoint_auth_method"] != "none" || exchanged["code"] != "C1" || exchanged["client_id"] != "c7" ||
		exchanged["grant_type"] != "authorization_code" || len(exchanged["code_verifier"].(string)) != 64 || exchanged["resource"] != url {
		t.Errorf("%v %v", registered, exchanged)
	}
	if !strings.HasPrefix(errs.String(), "Signing in: https://portal/authorize?") || !strings.HasSuffix(errs.String(), "Signed in\n") {
		t.Errorf("%q", errs.String())
	}
}
