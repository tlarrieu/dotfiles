// Package sentry: Sentry's API in-process, for deck: the helpers of
// scripts/lib/sentry.sh it calls (their names in each comment), printing
// what they print. The view followed, the token: deck's settings
// (sentry.view, sentry.token)
package sentry

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"deck/settings"
	"deck/source"
)

// Client: Sentry's API for the view followed: its organization, the token
type Client struct {
	Org, Token string
	HTTP       *http.Client
	// Base: its region's API (https://us.sentry.io, say); "": found (see
	// base)
	Base string
}

var transport = &http.Transport{Proxy: http.ProxyFromEnvironment, ForceAttemptHTTP2: true, MaxIdleConnsPerHost: 4,
	IdleConnTimeout: 5 * time.Minute, TLSHandshakeTimeout: 10 * time.Second}

// viewURL: the view's page (https://<org>.sentry.io/issues/views/<id>/)
var viewURL = regexp.MustCompile(`^https://([a-z0-9-]+)\.sentry\.io/issues/views/([0-9]+)`)

// issuesDir: sentry-issues' state, where it says it's misconfigured
func issuesDir() string { return filepath.Join(source.StateHome(), "sentry", "issues") }

// New: the client of the view followed (sentry_view): none followed,
// misconfigured, told once (see <state>/.misconfigured: deck's status
// line, a notification), for the helper fn
func New(fn string) (*Client, error) {
	s := settings.Load()
	dir := issuesDir()
	m := viewURL.FindStringSubmatch(s.Sentry.View)
	if m == nil {
		message := "missing view in " + settings.Shown()
		if s.Sentry.View != "" {
			message = "invalid view in " + settings.Shown() + " (https://<org>.sentry.io/issues/views/<id>/)"
		}
		if info, err := os.Stat(filepath.Join(dir, ".misconfigured")); err != nil || info.Size() == 0 {
			_ = os.MkdirAll(dir, 0o755)
			_ = os.WriteFile(filepath.Join(dir, ".misconfigured"), []byte(fn+": "+message+"\n"), 0o644)
			_ = exec.Command("notify-send", "--app-name=sentry", "--urgency=critical", "Sentry not followed", message).Run()
		}
		return nil, errors.New(fn + ": " + message)
	}
	_ = os.Remove(filepath.Join(dir, ".misconfigured"))
	return &Client{Org: m[1], Token: s.Sentry.Token, HTTP: &http.Client{Transport: transport}}, nil
}

// base: Sentry's API for the organization: its region's (us, de), where
// its data lives (sentry.io's own forwards there, failing at times). Found
// once (the region knowing it), kept in <state>/sentry/region.<org>;
// neither answering, sentry.io's, found again next time (sentry_base)
func (c *Client) base(ctx context.Context) string {
	if c.Base != "" {
		return c.Base
	}
	kept := filepath.Join(source.StateHome(), "sentry", "region."+c.Org)
	if b, err := os.ReadFile(kept); err == nil && len(bytes.TrimSpace(b)) > 0 {
		c.Base = strings.TrimSpace(string(b))
		return c.Base
	}
	for _, host := range []string{"us.sentry.io", "de.sentry.io"} {
		ctx10, cancel := context.WithTimeout(ctx, 10*time.Second)
		resp, err := c.do(ctx10, http.MethodGet, "https://"+host+"/api/0/organizations/"+c.Org+"/", nil)
		cancel()
		if err == nil {
			resp.Body.Close()
			c.Base = "https://" + host
			if os.MkdirAll(filepath.Dir(kept), 0o755) == nil {
				_ = os.WriteFile(kept, []byte(c.Base+"\n"), 0o644)
			}
			return c.Base
		}
	}
	return "https://sentry.io"
}

// do: a request, signed; an HTTP error failing it
func (c *Client) do(ctx context.Context, method, url string, body []byte) (*http.Response, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, r)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		resp.Body.Close()
		return nil, fmt.Errorf("Sentry answered %s (%s)", resp.Status, req.URL.Path)
	}
	return resp, nil
}

// call: a path of Sentry's API (after /api/0/; query: its parameters,
// encoded), its answer and the Link header (sentry_curl)
func (c *Client) call(ctx context.Context, method, path string, body []byte) ([]byte, string, error) {
	return c.callAt(ctx, "", method, path, body)
}

// callAt: the same, of base's API ("": the region's, see base)
func (c *Client) callAt(ctx context.Context, base, method, path string, body []byte) ([]byte, string, error) {
	if c.Token == "" {
		return nil, "", errors.New("missing token in " + settings.Shown())
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := c.do(ctx, method, cmp.Or(base, c.base(ctx))+"/api/0/"+path, body)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return b, resp.Header.Get("Link"), err
}

// get: a path's answer, decoded (numbers as they are)
func (c *Client) get(ctx context.Context, path string, out any) error {
	b, _, err := c.call(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	return decode(b, out)
}

func decode(b []byte, out any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	return d.Decode(out)
}

// nextCursor: the next page's cursor, in a Link header (none: "")
var nextCursor = regexp.MustCompile(`rel="next"; results="true"; cursor="([^"]*)"`)

// all: every page of a list (a hundred a page, 20 pages at most), as one
// (sentry_api_all)
func (c *Client) all(ctx context.Context, path string) ([]map[string]any, error) {
	var out []map[string]any
	cursor := ""
	for range 20 {
		q := "?per_page=100"
		if cursor != "" {
			q += "&cursor=" + cursor
		}
		b, link, err := c.call(ctx, http.MethodGet, path+q, nil)
		if err != nil {
			return nil, err
		}
		var page []map[string]any
		if err := decode(b, &page); err != nil {
			return nil, err
		}
		out = append(out, page...)
		m := nextCursor.FindStringSubmatch(link)
		if m == nil || m[1] == "" {
			break
		}
		cursor = m[1]
	}
	return out, nil
}

// Issue: an issue as deck's Issue tab heads it, one not listed (a link to
// it, peeked at): sentry_issue, its JSON
func (c *Client) Issue(ctx context.Context, id string) (string, error) {
	var is map[string]any
	if err := c.get(ctx, "organizations/"+c.Org+"/issues/"+id+"/", &is); err != nil {
		return "", err
	}
	me, _ := os.ReadFile(filepath.Join(issuesDir(), ".me"))
	meta, _ := is["metadata"].(map[string]any)
	project, _ := is["project"].(map[string]any)
	count := any(json.Number("0")) // (.count | tonumber? // 0)
	switch n := is["count"].(type) {
	case json.Number:
		count = n
	case string:
		if f, err := json.Number(strings.TrimSpace(n)).Float64(); err == nil {
			count = jqNumber(f)
		}
	}
	var assignee any
	if to, ok := is["assignedTo"].(map[string]any); ok {
		switch {
		case to["type"] == "user" && str(to["id"]) == strings.TrimRight(string(me), "\n"):
			assignee = "me"
		case to["type"] == "team":
			assignee = "#" + str(to["name"])
		default:
			assignee = to["name"]
		}
	}
	return jsonLine(ordered{
		{"id", is["id"]}, {"shortId", is["shortId"]}, {"title", is["title"]}, {"level", is["level"]},
		{"substatus", is["substatus"]}, {"priority", is["priority"]}, {"culprit", is["culprit"]}, {"permalink", is["permalink"]},
		{"count", count}, {"userCount", is["userCount"]}, {"firstSeen", is["firstSeen"]}, {"isUnhandled", is["isUnhandled"]},
		{"project", field(project, "slug")}, {"type", or(field(meta, "type"), is["title"])}, {"value", field(meta, "value")},
		{"filename", field(meta, "filename")}, {"function", field(meta, "function")}, {"assignee", assignee}}), nil
}

// IssueEvent: an issue's latest event, as deck's Issue tab reads it: its
// release and environment, its exceptions (the one raised first, then its
// causes), each with its frames in my code, innermost first, with their
// code around their line (context): sentry_issue_event, its JSON
func (c *Client) IssueEvent(ctx context.Context, id string) (string, error) {
	var ev map[string]any
	if err := c.get(ctx, "organizations/"+c.Org+"/issues/"+id+"/events/latest/", &ev); err != nil {
		return "", err
	}
	tags := map[string]any{}
	for _, t := range list(ev["tags"]) {
		if t, ok := t.(map[string]any); ok {
			tags[str(t["key"])] = t["value"]
		}
	}
	exceptions := []any{}
	for _, e := range list(ev["entries"]) {
		e, _ := e.(map[string]any)
		if e == nil || e["type"] != "exception" {
			continue
		}
		data, _ := e["data"].(map[string]any)
		for _, v := range list(field(data, "values")) {
			v, _ := v.(map[string]any)
			frames := []any{}
			st, _ := field(v, "stacktrace").(map[string]any)
			for _, f := range list(field(st, "frames")) {
				f, _ := f.(map[string]any)
				if !truthy(field(f, "inApp")) {
					continue
				}
				lines := []any{}
				for _, l := range list(field(f, "context")) {
					l, _ := l.([]any)
					lines = append(lines, ordered{{"line", at(l, 0)}, {"code", at(l, 1)}})
				}
				frames = append(frames, ordered{{"file", or(or(field(f, "filename"), field(f, "module")), field(f, "absPath"))},
					{"line", field(f, "lineNo")}, {"function", field(f, "function")}, {"context", lines}})
			}
			slices.Reverse(frames)
			exceptions = append(exceptions, ordered{{"type", field(v, "type")}, {"value", field(v, "value")}, {"frames", frames}})
		}
	}
	slices.Reverse(exceptions)
	return jsonLine(ordered{{"tags", ordered{{"release", tags["release"]}, {"environment", tags["environment"]}}},
		{"exceptions", exceptions}}), nil
}

// Assignees: whom an issue can be assigned to, a line each: their id
// (user:<id>, team:<id>), their name (a user's, out of their email when
// it's all Sentry has: Jane Doe; a team's: #<slug>), yes when it's me (else
// -), tab separated. Me first, my teams' members, then my teams. Their
// members take a token with member:read; without: the organization's users,
// all of them (sentry_assignees)
func (c *Client) Assignees(ctx context.Context) ([]string, error) {
	var me map[string]any // (sentry.io's alone: a region's has no users/me)
	b, _, err := c.callAt(ctx, "https://sentry.io", http.MethodGet, "users/me/", nil)
	if err == nil {
		err = decode(b, &me)
	}
	if err != nil {
		return nil, err
	}
	all, err := c.all(ctx, "organizations/"+c.Org+"/teams/")
	if err != nil {
		return nil, err
	}
	var teams []map[string]any
	for _, t := range all {
		if truthy(t["isMember"]) {
			teams = append(teams, t)
		}
	}
	teams = uniqueByID(teams)
	var users []map[string]any
	for _, t := range teams {
		members, err := c.all(ctx, "teams/"+c.Org+"/"+str(t["slug"])+"/members/")
		if err != nil {
			users = nil
			break
		}
		users = append(users, members...)
	}
	if users == nil { // (no member:read: everyone)
		if users, err = c.all(ctx, "organizations/"+c.Org+"/users/"); err != nil {
			return nil, err
		}
	}
	var others []map[string]any
	for _, u := range users {
		if inner, ok := u["user"].(map[string]any); ok {
			u = inner
		}
		if u["id"] != nil && str(u["id"]) != str(me["id"]) {
			others = append(others, u)
		}
	}
	var out []string
	for _, u := range append([]map[string]any{me}, uniqueByID(others)...) {
		mine := "-"
		if str(u["id"]) == str(me["id"]) {
			mine = "yes"
		}
		out = append(out, tsv("user:"+str(u["id"]), named(str(or(or(u["name"], u["email"]), u["username"]))), mine))
	}
	for _, t := range teams {
		out = append(out, tsv("team:"+str(t["id"]), "#"+str(t["slug"]), "-"))
	}
	return out, nil
}

// Update: an issue's fields changed, as Sentry's API takes them (JSON:
// assignedTo, status…, see sentry_update)
func (c *Client) Update(ctx context.Context, id, fields string) error {
	_, _, err := c.call(ctx, http.MethodPut, "organizations/"+c.Org+"/issues/"+id+"/", []byte(fields))
	return err
}

// named: a name, else out of an email: jane.doe@… → Jane Doe
func named(s string) string {
	if !strings.Contains(s, "@") {
		return s
	}
	local, _, _ := strings.Cut(s, "@")
	var words []string
	for _, w := range strings.Split(local, ".") {
		if w == "" {
			continue
		}
		r := []rune(w)
		if 'a' <= r[0] && r[0] <= 'z' { // (as jq's ascii_upcase: ASCII alone)
			r[0] -= 'a' - 'A'
		}
		words = append(words, string(r))
	}
	return strings.Join(words, " ")
}

// What jq does, on decoded JSON

// ordered: an object, its keys in order (as jq builds them)
type ordered []struct {
	k string
	v any
}

func (o ordered) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, kv := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := marshal(kv.k)
		v, err := marshal(kv.v)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

func jsonLine(v any) string {
	b, _ := marshal(v)
	return string(b)
}

// jqNumber: a number as jq prints it (an integer without a fraction)
func jqNumber(f float64) json.Number {
	if f == float64(int64(f)) {
		return json.Number(fmt.Sprint(int64(f)))
	}
	return json.Number(fmt.Sprint(f))
}

func field(m map[string]any, k string) any {
	if m == nil {
		return nil
	}
	return m[k]
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

func at(l []any, i int) any {
	if i < len(l) {
		return l[i]
	}
	return nil
}

// truthy: neither null nor false
func truthy(v any) bool { return v != nil && v != false }

// or: a // b
func or(a, b any) any {
	if truthy(a) {
		return a
	}
	return b
}

// str: a value as jq's string interpolation has it
func str(v any) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case string:
		return v
	}
	return jsonLine(v)
}

// uniqueByID: unique_by(.id): one each, sorted by it
func uniqueByID(l []map[string]any) []map[string]any {
	l = slices.Clone(l)
	slices.SortStableFunc(l, func(a, b map[string]any) int { return cmp.Compare(str(a["id"]), str(b["id"])) })
	return slices.CompactFunc(l, func(a, b map[string]any) bool { return str(a["id"]) == str(b["id"]) })
}

// tsv: fields as jq's @tsv joins them
func tsv(fields ...string) string {
	esc := strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`)
	for i, f := range fields {
		fields[i] = esc.Replace(f)
	}
	return strings.Join(fields, "\t")
}

// Get: a path of Sentry's API (after /api/0/), its parameters encoded, its
// answer as it comes (sentry_api)
func (c *Client) Get(ctx context.Context, path string, params url.Values) ([]byte, error) {
	if len(params) > 0 {
		path += "?" + params.Encode()
	}
	b, _, err := c.call(ctx, http.MethodGet, path, nil)
	return b, err
}

// Me: my user's id (sentry.io's users/me: a region's has none); unknown, ""
func (c *Client) Me(ctx context.Context) string {
	var me map[string]any
	b, _, err := c.callAt(ctx, "https://sentry.io", http.MethodGet, "users/me/", nil)
	if err != nil || decode(b, &me) != nil {
		return ""
	}
	if id, ok := me["id"].(string); ok {
		return id
	}
	if id := me["id"]; truthy(id) {
		return str(id)
	}
	return ""
}

// View: the view followed's id (sentry.view's)
func View() string {
	if m := viewURL.FindStringSubmatch(settings.Load().Sentry.View); m != nil {
		return m[2]
	}
	return ""
}

// Decode: JSON decoded, numbers as they are
func Decode(b []byte, out any) error { return decode(b, out) }
