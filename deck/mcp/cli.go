package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"time"
)

// The mcp-portal command (deck mcp-portal):
// signing in, the tools served, a tool called

const usage = "usage: deck mcp-portal login | tools | call <tool> [<arguments JSON>]"

// Main: mcp-portal's arguments run, what it prints on out, its complaints
// on errs; its exit status: 2 not configured or signed out (says why), 1
// a failure
//
// Its usage: deck help mcp-portal (help/text/mcp-portal.txt)
func Main(args []string, out, errs io.Writer) int {
	ctx := context.Background()
	var err error
	switch {
	case len(args) == 1 && args[0] == "login":
		err = Login(ctx, errs)
	case len(args) == 1 && args[0] == "tools":
		var tools []byte
		if tools, err = Tools(ctx); err == nil {
			fmt.Fprintf(out, "%s\n", tools)
		}
	case (len(args) == 2 || len(args) == 3) && args[0] == "call":
		arguments := map[string]any{}
		if len(args) == 3 {
			if json.Unmarshal([]byte(args[2]), &arguments) != nil {
				err = failed("not a JSON object: %s", args[2])
				break
			}
		}
		var text string
		if text, err = Call(ctx, args[1], arguments); err == nil {
			fmt.Fprintln(out, text)
		}
	default:
		fmt.Fprintln(errs, "mcp-portal: "+usage)
		return 2
	}
	if err != nil {
		var f *failure
		if !errors.As(err, &f) {
			err = &failure{why: err.Error()}
		}
		fmt.Fprintln(errs, err)
		if errors.Is(err, ErrUnconfigured) {
			return 2
		}
		return 1
	}
	return 0
}

// Tools: the tools served (their name, description, input schema), as
// JSON, in a session of their own
func Tools(ctx context.Context) ([]byte, error) {
	u, err := portal()
	if err != nil {
		return nil, err
	}
	token, err := access(ctx, u)
	if err != nil {
		return nil, err
	}
	s := &session{url: u, token: token}
	if _, err := s.send(ctx, "initialize", map[string]any{"protocolVersion": protocol, "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "mcp-portal", "version": "1"}}, false); err != nil {
		return nil, err
	}
	if _, err := s.send(ctx, "notifications/initialized", nil, true); err != nil {
		return nil, err
	}
	type tool struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Input       json.RawMessage `json:"input"`
	}
	all := []tool{}
	cursor := ""
	for {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		result, err := s.send(ctx, "tools/list", params, false)
		if err != nil {
			return nil, err
		}
		var page struct {
			Tools []struct {
				Name, Description string
				InputSchema       json.RawMessage `json:"inputSchema"`
			}
			NextCursor string `json:"nextCursor"`
		}
		if err := json.Unmarshal(result, &page); err != nil {
			return nil, failed("tools/list: %v", err)
		}
		for _, t := range page.Tools {
			all = append(all, tool{t.Name, t.Description, cmpRaw(t.InputSchema)})
		}
		if cursor = page.NextCursor; cursor == "" {
			return json.Marshal(all)
		}
	}
}

func cmpRaw(r json.RawMessage) json.RawMessage {
	if len(r) == 0 {
		return json.RawMessage("{}")
	}
	return r
}

// Where the browser comes back to, as registered (fixed: the registration
// holds it)
const (
	port     = 33418
	redirect = "http://127.0.0.1:33418/callback"
)

// metadata: the authorization server's endpoints, as the portal tells them
type metadata struct {
	Registration  string `json:"registration_endpoint"`
	Authorization string `json:"authorization_endpoint"`
	Token         string `json:"token_endpoint"`
}

func metadataOf(ctx context.Context, mcp string) (*metadata, error) {
	base, err := url.Parse(mcp)
	if err != nil {
		return nil, err
	}
	origin := base.Scheme + "://" + base.Host
	server := origin
	status, _, body, err := request(ctx, origin+"/.well-known/oauth-protected-resource"+base.Path, nil, nil, false)
	if err != nil {
		return nil, err
	}
	if status == 200 {
		var r struct {
			AuthorizationServers []string `json:"authorization_servers"`
		}
		if json.Unmarshal([]byte(body), &r) == nil && len(r.AuthorizationServers) > 0 {
			server = r.AuthorizationServers[0]
		}
	}
	status, _, body, err = request(ctx, trimSlash(server)+"/.well-known/oauth-authorization-server", nil, nil, false)
	if err != nil {
		return nil, err
	}
	var m metadata
	if status != 200 || json.Unmarshal([]byte(body), &m) != nil {
		return nil, failed("no OAuth metadata at %s (%d)", server, status)
	}
	return &m, nil
}

func trimSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

// token: n random bytes, base64url (Python's secrets.token_urlsafe)
func token(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Login: signed in, in the browser (the client registered with the portal
// first, once: OAuth dynamic registration, a public client with PKCE), the
// tokens kept; errs told the page and the outcome. deck's L too (see
// signin.go)
func Login(ctx context.Context, errs io.Writer) error {
	u, err := portal()
	if err != nil {
		return err
	}
	meta, err := metadataOf(ctx, u)
	if err != nil {
		return err
	}
	file := filepath.Join(state(), "auth.json")
	auth := load(file)
	if str(auth["portal"]) != u || str(auth["client_id"]) == "" {
		status, _, body, err := request(ctx, meta.Registration, map[string]any{
			"client_name": "mcp-portal (dotfiles scripts)", "redirect_uris": []string{redirect},
			"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
			"token_endpoint_auth_method": "none"}, nil, false)
		if err != nil {
			return err
		}
		var r struct {
			ClientID string `json:"client_id"`
		}
		if (status != 200 && status != 201) || json.Unmarshal([]byte(body), &r) != nil || r.ClientID == "" {
			return failed("the portal refused to register this client (%d): %s", status, cut(body, 200))
		}
		auth = map[string]any{"portal": u, "client_id": r.ClientID}
	}
	verifier := token(48)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	st := token(16)
	page := meta.Authorization + "?" + url.Values{"response_type": {"code"}, "client_id": {str(auth["client_id"])},
		"redirect_uri": {redirect}, "code_challenge": {challenge}, "code_challenge_method": {"S256"}, "state": {st},
		"resource": {u}}.Encode()
	// The browser's answer, on the callback (5 minutes at most)
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return failed("can't listen for the browser: %v", err)
	}
	got := make(chan url.Values, 1)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/callback" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, "Signed in: back to the terminal.\n")
		select {
		case got <- r.URL.Query():
		default:
		}
	})}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	fmt.Fprintf(errs, "Signing in: %s\n", page)
	_ = exec.Command("xdg-open", page).Start()
	var q url.Values
	select {
	case q = <-got:
	case <-time.After(300 * time.Second):
	}
	if q.Get("state") != st || q.Get("code") == "" {
		why := q.Get("error_description")
		if why == "" {
			why = q.Get("error")
		}
		if why == "" {
			why = "no answer"
		}
		return failed("not signed in: %s", why)
	}
	status, _, body, err := request(ctx, meta.Token, map[string]string{"grant_type": "authorization_code", "code": q.Get("code"),
		"redirect_uri": redirect, "client_id": str(auth["client_id"]), "code_verifier": verifier, "resource": u}, nil, true)
	if err != nil {
		return err
	}
	if status != 200 {
		return failed("no token (%d): %s", status, cut(body, 200))
	}
	if err := keepTokens(auth, body, file); err != nil {
		return err
	}
	fmt.Fprintln(errs, "Signed in")
	return nil
}

// keepTokens: auth, with the token endpoint's answer, kept in file
func keepTokens(auth map[string]any, answer, file string) error {
	var t struct {
		AccessToken  string          `json:"access_token"`
		RefreshToken string          `json:"refresh_token"`
		ExpiresIn    json.RawMessage `json:"expires_in"`
	}
	if err := json.Unmarshal([]byte(answer), &t); err != nil || t.AccessToken == "" {
		return failed("no token in the answer")
	}
	auth["access_token"] = t.AccessToken
	if t.RefreshToken != "" {
		auth["refresh_token"] = t.RefreshToken
	}
	auth["expires_at"] = float64(time.Now().UnixNano())/1e9 + expiresIn(t.ExpiresIn) - 60
	return save(auth, file)
}

// expiresIn: a token's lifetime, in seconds, as told (a number, or one in
// a string; none: an hour)
func expiresIn(raw json.RawMessage) float64 {
	var n float64
	if json.Unmarshal(raw, &n) != nil || n == 0 {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			_, _ = fmt.Sscan(s, &n)
		}
	}
	if n == 0 {
		n = 3600
	}
	return n
}
