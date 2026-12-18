package track

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"deck/github"
	"deck/sentry"
	"deck/settings"
	"deck/source"
)

func init() { Trackers["sentry-issues"] = sentryIssues }

// sentryHeader: sentry-issues' records' fields (see deck help sentry-issues)
const sentryHeader = "#last\tid\tshort\tlevel\tsubstatus\tpriority\tevents\tday\tusers\tfirst\tassignee\turl\tproject\ttitle\tmessage\tculprit\tfile\tfunc\tunhandled\tprs"

// sentryIssues: the Sentry issues of the view followed, by its query,
// projects, environments and period, as its page lists them; those new to
// the cache notified, those regressed or escalating too (once each, again
// should they do it again); last seen first
//
// Its usage: deck help sentry-issues (help/text/sentry-issues.txt)
func sentryIssues(t *T, args []string) int {
	dir := filepath.Join(source.StateHome(), "sentry", "issues")
	t.Setup(dir, filepath.Join(dir, "issues.tsv"), filepath.Join(dir, "seen"))
	seenFile := t.File("seen")

	c, err := sentry.New("sentry-issues")
	if err != nil {
		fmt.Fprintln(t.Errs, err)
		return 2
	}
	if len(args) > 0 && args[0] == "--cached" {
		return t.Cached()
	}
	if code, ok := t.Lock(); !ok {
		return code
	}
	t.Track("sentry")
	ctx := t.Ctx()

	// The view: its query and filters, as its page applies them
	b, err := c.Get(ctx, "organizations/"+c.Org+"/group-search-views/", url.Values{"per_page": {"100"}})
	if err != nil {
		return t.Failed(err)
	}
	var views []map[string]any
	if err := sentry.Decode(b, &views); err != nil {
		return t.Unexpected(err)
	}
	id := sentry.View()
	var view map[string]any
	for _, v := range views {
		if v["id"] == id {
			view = v
		}
	}
	if view == nil {
		fmt.Fprintf(t.Errs, "sentry-issues: no view %s in %s\n", id, c.Org)
		t.SetStale("no view " + id + " in " + c.Org + " · fix sentry.view in " + settings.Shown())
		return t.Stale()
	}
	params := url.Values{
		"query": {text(or(view["query"], ""))},
		"sort":  {text(or(view["querySort"], "date"))},
		"limit": {"100"},
	}
	for _, p := range list(view["projects"]) {
		params.Add("project", text(p))
	}
	for _, e := range list(view["environments"]) {
		params.Add("environment", text(e))
	}
	filters, _ := view["timeFilters"].(map[string]any)
	if start := text(or(field(filters, "start"), "")); start != "" {
		params.Set("start", start)
		params.Set("end", text(field(filters, "end")))
	} else {
		params.Set("statsPeriod", text(or(field(filters, "period"), "14d")))
	}

	// Me, to tell my issues from my teams' (once: it doesn't change)
	if info, err := os.Stat(t.File(".me")); err != nil || info.Size() == 0 {
		me := c.Me(ctx)
		if me != "" {
			me += "\n"
		}
		_ = os.WriteFile(t.File(".me"), []byte(me), 0o644)
	}
	meB, _ := os.ReadFile(t.File(".me"))
	me := strings.TrimRight(string(meB), "\n")

	b, err = c.Get(ctx, "organizations/"+c.Org+"/issues/", params)
	if err != nil {
		return t.Failed(err)
	}
	var issues []map[string]any
	if err := sentry.Decode(b, &issues); err != nil {
		return t.Unexpected(err)
	}

	links := sentryLinks(ctx)
	old := oldColumn(t.Cache, "prs")

	type row struct {
		last   int64
		line   string
		fields []string
	}
	var rows []row
	for _, is := range issues {
		last, err1 := epoch(is["lastSeen"])
		first, err2 := epoch(is["firstSeen"])
		if err := cmp.Or(err1, err2); err != nil {
			return t.Unexpected(err)
		}
		meta, _ := is["metadata"].(map[string]any)
		project, _ := is["project"].(map[string]any)
		day := 0.0
		if stats, _ := is["stats"].(map[string]any); stats != nil {
			for _, p := range list(stats["24h"]) {
				if n, ok := at(list(p), 1).(json.Number); ok {
					f, _ := n.Float64()
					day += f
				}
			}
		}
		assignee := "-"
		if a, _ := is["assignedTo"].(map[string]any); is["assignedTo"] != nil {
			switch {
			case a["type"] == "user" && a["id"] == any(me):
				assignee = "me"
			case a["type"] == "team":
				assignee = "#" + text(a["name"])
			default:
				assignee = tsvField(a["name"])
			}
		}
		unhandled := "no"
		if truthy(is["isUnhandled"]) {
			unhandled = "yes"
		}
		prs := "-"
		if links == nil {
			if p, ok := old[text(is["id"])]; ok {
				prs = p
			}
		} else {
			var linked []string
			for _, l := range links {
				if slices.Contains(l.ids, text(is["shortId"])) || slices.Contains(l.ids, text(is["id"])) {
					linked = append(linked, l.pr)
				}
			}
			slices.Sort(linked)
			prs = text(orDash(strings.Join(slices.Compact(linked), ",")))
		}
		fields := []any{last, is["id"], is["shortId"], is["level"], orDash(is["substatus"]), orDash(is["priority"]),
			is["count"], jqNum(day), is["userCount"], first, assignee, is["permalink"], field(project, "slug"),
			orDash(or(field(meta, "type"), is["title"])), orDash(field(meta, "value")), orDash(is["culprit"]),
			orDash(field(meta, "filename")), orDash(field(meta, "function")), unhandled, prs}
		strs := make([]string, len(fields))
		for i, f := range fields {
			strs[i] = tsvField(f)
		}
		rows = append(rows, row{last, strings.Join(strs, "\t"), strs})
	}
	rows = sortRows(rows, func(r row) string { return r.line }, "-rn")

	notify := func(urgency, title, body, url string) { Notify("sentry", urgency, title, body, url, "", 0) }
	firstRun := !t.Initialized()
	seen := Lines(seenFile)
	has := func(k string) bool { return slices.Contains(seen, k) }
	mark := func(k string) {
		seen = append(seen, k)
		appendLine(seenFile, k)
	}
	var keys []string
	for _, r := range rows {
		f := r.fields
		id, short, substatus, day, url, title, message, culprit := f[1], f[2], f[4], f[7], f[11], f[13], f[14], f[15]
		what := title
		if message != "-" {
			what = title + ": " + message
		}
		keys = append(keys, id)
		if !has(id) {
			mark(id)
			if !firstRun { // (first run: no flood for the backlog, the summary below covers it)
				notify("normal", "Sentry: "+short, what+"\n"+culprit, url)
			}
		}
		if substatus == "regressed" || substatus == "escalating" {
			k := id + ":" + substatus
			keys = append(keys, k)
			if !has(k) {
				mark(k)
				if !firstRun {
					notify("critical", "Sentry: "+short+" "+substatus, what+"\n"+day+" events today", url)
				}
			}
		}
	}
	if firstRun {
		t.Initialize()
		if len(keys) > 0 {
			notify("normal", "Sentry followed", "Its issues show in deck", settings.Load().Sentry.View)
		}
	}

	// Forget what left the view, or regresses no more: should it again, it
	// notifies again
	KeepSeen(seenFile, keys)

	lines := []string{sentryHeader}
	for _, r := range rows {
		lines = append(lines, r.line)
	}
	if err := t.WriteCache(lines); err != nil {
		return t.Failed(err)
	}
	Emit("sentry::changed") // (whoever refreshed, the panel follows: it rereads the cache)
	t.PrintCache()
	return 0
}

// sentryLink: a pull request (owner/repo#number), the Sentry issues it
// names
type sentryLink struct {
	pr  string
	ids []string
}

// sentryLinks: the pull requests naming an issue in their description, by
// its page's URL (its short id or id) or as Sentry's "Fixes <short id>":
// mine lately (deck shows those deploying, deployed), those awaiting my
// review. In the repositories GitHub's trackers watch. None watched, or
// GitHub unreachable: nil (the last run's links kept)
func sentryLinks(ctx context.Context) []sentryLink {
	var repos []string
	for _, r := range settings.Load().GitHub.Repos {
		repos = append(repos, "repo:"+r+" ")
	}
	if len(repos) == 0 {
		return nil
	}
	c, err := github.Default()
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	since := time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	in := strings.Join(repos, "")
	type node struct {
		Number     int
		Body       string
		Repository struct{ NameWithOwner string }
	}
	var out struct{ Mine, Theirs struct{ Nodes []node } }
	err = c.Query(ctx, `query($mine: String!, $theirs: String!) {
      mine: search(type: ISSUE, first: 100, query: $mine) { nodes { ...pr } }
      theirs: search(type: ISSUE, first: 100, query: $theirs) { nodes { ...pr } }
    }
    fragment pr on PullRequest { number body repository { nameWithOwner } }`, map[string]any{
		"mine":   "is:pr sentry in:body author:@me updated:>=" + since + " " + in,
		"theirs": "is:pr is:open sentry in:body review-requested:@me " + in,
	}, &out)
	if err != nil {
		return nil
	}
	links := []sentryLink{}
	for _, n := range append(out.Mine.Nodes, out.Theirs.Nodes...) {
		if n.Number != 0 {
			links = append(links, sentryLink{fmt.Sprintf("%s#%d", n.Repository.NameWithOwner, n.Number), github.SentryIDs(n.Body)})
		}
	}
	return links
}

// oldColumn: a cache's column, by its records' second field (their id):
// the last run's
func oldColumn(cache, name string) map[string]string {
	out := map[string]string{}
	f := -1
	for i, line := range Lines(cache) {
		fields := strings.Split(line, "\t")
		if i == 0 {
			f = slices.Index(fields, name)
			continue
		}
		if f > 0 && len(fields) > 1 {
			v := ""
			if f < len(fields) {
				v = fields[f]
			}
			out[fields[1]] = v
		}
	}
	return out
}

// KeepSeen: a seen file, but what's in keys (grep -xFf)
func KeepSeen(file string, keys []string) {
	var kept strings.Builder
	for _, k := range Lines(file) {
		if slices.Contains(keys, k) {
			kept.WriteString(k + "\n")
		}
	}
	_ = Replace(file, kept.String())
}

// appendLine: a line added to a file
func appendLine(file, line string) {
	if f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintln(f, line)
		f.Close()
	}
}

// What jq did in the scripts the trackers were, on decoded JSON (their
// output kept as it was)

var fraction = regexp.MustCompile(`\.[0-9]+`)

// epoch: sub("\\.[0-9]+"; "") | fromdateiso8601
func epoch(v any) (int64, error) {
	s, ok := v.(string)
	if !ok {
		return 0, fmt.Errorf("jq: error: %v cannot be parsed as a date", v)
	}
	trimmed := s
	if loc := fraction.FindStringIndex(s); loc != nil { // (sub: the first alone)
		trimmed = s[:loc[0]] + s[loc[1]:]
	}
	t, err := time.Parse("2006-01-02T15:04:05Z", trimmed)
	if err != nil {
		return 0, fmt.Errorf("jq: error: date %q does not match format", s)
	}
	return t.Unix(), nil
}

// orDash: null or "": "-"
func orDash(v any) any {
	if v == nil || v == "" {
		return "-"
	}
	return v
}

// tsvField: a field as a record has it (see deck/source/records.go): null
// "", tabs and line breaks as spaces
var breaks = strings.NewReplacer("\t", " ", "\n", " ", "\r", " ")

func tsvField(v any) string {
	if v == nil {
		return ""
	}
	return breaks.Replace(text(v))
}

// text: tostring
func text(v any) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case string:
		return v
	case int64:
		return strconv.FormatInt(v, 10)
	case json.Number:
		return v.String()
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func jqNum(f float64) json.Number {
	if f == float64(int64(f)) {
		return json.Number(strconv.FormatInt(int64(f), 10))
	}
	return json.Number(strconv.FormatFloat(f, 'g', -1, 64))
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

func truthy(v any) bool { return v != nil && v != false }

func or(a, b any) any {
	if truthy(a) {
		return a
	}
	return b
}
