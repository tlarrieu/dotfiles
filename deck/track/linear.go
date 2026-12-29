package track

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	"deck/jq"
	"deck/linear"
	"deck/mcp"
	"deck/notes"
	"deck/source"
)

func init() { Trackers["linear-issues"] = linearIssues }

const linearHeader = "#updated\tid\ttitle\tstate\ttype\tpriority\testimate\tdue\turl\tteam\tproject\tparent\tlabels\tstarted\tcycle\tprs\tsubs\tassignee\tlinked\tdelegate\tsession\tcreated\tcreator\ttalk\tmention\tnamed\tanswered"

var ticketMention = regexp.MustCompile(`(?i)\b[a-z][a-z0-9]*-[0-9]+\b`)

// linearIssues: my open tickets, the open sub-issues of theirs no one's, those
// the pull requests deck shows name, those mentioning me; newly assigned ones
// notified
func linearIssues(t *T, args []string) int {
	state := source.StateHome()
	dir := filepath.Join(state, "linear", "issues")
	t.Setup(dir, filepath.Join(dir, "issues.tsv"), filepath.Join(dir, "seen"))
	seenFile := t.File("seen")
	if len(args) > 0 && args[0] == "--cached" {
		return t.Cached()
	}
	if code, ok := t.Lock(); !ok {
		return code
	}
	t.Track("linear")
	ctx := t.Ctx()

	// Named by the pull requests deck shows (mine: their branches, their
	// titles; those I review: their titles), whoever's: listed, linked.
	var mentions, shown []string // shown: by those still open, told once closed too
	for _, cache := range []string{"merge-queue/queue.tsv", "reviews/queue.tsv"} {
		lines := Lines(filepath.Join(state, "github", cache))
		if len(lines) == 0 {
			continue
		}
		head := strings.Split(lines[0], "\t")
		b, ti, k, asked := slices.Index(head, "branch"), slices.Index(head, "title"), slices.Index(head, "#kind"), slices.Index(head, "asked")
		if ti <= 0 {
			continue
		}
		for _, l := range lines[1:] {
			f := strings.Split(l, "\t")
			field := func(i int) string {
				if i < len(f) {
					return f[i]
				}
				return ""
			}
			if asked > 0 && field(asked) == "no" { // there for its mention: its ticket isn't
				continue
			}
			text := field(ti)
			if b > 0 {
				text = field(b) + " " + text
			}
			merged := k >= 0 && (field(k) == "deploying" || field(k) == "deployed")
			for _, m := range ticketMention.FindAllString(text, -1) {
				mentions = append(mentions, strings.ToUpper(m))
				if !merged {
					shown = append(shown, strings.ToUpper(m))
				}
			}
		}
	}
	linked := append([]string{}, sortLines(mentions, "-u")...) // none: [], not null
	shown = append([]string{}, sortLines(shown, "-u")...)
	acked := []string{}
	for _, l := range Lines(filepath.Join(dir, "acknowledged")) {
		if l != "" {
			acked = append(acked, strings.Replace(l, "\t", " ", 1))
		}
	}
	flagged := []string{}
	for key := range notes.AllPending(notes.Dir()) {
		if id, ok := strings.CutPrefix(key, "linear:"); ok {
			flagged = append(flagged, id)
		}
	}
	slices.Sort(flagged)
	// Listed till closed, however long ago they were last told of
	type mention struct {
		ID      string `json:"id"`
		Mention string `json:"mention"`
		At      int64  `json:"at"` // milliseconds
	}
	known, when := []mention{}, oldColumn(t.Cache, "named")
	for id, m := range oldColumn(t.Cache, "mention") {
		if at, err := strconv.ParseInt(when[id], 10, 64); err == nil && m != "" && m != "-" {
			known = append(known, mention{id, m, at * 1000})
		}
	}
	code := strings.NewReplacer("LINKED", jsonText(linked), "SHOWN", jsonText(shown), "FLAGGED", jsonText(flagged), "ACKED", jsonText(acked), "KNOWN", jsonText(known), "SESSION", sessionJS).Replace(issuesJS)
	answer, err := linear.JS(ctx, code)
	if err != nil {
		said := portalSaid(err)
		_ = os.WriteFile(t.File(".error"), []byte(said+"\n"), 0o644)
		if errors.Is(err, mcp.ErrUnconfigured) {
			message := strings.TrimPrefix(said, "mcp-portal: ")
			fmt.Fprintln(t.Errs, "linear-issues: "+message)
			if info, err := os.Stat(t.File(".misconfigured")); err != nil || info.Size() == 0 {
				notifySend("linear", "critical", "Linear not followed", message)
			}
			_ = os.WriteFile(t.File(".misconfigured"), []byte("linear-issues: "+message+"\n"), 0o644)
			return 2
		}
		return t.Stale()
	}
	t.Configured()

	var issues []map[string]any
	if err := decodeJSON(answer, &issues); err != nil {
		return t.Unexpected(err)
	}

	// From GitHub at once (an alias each). Unreachable: the last run's
	var pulls []string
	for _, i := range issues {
		for _, p := range jq.List(i["prs"]) {
			if s, ok := p.(string); ok {
				pulls = append(pulls, s)
			}
		}
	}
	slices.Sort(pulls)
	pulls = slices.Compact(pulls)
	states := prStates(ctx, pulls)
	old := oldColumn(t.Cache, "prs")

	var rows []string
	for _, i := range issues {
		updated, e1 := linearEpoch(i["updatedAt"])
		started, e2 := linearEpoch(i["startedAt"])
		created, e3 := linearEpoch(i["createdAt"])
		if err := errors.Join(e1, e2, e3); err != nil {
			return t.Unexpected(err)
		}
		var labels []string
		for _, l := range jq.List(i["labels"]) {
			if m, ok := l.(map[string]any); ok {
				l = m["name"]
			}
			if l == nil {
				labels = append(labels, "")
			} else {
				labels = append(labels, text(l))
			}
		}
		cycle := "-"
		if c := i["cycle"]; c != nil {
			cycle = "no"
			if jq.Truthy(c) {
				cycle = "yes"
			}
		}
		var prs any
		if states == nil {
			prs = "-"
			if p, ok := old[text(i["id"])]; ok {
				prs = p
			}
		} else {
			var told []string
			for _, p := range jq.List(i["prs"]) {
				s := "UNKNOWN"
				if v, ok := states[text(p)]; ok && v != nil {
					s = *v
				}
				told = append(told, text(p)+":"+s)
			}
			prs = linearDash(strings.Join(told, ","))
		}
		assignee := "none"
		switch {
		case jq.Truthy(i["mine"]):
			assignee = "me"
		case jq.Truthy(i["linked"]), jq.Truthy(i["flagged"]), jq.Truthy(i["mention"]):
			if a := linearDash(i["assignee"]); a != "-" {
				assignee = text(a)
			}
		}
		isLinked := "-"
		if jq.Truthy(i["linked"]) {
			isLinked = "yes"
		}
		priority := any(json.Number("0"))
		if p, ok := i["priority"].(map[string]any); ok && jq.Truthy(p["value"]) {
			priority = p["value"]
		}
		fields := []any{updated, i["id"], linearDash(i["title"]), linearDash(i["status"]), i["statusType"],
			priority, linearDash(i["estimate"]), linearDash(i["dueDate"]), i["url"], linearDash(i["team"]),
			linearDash(i["project"]), linearDash(i["parentId"]), linearDash(strings.Join(labels, ",")),
			linearDash(started), cycle, prs, linearDash(i["subs"]), assignee, isLinked, linearDash(i["delegate"]),
			linearDash(i["session"]), linearDash(created), linearDash(i["createdBy"]), linearDash(i["talk"]), linearDash(i["mention"]), linearDash(i["named"]), linearDash(i["answered"])}
		rows = append(rows, tsvLine(fields))
	}
	rows = sortLines(rows, "-rn")

	firstRun := !t.Initialized()
	seen := Lines(seenFile)
	var keys []string
	for _, r := range rows {
		f := strings.Split(r, "\t")
		id, title, st, kind, url, team, assignee, talk := f[1], f[2], f[3], f[4], f[8], f[9], f[17], f[23]
		if assignee != "me" { // no one's: not notified
			continue
		}
		key, what := id, "Assigned to you"
		if talk != "-" && kind == "completed" {
			key, what = "talk:"+id, "Talked about since done"
		}
		keys = append(keys, key)
		// Done, listed for its flag alone: no news
		over := talk == "-" && closedState(kind)
		if markSeen(seenFile, &seen, key) && !firstRun && !over { // first run: no flood for the backlog
			Notify("linear", "normal", what+": "+id, title+"\n"+st+" · "+team, url, "", 0)
		}
	}
	if firstRun {
		t.Initialize()
	}
	// Forgotten once no longer mine (or done): assigned again, they notify
	// again
	KeepSeen(seenFile, keys)

	return t.Publish(append([]string{linearHeader}, rows...), "linear::changed")
}

// prStates: owner/repo#number: OPEN, DRAFT, MERGED, CLOSED; nil: not found, or not
// for me to see. GitHub unreachable: nil
func prStates(ctx context.Context, pulls []string) map[string]*string {
	if len(pulls) == 0 {
		return map[string]*string{}
	}
	c, err := gitHub()
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Their owner, name and number go in as variables: from URLs anyone may
	// paste, never in the query itself.
	var decls, query []string
	vars := map[string]any{}
	for i, p := range pulls {
		repo, number, _ := strings.Cut(p, "#")
		owner, name, _ := strings.Cut(repo, "/")
		n, err := strconv.Atoi(number)
		if err != nil {
			return nil
		}
		decls = append(decls, fmt.Sprintf("$o%d: String!, $r%d: String!, $n%d: Int!", i, i, i))
		query = append(query, fmt.Sprintf(" p%d: repository(owner: $o%d, name: $r%d) { pullRequest(number: $n%d) { state isDraft } }", i, i, i, i))
		vars[fmt.Sprintf("o%d", i)], vars[fmt.Sprintf("r%d", i)], vars[fmt.Sprintf("n%d", i)] = owner, name, n
	}
	var out map[string]*struct {
		PullRequest *struct {
			State   string
			IsDraft bool
		}
	}
	err = c.Query(ctx, "query("+strings.Join(decls, ", ")+") {"+strings.Join(query, "")+" }", vars, &out)
	if err != nil && !onlyHidden(err) {
		return nil
	}
	states := map[string]*string{}
	for i, p := range pulls {
		var s *string
		if r := out[fmt.Sprintf("p%d", i)]; r != nil && r.PullRequest != nil {
			s = &r.PullRequest.State
			if *s == "OPEN" && r.PullRequest.IsDraft { // closed, it's a draft still
				*s = "DRAFT"
			}
		}
		states[p] = s
	}
	return states
}

// onlyHidden: anyone may link a pull request I can't see: it doesn't keep the
// others from being told
func onlyHidden(err error) bool {
	var said *api.GraphQLError
	return errors.As(err, &said) && !slices.ContainsFunc(said.Errors, func(e api.GraphQLErrorItem) bool {
		return e.Type != "NOT_FOUND" && e.Type != "FORBIDDEN"
	})
}

func linearEpoch(v any) (any, error) {
	if !jq.Truthy(v) {
		return nil, nil
	}
	return epoch(v)
}

func linearDash(v any) any {
	if l, ok := v.([]any); ok && len(l) == 0 {
		return "-"
	}
	return orDash(v)
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\u0026`, "&").Replace(string(b))
}

func decodeJSON(s string, out any) error {
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	return d.Decode(out)
}

func notifySend(app, urgency, title, body string) {
	_ = exec.Command("notify-send", "--app-name="+app, "--urgency="+urgency, title, body).Run()
}
