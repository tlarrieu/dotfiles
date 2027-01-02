// Package mcp: a client of the MCP portal (an HTTP MCP server behind OAuth,
// deck's linear.mcp setting), in-process. It shares mcp-portal's state: its
// tokens and its MCP sessions, a call at a time in each slot.
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"deck/files"
	"deck/settings"
	"deck/source"
)

// Slots: the MCP sessions calls reuse, a call at a time in each (the portal
// runs 10 at most at once in a session).
const Slots = 16

const (
	timeout   = 60 * time.Second
	userAgent = "mcp-portal/1.0 (personal MCP client script)" // mcp-portal's: the same client
	protocol  = "2025-06-18"
)

func state() string { return filepath.Join(source.StateHome(), "mcp-portal") }

// ErrUnconfigured: not configured, or not signed in (mcp-portal: exit 2)
var ErrUnconfigured = errors.New("mcp-portal: not configured")

type failure struct {
	why          string
	unconfigured bool
}

func (f *failure) Error() string { return "mcp-portal: " + f.why }

func (f *failure) Is(target error) bool { return target == ErrUnconfigured && f.unconfigured }

func unconfigured(why string) error { return &failure{why, true} }

func failed(format string, args ...any) error { return &failure{why: fmt.Sprintf(format, args...)} }

// expired: the MCP session is gone (expired, or never was): open another
var expired = errors.New("session expired")

var client = &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment,
	ForceAttemptHTTP2: true, MaxIdleConnsPerHost: Slots, IdleConnTimeout: 5 * time.Minute, TLSHandshakeTimeout: 10 * time.Second}}

func portal() (string, error) {
	u := settings.Load().Linear.MCP
	if !strings.HasPrefix(u, "https://") {
		if u != "" {
			return "", unconfigured("invalid mcp in " + settings.Shown() + " (https://…/mcp)")
		}
		return "", unconfigured("missing mcp in " + settings.Shown())
	}
	return u, nil
}

func request(ctx context.Context, u string, data any, headers map[string]string, form bool) (int, http.Header, string, error) {
	var body io.Reader
	method := http.MethodGet
	h := http.Header{"User-Agent": {userAgent}}
	for k, v := range headers {
		h.Set(k, v)
	}
	if data != nil {
		method = http.MethodPost
		if form {
			v := url.Values{}
			for k, s := range data.(map[string]string) {
				v.Set(k, s)
			}
			body = strings.NewReader(v.Encode())
			h.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			b, err := json.Marshal(data)
			if err != nil {
				return 0, nil, "", err
			}
			body = bytes.NewReader(b)
			h.Set("Content-Type", "application/json")
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return 0, nil, "", err
	}
	req.Header = h
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, "", failed("could not reach the portal: %v", errors.Unwrap(err))
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(b), err
}

// load: a state file as JSON ({} unreadable).
func load(path string) map[string]any {
	out := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	if out == nil {
		out = map[string]any{}
	}
	return out
}

func save(v any, path string) error {
	if err := os.MkdirAll(state(), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return files.Write(path, b, 0o600)
}

func str(v any) string { s, _ := v.(string); return s }

// access: a token, refreshed once expired, one process at a time: the portal
// may take a refresh token only once
func access(ctx context.Context, mcp string) (string, error) {
	file := filepath.Join(state(), "auth.json")
	if token, _, err := valid(file, mcp); token != "" || err != nil {
		return token, err
	}
	var token string
	err := lockedAuth(func() error {
		var auth map[string]any
		var err error
		if token, auth, err = valid(file, mcp); token != "" || err != nil { // refreshed while we waited
			return err
		}
		token, err = refresh(ctx, mcp, auth, file)
		return err
	})
	return token, err
}

func lockedAuth(f func() error) error { return files.Locked(filepath.Join(state(), ".auth.lock"), f) }

// valid: the token kept; "": expired
func valid(file, mcp string) (token string, auth map[string]any, err error) {
	auth = load(file)
	if str(auth["portal"]) != mcp || str(auth["access_token"]) == "" {
		return "", nil, unconfigured("not signed in: run deck mcp-portal login")
	}
	if at, _ := auth["expires_at"].(float64); float64(time.Now().UnixNano())/1e9 < at {
		return str(auth["access_token"]), auth, nil
	}
	return "", auth, nil
}

func refresh(ctx context.Context, mcp string, auth map[string]any, file string) (string, error) {
	if str(auth["refresh_token"]) == "" {
		return "", unconfigured("signed out (no refresh token): run deck mcp-portal login")
	}
	meta, err := metadataOf(ctx, mcp)
	if err != nil {
		return "", err
	}
	status, _, body, err := request(ctx, meta.Token, map[string]string{"grant_type": "refresh_token",
		"refresh_token": str(auth["refresh_token"]), "client_id": str(auth["client_id"]), "resource": mcp}, nil, true)
	if err != nil {
		return "", err
	}
	if status != 200 {
		return "", unconfigured(fmt.Sprintf("signed out (%d): run deck mcp-portal login", status))
	}
	if err := keepTokens(auth, body, file); err != nil {
		return "", err
	}
	return str(auth["access_token"]), nil
}

type session struct {
	url, token, id string
	n              int64
	slot           int
	lock           *os.File
}

// take: a slot of Slots, locked till done: a free one, else (all busy) one
// at random, waited for.
func (s *session) take() error {
	if err := os.MkdirAll(state(), 0o755); err != nil {
		return err
	}
	order := rand.Perm(Slots)
	for _, wait := range []bool{false, true} {
		slots := order
		if wait {
			slots = order[:1]
		}
		for _, slot := range slots {
			f, err := os.OpenFile(filepath.Join(state(), fmt.Sprintf(".session.%d.lock", slot)), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return err
			}
			how := syscall.LOCK_EX
			if !wait {
				how |= syscall.LOCK_NB
			}
			if syscall.Flock(int(f.Fd()), how) != nil {
				f.Close()
				continue
			}
			s.slot, s.lock = slot, f
			return nil
		}
	}
	return failed("no session slot")
}

func (s *session) release() {
	if s.lock != nil {
		s.lock.Close()
	}
}

func (s *session) file() string {
	return filepath.Join(state(), fmt.Sprintf("session.%d.json", s.slot))
}

// send: notify: one answering nothing
func (s *session) send(ctx context.Context, method string, params any, notify bool) (json.RawMessage, error) {
	message := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		message["params"] = params
	}
	if !notify {
		s.n++
		message["id"] = s.n
	}
	headers := map[string]string{"Authorization": "Bearer " + s.token, "Accept": "application/json, text/event-stream",
		"MCP-Protocol-Version": protocol}
	if s.id != "" {
		headers["Mcp-Session-Id"] = s.id
	}
	status, h, body, err := request(ctx, s.url, message, headers, false)
	switch {
	case err != nil:
		return nil, err
	case status == 401:
		return nil, unconfigured("signed out: run deck mcp-portal login")
	case status == 404 && s.id != "":
		return nil, expired
	case status >= 400:
		return nil, failed("%s: %d %s", method, status, cut(body, 200))
	}
	if id := h.Get("Mcp-Session-Id"); id != "" {
		s.id = id
	}
	if notify {
		return nil, nil
	}
	// A JSON answer, or a stream of events: ours, the one with our id
	if t, _, _ := mime.ParseMediaType(h.Get("Content-Type")); t == "text/event-stream" {
		for _, line := range strings.Split(body, "\n") {
			data, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), "data:")
			if !ok {
				continue
			}
			var event struct{ ID json.Number }
			if json.Unmarshal([]byte(data), &event) == nil && event.ID.String() == strconv.FormatInt(s.n, 10) {
				body = data
				break
			}
		}
	}
	var answer struct {
		Result json.RawMessage
		Error  *struct{ Message string }
	}
	if err := json.Unmarshal([]byte(body), &answer); err != nil {
		return nil, failed("%s: %v", method, err)
	}
	if answer.Error != nil {
		return nil, failed("%s: %s", method, answer.Error.Message)
	}
	return answer.Result, nil
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func (s *session) open(ctx context.Context) error {
	if _, err := s.send(ctx, "initialize", map[string]any{"protocolVersion": protocol, "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "mcp-portal", "version": "1"}}, false); err != nil {
		return err
	}
	_, err := s.send(ctx, "notifications/initialized", nil, true)
	return err
}

func (s *session) renew(ctx context.Context) error {
	s.id = ""
	if err := s.open(ctx); err != nil {
		return err
	}
	if s.id != "" {
		return save(map[string]string{"portal": s.url, "id": s.id}, s.file())
	}
	return nil
}

// Call: a tool's answer, its texts a line each. Linear's own server has no
// codemode: run here (see direct.go)
func Call(ctx context.Context, tool string, arguments any) (string, error) {
	u, err := portal()
	if err != nil {
		return "", err
	}
	if tool == codemode && direct(u) {
		var code string
		switch a := arguments.(type) {
		case map[string]string:
			code = a["code"]
		case map[string]any:
			code = str(a["code"])
		}
		return execute(ctx, u, code)
	}
	a, err := callTool(ctx, u, tool, arguments)
	switch {
	case err != nil:
		return "", err
	case len(a.texts) > 0:
		return strings.Join(a.texts, "\n"), nil
	case len(a.structured) > 0:
		return string(a.structured), nil
	}
	return string(a.whole), nil
}

type answer struct {
	texts             []string
	structured, whole json.RawMessage
}

// callTool: once more in a new session, the kept one expired
func callTool(ctx context.Context, u, tool string, arguments any) (*answer, error) {
	token, err := access(ctx, u)
	if err != nil {
		return nil, err
	}
	s := &session{url: u, token: token, n: rand.Int64N(1 << 40)}
	if err := s.take(); err != nil {
		return nil, err
	}
	defer s.release()
	if kept := load(s.file()); str(kept["portal"]) == u && str(kept["id"]) != "" {
		s.id = str(kept["id"])
	} else if direct(u) { // (Linear's keeps no session: none to open)
	} else if err := s.renew(ctx); err != nil {
		return nil, err
	}
	params := map[string]any{"name": tool, "arguments": arguments}
	result, err := s.send(ctx, "tools/call", params, false)
	if errors.Is(err, expired) {
		if err = s.renew(ctx); err == nil {
			result, err = s.send(ctx, "tools/call", params, false)
		}
	}
	if err != nil {
		return nil, err
	}
	var r struct {
		Content []struct {
			Type, Text string
		}
		IsError           bool            `json:"isError"`
		StructuredContent json.RawMessage `json:"structuredContent"`
	}
	if err := json.Unmarshal(result, &r); err != nil {
		return nil, failed("tools/call: %v", err)
	}
	var texts []string
	for _, c := range r.Content {
		if c.Type == "text" {
			texts = append(texts, c.Text)
		}
	}
	if r.IsError {
		if len(texts) == 0 {
			return nil, failed("%s", result)
		}
		return nil, failed("%s", strings.Join(texts, "; "))
	}
	return &answer{texts, r.StructuredContent, result}, nil
}
