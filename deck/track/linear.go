package track

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	"deck/archive"
	"deck/jq"
	"deck/linear"
	"deck/mcp"
	"deck/notes"
	"deck/settings"
	"deck/source"
)

func init() { Trackers["linear-issues"] = linearIssues }

const linearHeader = "#updated\tid\ttitle\tstate\ttype\tpriority\testimate\tdue\turl\tteam\tproject\tparent\tlabels\tstarted\tcycle\tprs\tsubs\tassignee\tlinked\tdelegate\tsession\tcreated\tcreator\ttalk\tmention\tnamed\tanswered\tpulls\theard"

var ticketMention = regexp.MustCompile(`(?i)\b[a-z][a-z0-9]*-[0-9]+\b`)

// shownPull: a pull request deck shows, mine or one I review: the tickets
// Linear links it to are listed, whoever's
type shownPull struct {
	PR    string   `json:"pr"`    // "": not told
	Names []string `json:"names"` // the tickets its branch and title name, for one Linear doesn't know
	Open  bool     `json:"open"`  // its tickets told once closed too
}

// shownPulls: those of a queue's cache (merge-queue's, review-queue's)
func shownPulls(lines []string) []shownPull {
	if len(lines) == 0 {
		return nil
	}
	head := strings.Split(lines[0], "\t")
	b, ti, k, asked := slices.Index(head, "branch"), slices.Index(head, "title"), slices.Index(head, "#kind"), slices.Index(head, "asked")
	repo, number := slices.Index(head, "repo"), slices.Index(head, "number")
	if ti <= 0 {
		return nil
	}
	var shown []shownPull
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
		p := shownPull{Names: []string{}, Open: !merged}
		if repo >= 0 && number >= 0 {
			p.PR = field(repo) + "#" + field(number)
		}
		for _, m := range ticketMention.FindAllString(text, -1) {
			p.Names = append(p.Names, strings.ToUpper(m))
		}
		shown = append(shown, p)
	}
	return shown
}

// samePulls: whether both caches show the same ones, in any order
func samePulls(a, b string) bool {
	told := func(cache string) []string {
		var out []string
		for _, p := range shownPulls(strings.Split(cache, "\n")) {
			out = append(out, jsonText(p))
		}
		slices.Sort(out)
		return out
	}
	return slices.Equal(told(a), told(b))
}

// linearIssues: my open tickets, the open sub-issues of theirs no one's, those
// the pull requests deck shows name, those mentioning me; newly assigned ones
// notified
func linearIssues(t *T, args []string) int {
	dir := filepath.Join(source.StateHome(), "linear", "issues")
	t.Setup(dir, filepath.Join(dir, "issues.tsv"), filepath.Join(dir, "seen"))
	if len(args) > 0 && args[0] == "--cached" {
		return t.Cached()
	}
	if code, ok := t.Lock(); !ok {
		return code
	}
	t.Track("linear")
	duty := settings.Load().OnDuty(time.Now())
	away := archivedTickets()
	answer, err := linear.JS(t.Ctx(), issuesQuery(t, duty, away))
	if err != nil {
		return noIssues(t, err)
	}
	t.Configured()
	var told issuesTold
	if err := decodeJSON(answer, &told); err != nil {
		return t.Unexpected(err)
	}
	if err := told.keepLinks(); err != nil {
		return t.Failed(err)
	}
	if err := told.keepSaid(away); err != nil {
		return t.Failed(err)
	}

	pulls := readPulls(t, told.Issues)
	var rows []string
	for _, i := range told.Issues {
		row, err := issueRow(i, pulls, duty)
		if err != nil {
			return t.Unexpected(err)
		}
		rows = append(rows, row)
	}
	rows = sortLines(rows, "-rn")
	notifyIssues(t, rows)

	code := t.Publish(append([]string{linearHeader}, rows...), "linear::changed")
	if told.Unheard != "" && code == 0 {
		t.Complain(errors.New(told.Unheard))
		return t.Partly("mentions")
	}
	return code
}

// archivedTickets: their ids
func archivedTickets() []string {
	out := []string{}
	for key := range archive.Load() {
		if id, ok := strings.CutPrefix(key, archive.Ticket("")); ok {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// issuesQuery: issuesJS, told what to list beside my own
func issuesQuery(t *T, duty settings.Duty, away []string) string {
	state := source.StateHome()
	shown, followed := []shownPull{}, []string{}
	for _, cache := range []string{"merge-queue/queue.tsv", "reviews/queue.tsv"} {
		shown = append(shown, shownPulls(Lines(filepath.Join(state, "github", cache)))...)
	}
	// Those open of the projects I'm on duty for: linear-projects lists them,
	// without their pull requests
	projects, _ := os.ReadFile(filepath.Join(state, "linear", "projects", "projects.tsv"))
	for _, rec := range source.Parse(projects) {
		if rec.Get("kind") == "ticket" && duty.Has(rec.Get("project"), rec.Get("team")) && !closedState(rec.Get("type")) {
			followed = append(followed, strings.ToUpper(rec.Get("id")))
		}
	}
	acked := []string{}
	for _, l := range Lines(t.File("acknowledged")) {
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
	return strings.NewReplacer("FOLLOWED", jsonText(followed), "PULLS", jsonText(shown), "FLAGGED", jsonText(flagged), "ACKED", jsonText(acked),
		"AWAY", jsonText(away), "KNOWN", jsonText(knownTalk(t.Cache)), "SESSION", sessionJS).Replace(issuesJS)
}

// talkMention: where a ticket's talk names me
type talkMention struct {
	ID      string `json:"id"`
	Mention string `json:"mention"`
	At      int64  `json:"at"` // milliseconds
	// for when its comments can't be asked for
	Answered bool `json:"answered"`
}

// knownTalk: the mentions cache has: listed till closed, however long ago
// they were last told of
func knownTalk(cache string) []talkMention {
	known, when, answered := []talkMention{}, oldColumn(cache, "named"), oldColumn(cache, "answered")
	for id, m := range oldColumn(cache, "mention") {
		if at, err := strconv.ParseInt(when[id], 10, 64); err == nil && m != "" && m != "-" {
			known = append(known, talkMention{id, m, at * 1000, answered[id] == "yes"})
		}
	}
	return known
}

// noIssues: Linear didn't answer: why, told; the exit status
func noIssues(t *T, err error) int {
	said := portalSaid(err)
	_ = os.WriteFile(t.File(".error"), []byte(said+"\n"), 0o644)
	if !errors.Is(err, mcp.ErrUnconfigured) {
		return t.Stale()
	}
	message := strings.TrimPrefix(said, "mcp-portal: ")
	fmt.Fprintln(t.Errs, "linear-issues: "+message)
	if info, err := os.Stat(t.File(".misconfigured")); err != nil || info.Size() == 0 {
		notifySend("linear", "critical", "Linear not followed", message)
	}
	_ = os.WriteFile(t.File(".misconfigured"), []byte("linear-issues: "+message+"\n"), 0o644)
	return 2
}

// issuesTold: issuesJS's answer
type issuesTold struct {
	Links   map[string][]string // tickets, by pull request
	Issues  []map[string]any
	Unheard string           // why the mentions weren't told; "": they were
	Said    map[string]int64 // nil: not told
}

func (told issuesTold) keepLinks() error {
	var links []string
	for _, pr := range slices.Sorted(maps.Keys(told.Links)) {
		links = append(links, pr+"\t"+strings.Join(told.Links[pr], " "))
	}
	return Replace(source.LinksFile(), joinLines(links))
}

// keepSaid: a ticket back on the list, no more in away, keeps its last word
// known: put away again, the same one doesn't bring it back
func (told issuesTold) keepSaid(away []string) error {
	if told.Said == nil {
		return nil
	}
	for id, at := range source.Said() {
		if _, ok := told.Said[id]; !ok && !slices.Contains(away, id) &&
			slices.ContainsFunc(told.Issues, func(i map[string]any) bool { return i["id"] == id }) {
			told.Said[id] = at
		}
	}
	var said []string
	for _, id := range slices.Sorted(maps.Keys(told.Said)) {
		said = append(said, fmt.Sprintf("%s\t%d", id, told.Said[id]))
	}
	return Replace(source.SaidFile(), joinLines(said))
}

// issuePulls: the tickets' pull requests, as GitHub tells them. states: nil:
// unreachable, the last run's columns then, by ticket
type issuePulls struct {
	states        map[string]*pull
	old, oldPulls map[string]string
}

// readPulls: at once (an alias each)
func readPulls(t *T, issues []map[string]any) issuePulls {
	var pulls []string
	for _, i := range issues {
		for _, p := range jq.List(i["prs"]) {
			if s, ok := p.(string); ok {
				pulls = append(pulls, s)
			}
		}
	}
	slices.Sort(pulls)
	return issuePulls{prStates(t.Ctx(), slices.Compact(pulls)), oldColumn(t.Cache, "prs"), oldColumn(t.Cache, "pulls")}
}

// of: issue i's columns: prs, each one's state; pulls, all there is to tell
// of them, for those with no row of their own (rowed)
func (p issuePulls) of(i map[string]any, rowed bool) (prs, pulls any) {
	id := text(i["id"])
	if p.states == nil {
		prs = "-"
		if old, ok := p.old[id]; ok {
			prs = old
		}
		if rowed {
			pulls = p.oldPulls[id]
		}
		return prs, pulls
	}
	var each []string
	var told []*pull
	for _, pr := range jq.List(i["prs"]) {
		state := "UNKNOWN"
		if v := p.states[text(pr)]; v != nil {
			state = v.State
			told = append(told, v)
		}
		each = append(each, text(pr)+":"+state)
	}
	if rowed && len(told) > 0 {
		pulls = jsonText(told)
	}
	return linearDash(strings.Join(each, ",")), pulls
}

func issueRow(i map[string]any, pulls issuePulls, duty settings.Duty) (string, error) {
	updated, e1 := linearEpoch(i["updatedAt"])
	started, e2 := linearEpoch(i["startedAt"])
	created, e3 := linearEpoch(i["createdAt"])
	if err := errors.Join(e1, e2, e3); err != nil {
		return "", err
	}
	cycle := "-"
	if c := i["cycle"]; c != nil {
		cycle = yesNo(jq.Truthy(c))
	}
	// Mine have rows of their own
	rowed := !jq.Truthy(i["mine"]) && (i["mention"] != nil || duty.Has(text(linearDash(i["project"])), text(linearDash(i["team"]))))
	prs, told := pulls.of(i, rowed)
	priority := any(json.Number("0"))
	if p, ok := i["priority"].(map[string]any); ok && jq.Truthy(p["value"]) {
		priority = p["value"]
	}
	heard := yesDash(jq.Truthy(i["heard"])) // its talk acknowledged
	return tsvLine([]any{updated, i["id"], linearDash(i["title"]), linearDash(i["status"]), i["statusType"],
		priority, linearDash(i["estimate"]), linearDash(i["dueDate"]), i["url"], linearDash(i["team"]),
		linearDash(i["project"]), linearDash(i["parentId"]), linearDash(strings.Join(issueLabels(i), ",")),
		linearDash(started), cycle, prs, linearDash(i["subs"]), issueAssignee(i), yesDash(jq.Truthy(i["linked"])), linearDash(i["delegate"]),
		linearDash(i["session"]), linearDash(created), linearDash(i["createdBy"]), linearDash(i["talk"]), linearDash(i["mention"]),
		linearDash(i["named"]), linearDash(i["answered"]), linearDash(told), heard}), nil
}

func issueLabels(i map[string]any) []string {
	var out []string
	for _, l := range jq.List(i["labels"]) {
		if m, ok := l.(map[string]any); ok {
			l = m["name"]
		}
		if l == nil {
			out = append(out, "")
		} else {
			out = append(out, text(l))
		}
	}
	return out
}

// issueAssignee: me, none, or a name, of those listed though not mine
func issueAssignee(i map[string]any) string {
	switch {
	case jq.Truthy(i["mine"]):
		return "me"
	case jq.Truthy(i["linked"]), jq.Truthy(i["flagged"]), jq.Truthy(i["mention"]):
		if a := linearDash(i["assignee"]); a != "-" {
			return text(a)
		}
	}
	return "none"
}

// notifyIssues: those of rows assigned to me, or talked about once done,
// since the last run
func notifyIssues(t *T, rows []string) {
	firstRun := !t.Initialized()
	seenFile := t.File("seen")
	seen := Lines(seenFile)
	var keys []string
	for _, r := range rows {
		f := strings.Split(r, "\t")
		id, title, st, kind, url, team, assignee, talk, heard := f[1], f[2], f[3], f[4], f[8], f[9], f[17], f[23], f[28]
		if assignee != "me" || heard == "yes" { // no one's: not notified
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
}

// pull: a pull request attached to a ticket. State: OPEN, DRAFT, MERGED, CLOSED
type pull struct {
	PR     string `json:"pr"` // owner/repo#number
	State  string `json:"state"`
	Title  string `json:"title"`
	Author string `json:"author"`
	Add    int    `json:"add"`
	Del    int    `json:"del"`
	At     int64  `json:"at"` // closed, else opened (epoch)
}

// prStates: by owner/repo#number; nil: not found, or not for me to see. GitHub
// unreachable: nil
func prStates(ctx context.Context, pulls []string) map[string]*pull {
	if len(pulls) == 0 {
		return map[string]*pull{}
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
		query = append(query, fmt.Sprintf(" p%d: repository(owner: $o%d, name: $r%d) { pullRequest(number: $n%d) { state isDraft title author { login } additions deletions createdAt closedAt } }", i, i, i, i))
		vars[fmt.Sprintf("o%d", i)], vars[fmt.Sprintf("r%d", i)], vars[fmt.Sprintf("n%d", i)] = owner, name, n
	}
	var out map[string]*struct {
		PullRequest *struct {
			State, Title         string
			IsDraft              bool
			Author               *struct{ Login string }
			Additions, Deletions int
			CreatedAt, ClosedAt  time.Time
		}
	}
	err = c.Query(ctx, "query("+strings.Join(decls, ", ")+") {"+strings.Join(query, "")+" }", vars, &out)
	if err != nil && !onlyHidden(err) {
		return nil
	}
	states := map[string]*pull{}
	for i, p := range pulls {
		var s *pull
		if r := out[fmt.Sprintf("p%d", i)]; r != nil && r.PullRequest != nil {
			of := r.PullRequest
			s = &pull{PR: p, State: of.State, Title: of.Title, Add: of.Additions, Del: of.Deletions}
			if s.State == "OPEN" && of.IsDraft { // closed, it's a draft still
				s.State = "DRAFT"
			}
			if of.Author != nil {
				s.Author = of.Author.Login
			}
			at := of.CreatedAt
			if !of.ClosedAt.IsZero() {
				at = of.ClosedAt
			}
			s.At = at.Unix()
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
