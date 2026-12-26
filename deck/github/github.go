// Package github: GitHub's API in-process, as gh is signed in (its token:
// gh's config, else gh auth token, once). Connections are kept open from
// call to call: no process and TLS handshake each.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/cli/go-gh/v2/pkg/auth"
)

const Timeout = 60 * time.Second

type Client struct {
	gql        *api.GraphQLClient
	rest, diff *api.RESTClient
}

// New: a client, given its options (tests: a Transport of their own, an
// AuthToken; the default host, github.com)
func New(opts api.ClientOptions) (*Client, error) {
	if opts.Timeout == 0 {
		opts.Timeout = Timeout
	}
	if opts.Host == "" {
		opts.Host, _ = auth.DefaultHost()
	}
	if opts.AuthToken == "" { // once for both clients: gh auth token, maybe
		if opts.AuthToken, _ = auth.TokenForHost(opts.Host); opts.AuthToken == "" {
			return nil, ErrSignedOut
		}
	}
	if opts.Transport == nil {
		opts.Transport = transport
	}
	opts.LogIgnoreEnv = true // GH_DEBUG: gh's, not deck's
	gql, err := api.NewGraphQLClient(opts)
	if err != nil {
		return nil, err
	}
	rest, err := api.NewRESTClient(opts)
	if err != nil {
		return nil, err
	}
	opts.Headers = map[string]string{"Accept": "application/vnd.github.v3.diff"}
	diff, err := api.NewRESTClient(opts)
	if err != nil {
		return nil, err
	}
	return &Client{gql, rest, diff}, nil
}

var ErrSignedOut = errors.New("gh: not signed in")

// transport: shared by every client: a call after another reuses a
// connection
var transport http.RoundTripper = &http.Transport{
	Proxy:               http.ProxyFromEnvironment,
	ForceAttemptHTTP2:   true,
	MaxIdleConnsPerHost: 8,
	IdleConnTimeout:     5 * time.Minute,
	TLSHandshakeTimeout: 10 * time.Second,
	DialContext:         (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
}

var (
	defaultMu     sync.Mutex
	defaultClient *Client // nil: to make (again)
	defaultMade   bool    // once tried already
)

// Default: kept, but once signed out: made again then, as I may have signed
// in since
func Default() (*Client, error) {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	if defaultClient != nil {
		return defaultClient, nil
	}
	opts := api.ClientOptions{Transport: watched{}}
	if defaultMade { // go-gh reads gh's config once: the token it had then
		opts.AuthToken = ghToken()
	}
	defaultMade = true
	c, err := New(opts)
	if err != nil {
		return nil, err
	}
	defaultClient = c
	return c, nil
}

// ghToken: gh's, as of now; "": signed out
func ghToken() string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	host, _ := auth.DefaultHost()
	out, _ := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname", host).Output()
	return strings.TrimSpace(string(out))
}

// watched: transport; a token refused has the default client made again
type watched struct{}

func (watched) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := transport.RoundTrip(r)
	if err == nil && resp.StatusCode == http.StatusUnauthorized {
		defaultMu.Lock()
		defaultClient = nil
		defaultMu.Unlock()
	}
	return resp, err
}

// Query: GitHub's errors (a node not found, say) fail it, out filled as far
// as the data went
func (c *Client) Query(ctx context.Context, query string, vars map[string]any, out any) error {
	return c.gql.DoWithContext(ctx, query, vars, out)
}

// REST: a REST call (path: repos/o/r/pulls/1, say), body sent as JSON
// (nil: none), its answer decoded into out (nil: dropped)
func (c *Client) REST(ctx context.Context, method, path string, body, out any) error {
	var sent io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		sent = bytes.NewReader(data)
	}
	return c.rest.DoWithContext(ctx, method, path, sent, out)
}

// Text: GitHub's redirect followed
func (c *Client) Text(ctx context.Context, path string) (string, error) {
	return text(c.rest.RequestWithContext(ctx, http.MethodGet, path, nil))
}

func text(resp *http.Response, err error) (string, error) {
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

// Why: what happened, what to do about it, else its first line
func Why(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, ErrSignedOut) {
		return "signed out · run gh auth login"
	}
	var h *api.HTTPError
	if errors.As(err, &h) {
		switch {
		case h.StatusCode == http.StatusUnauthorized:
			return "signed out · run gh auth login"
		case (h.StatusCode == http.StatusForbidden || h.StatusCode == http.StatusTooManyRequests) &&
			(h.Headers.Get("X-Ratelimit-Remaining") == "0" || strings.Contains(strings.ToLower(h.Message), "rate limit")):
			if reset, err := strconv.ParseInt(h.Headers.Get("X-Ratelimit-Reset"), 10, 64); err == nil {
				return "rate limited until " + time.Unix(reset, 0).Format("15:04")
			}
			return "rate limited · retrying"
		}
	}
	var dns *net.DNSError
	var op *net.OpError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
		return "timed out · retrying"
	case errors.As(err, &dns) || errors.As(err, &op):
		return "offline · retrying"
	}
	line, _, _ := strings.Cut(strings.TrimSpace(err.Error()), "\n")
	return line
}

func isTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}

// RateLimitReset: the latest of those exhausted; none (or unknown): zero
func (c *Client) RateLimitReset(ctx context.Context) time.Time {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var limits struct {
		Resources map[string]struct {
			Remaining int
			Reset     int64
		}
	}
	if c.REST(ctx, http.MethodGet, "rate_limit", nil, &limits) != nil {
		return time.Time{}
	}
	var reset int64
	for _, name := range []string{"core", "graphql"} {
		if r, ok := limits.Resources[name]; ok && r.Remaining == 0 && r.Reset > reset {
			reset = r.Reset
		}
	}
	if reset == 0 {
		return time.Time{}
	}
	return time.Unix(reset, 0)
}
