package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
)

// to: a transport sending every request to srv, whatever its host
type to struct{ srv *httptest.Server }

func (t to) RoundTrip(r *http.Request) (*http.Response, error) {
	u, _ := url.Parse(t.srv.URL)
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = u.Scheme, u.Host
	return http.DefaultTransport.RoundTrip(r)
}

// fake: a client on a fake GitHub (handler), signed in as a token of its
// own (never gh's)
func fake(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c, err := New(api.ClientOptions{Host: "github.com", AuthToken: "t0ken", Transport: to{srv}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A query: its variables sent, the token, its data decoded; GitHub's
// errors: failing it, the data decoded still
func TestQuery(t *testing.T) {
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		var got struct {
			Query     string
			Variables map[string]any
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		if r.URL.Path != "/graphql" || r.Header.Get("Authorization") != "token t0ken" {
			t.Errorf("%s, %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		if got.Variables["n"] == float64(2) {
			fmt.Fprint(w, `{"data": {"viewer": {"login": "me"}}, "errors": [{"message": "Could not resolve to a node"}]}`)
			return
		}
		fmt.Fprintf(w, `{"data": {"viewer": {"login": %q}}}`, got.Query)
	})
	var out struct{ Viewer struct{ Login string } }
	if err := c.Query(context.Background(), "q", map[string]any{"n": 1}, &out); err != nil || out.Viewer.Login != "q" {
		t.Fatalf("%v, %+v", err, out)
	}
	err := c.Query(context.Background(), "q", map[string]any{"n": 2}, &out)
	if err == nil || out.Viewer.Login != "me" || Why(err) != "GraphQL: Could not resolve to a node" {
		t.Errorf("%v (%q), %+v", err, Why(err), out)
	}
}

// A REST call: its body as JSON, its answer decoded
func TestREST(t *testing.T) {
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.Path != "/repos/o/r/issues/1/comments" || string(body) != `{"body":"hi"}` {
			t.Errorf("%s %s %s", r.Method, r.URL.Path, body)
		}
		fmt.Fprint(w, `{"id": 7}`)
	})
	var out struct{ ID int }
	if err := c.REST(context.Background(), "POST", "repos/o/r/issues/1/comments", map[string]string{"body": "hi"}, &out); err != nil || out.ID != 7 {
		t.Errorf("%v, %+v", err, out)
	}
}

// Why: as the trackers say it (github_why)
func TestWhy(t *testing.T) {
	status := func(code int, headers map[string]string, message string) error {
		c := fake(t, func(w http.ResponseWriter, r *http.Request) {
			for k, v := range headers {
				w.Header().Set(k, v)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			fmt.Fprintf(w, `{"message": %q}`, message)
		})
		return c.REST(context.Background(), "GET", "user", nil, nil)
	}
	reset := time.Date(2026, 12, 17, 14, 32, 0, 0, time.Local)
	for _, c := range []struct {
		err  error
		want string
	}{
		{status(401, nil, "Bad credentials"), "signed out · run gh auth login"},
		{status(403, map[string]string{"X-Ratelimit-Remaining": "0", "X-Ratelimit-Reset": fmt.Sprint(reset.Unix())}, "API rate limit exceeded"),
			"rate limited until 14:32"},
		{status(429, nil, "secondary rate limit"), "rate limited · retrying"},
		{ErrSignedOut, "signed out · run gh auth login"},
		{fmt.Errorf("asking: %w", context.DeadlineExceeded), "timed out · retrying"},
		{&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}, "offline · retrying"},
		{&net.DNSError{Err: "no such host", Name: "api.github.com"}, "offline · retrying"},
		{errors.New("first\nsecond"), "first"},
	} {
		if got := Why(c.err); got != c.want {
			t.Errorf("%v: %q, want %q", c.err, got, c.want)
		}
	}
	if got := Why(status(404, nil, "Not Found")); !strings.HasPrefix(got, "HTTP 404: Not Found (") {
		t.Errorf("not found: %q", got)
	}
	if Why(nil) != "" {
		t.Error("nil: said something")
	}
}

// A call past its time: timed out
func TestTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer srv.Close()
	c, err := New(api.ClientOptions{Host: "github.com", AuthToken: "t", Transport: to{srv}, Timeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	err = c.REST(context.Background(), "GET", "user", nil, nil)
	if Why(err) != "timed out · retrying" {
		t.Errorf("%v: %q", err, Why(err))
	}
	if !strings.Contains(fmt.Sprint(err), "Timeout") && !strings.Contains(fmt.Sprint(err), "deadline") {
		t.Logf("(%v)", err)
	}
}
