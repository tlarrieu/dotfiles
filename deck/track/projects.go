package track

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"deck/jq"
	"deck/linear"
	"deck/mcp"
	"deck/settings"
	"deck/source"
)

func init() { Trackers["linear-projects"] = linearProjects }

const projectsHeader = "#kind\tupdated\tid\ttitle\tstate\ttype\tpriority\testimate\tdue\turl\tteam\tproject\tspace\tparent\tlabels\tassignee\tstarted\tcycle\tdelegate\tsession\tcreated\tcreator\tmine\thealth\tprogress\tsaid"

// projectFields: a project's record's, all of projectsHeader's; mineField:
// the one telling whether I'm a member of it
var (
	projectFields = strings.Count(projectsHeader, "\t") + 1
	mineField     = projectFields - 4
)

// closedWithin: an ISO-8601 duration back, as Linear takes it
const (
	closedWithin  = "-P7D"
	closedSeconds = 7 * 24 * 3600
)

// states: the state types, open ones first; trashed: deleted, whatever its state
var states = []string{"triage", "backlog", "unstarted", "started", "completed", "canceled", "duplicate", "trashed"}

func closedState(kind string) bool { return slices.Contains(states[4:], kind) }

// linearProjects: --ticket <id>…, --project <id>…: those alone, their rows
// patched in the cache
func linearProjects(t *T, args []string) int {
	dir := filepath.Join(source.StateHome(), "linear", "projects")
	t.Setup(dir, filepath.Join(dir, "projects.tsv"), filepath.Join(dir, "patches"))
	writeLock, patches := t.File(".write"), t.File("patches")
	if len(args) > 0 && args[0] == "--cached" {
		return t.Cached()
	}
	ctx := t.Ctx()
	if len(args) > 0 && args[0] == "--ticket" {
		return ticketPatch(t, args[1:], writeLock, patches)
	}
	if len(args) > 0 && args[0] == "--project" {
		return projectPatch(t, args[1:], writeLock)
	}

	if code, ok := t.Lock(); !ok {
		return code
	}
	t.Track("linear")
	started := time.Now().Unix()

	// The portal cuts long answers short (some 24k characters): the spaces
	// first, then each one's tickets in a call of its own, side by side
	answer, err := linear.JS(ctx, spacesJS)
	var spaces struct {
		Me       any
		Projects []map[string]any
		Teams    []map[string]any
		Cycles   map[string]any
	}
	var tickets [][]any
	if err == nil {
		_ = os.WriteFile(t.File(".error"), nil, 0o644)
		if err = decodeJSON(answer, &spaces); err != nil {
			err = fmt.Errorf("linear-projects: unexpected answer: %w", err)
		}
	} else {
		_ = os.WriteFile(t.File(".error"), []byte(portalSaid(err)+"\n"), 0o644)
	}
	if err == nil {
		me := text(spaces.Me)
		type space struct{ by, id string }
		var all []space
		for _, p := range spaces.Projects {
			all = append(all, space{"project", text(p["id"])})
		}
		for _, tm := range spaces.Teams {
			all = append(all, space{"team", text(tm["id"])})
		}
		found := make([][][]any, len(all))
		errs := make([]error, len(all))
		var wg sync.WaitGroup
		for i, s := range all {
			wg.Add(1)
			go func() {
				defer wg.Done()
				found[i], errs[i] = spaceTickets(ctx, t, me, s.by, s.id, s.by+":"+s.id)
			}()
		}
		wg.Wait()
		err = worst(errs)
		order := make([]int, len(all))
		for i := range order {
			order[i] = i
		}
		slices.SortFunc(order, func(a, b int) int { return strings.Compare(strconv.Itoa(a), strconv.Itoa(b)) })
		seen := map[string]bool{}
		var rows [][]any
		for _, i := range order {
			rows = append(rows, found[i]...)
		}
		slices.SortStableFunc(rows, func(a, b []any) int { return strings.Compare(text(jq.At(a, 1)), text(jq.At(b, 1))) })
		for _, r := range rows {
			if k := text(jq.At(r, 1)); !seen[k] {
				seen[k] = true
				tickets = append(tickets, r)
			}
		}
	}
	if err != nil {
		if errors.Is(err, mcp.ErrUnconfigured) {
			b, _ := os.ReadFile(t.File(".error"))
			var lines []string
			for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
				lines = append(lines, strings.TrimPrefix(l, "mcp-portal: "))
			}
			message := strings.Join(lines, "\n")
			fmt.Fprintln(t.Errs, "linear-projects: "+message)
			_ = os.WriteFile(t.File(".misconfigured"), []byte("linear-projects: "+message+"\n"), 0o644)
			return 2
		}
		if strings.HasPrefix(err.Error(), "linear-projects: unexpected") {
			t.Complain(err)
		}
		return t.Stale()
	}
	t.Configured()

	// My teams' are known already, the others' asked for
	cycles := map[string]any{}
	maps.Copy(cycles, spaces.Cycles)
	var others []string
	for _, r := range tickets {
		if team, ok := jq.At(r, 17).(string); ok {
			if _, known := spaces.Cycles[team]; !known {
				others = append(others, team)
			}
		}
	}
	slices.Sort(others)
	if others = slices.Compact(others); len(others) > 0 {
		if b, err := linear.JS(ctx, strings.Replace(cyclesJS, "TEAMS", jsonText(others), 1)); err == nil {
			var more map[string]any
			if decodeJSON(b, &more) == nil {
				maps.Copy(cycles, more)
			}
		}
	}

	var ids []string
	for _, p := range spaces.Projects {
		ids = append(ids, text(p["id"]))
	}
	for _, r := range tickets {
		if id, ok := strings.CutPrefix(text(jq.At(r, 11)), "project:"); ok && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	facts, missed := projectFacts(ctx, text(spaces.Me), ids)

	lines := []string{projectsHeader}
	for _, p := range spaces.Projects {
		var teams []string
		for _, tm := range jq.List(p["teams"]) {
			teams = append(teams, tsvField(tm))
		}
		f := bareProject(text(p["id"]), tsvField(p["name"]), strings.Join(teams, ","), "yes")
		f[4], f[9] = tsvField(linearDash(p["status"])), tsvField(linearDash(p["url"]))
		lines = append(lines, strings.Join(f, "\t"))
	}
	for _, tm := range spaces.Teams {
		lines = append(lines, tsvLine([]any{"team", "-", tm["id"], linearDash(tm["name"]), "-", "-", "-", "-", "-", "-",
			linearDash(tm["key"]), "-", "team:" + text(tm["id"]), "-", "-", "-", "-", "-"}))
	}
	// Last updated first, ties reversed too.
	slices.SortStableFunc(tickets, func(a, b []any) int { return jqCompare(jq.At(a, 0), jq.At(b, 0)) })
	slices.Reverse(tickets)
	for _, r := range tickets {
		line, err := ticketLine(r, cycles)
		if err != nil {
			return t.Unexpected(err)
		}
		lines = append(lines, line)
	}

	// Written: those --ticket patched since we started kept (read before,
	// maybe), the older ones forgotten
	if lock, ok := flock(writeLock, 30*time.Second); ok {
		defer lock.Close()
	}
	var kept []string
	for _, l := range Lines(patches) {
		f := strings.SplitN(l, "\t", 3)
		if len(f) > 1 {
			if n, err := strconv.ParseInt(f[1], 10, 64); err == nil && n >= started {
				kept = append(kept, l)
			}
		}
	}
	_ = Replace(patches, joinLines(kept))
	lines = withFacts(withProjects(patchRows(lines, kept)), facts)
	if missed != nil { // as last known
		lines = withFacts(lines, projectLines(Lines(t.Cache)))
	}
	if err := Replace(t.Cache, joinLines(lines)); err != nil {
		return t.Failed(err)
	}
	tellDuty(t, lines)
	t.PrintCache()
	if missed != nil {
		t.Complain(missed)
		return t.Partly("projects")
	}
	return 0
}

// projectFacts: what's told of them, by id, as records
func projectFacts(ctx context.Context, me string, ids []string) (map[string][]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	answer, err := linear.JS(ctx, strings.Replace(factsJS, "ARGS", jsonText([]any{me, ids}), 1))
	if err != nil {
		return nil, err
	}
	var rows [][]any
	if err := decodeJSON(answer, &rows); err != nil {
		return nil, fmt.Errorf("linear-projects: unexpected answer: %w", err)
	}
	facts := map[string][]string{}
	for _, r := range rows {
		d := func(i int) string { return tsvField(linearDash(jq.At(r, i))) }
		f := bareProject(d(0), d(1), d(7), "-")
		f[4], f[5], f[6], f[8], f[9], f[15] = d(2), d(3), d(4), d(5), d(6), d(8)
		f[mineField+1], f[mineField+2], f[mineField+3] = d(9), d(10), d(11)
		facts[d(0)] = f
	}
	return facts, nil
}

// bareProject: a project's record, of what its tickets tell
func bareProject(id, name, teams, mine string) []string {
	f := slices.Repeat([]string{"-"}, projectFields)
	f[0], f[2], f[3], f[10], f[12], f[mineField] = "project", id, cmp.Or(name, "-"), cmp.Or(teams, "-"), "project:"+id, mine
	return f
}

// projectLines: a cache's projects, by id
func projectLines(lines []string) map[string][]string {
	out := map[string][]string{}
	for _, l := range lines {
		if f := strings.Split(l, "\t"); f[0] == "project" && len(f) == projectFields {
			out[f[2]] = f
		}
	}
	return out
}

// withFacts: the projects among lines told as facts has them, but for whether
// they're mine
func withFacts(lines []string, facts map[string][]string) []string {
	out := slices.Clone(lines)
	for i, l := range lines {
		f := strings.Split(l, "\t")
		if f[0] != "project" || len(f) != projectFields || facts[f[2]] == nil {
			continue
		}
		known := slices.Clone(facts[f[2]])
		known[mineField] = f[mineField]
		out[i] = strings.Join(known, "\t")
	}
	return out
}

// tellDuty: the new tickets of the projects I'm on duty for, notified; not
// those open as duty started, nor as a project joined it (its space key not
// seen yet). Mine: linear-issues notifies them
func tellDuty(t *T, lines []string) {
	seenFile := t.File("seen")
	duty := settings.Load().OnDuty(time.Now())
	if !duty.On() {
		_ = os.Remove(seenFile) // the next duty starts afresh
		return
	}
	seen := Lines(seenFile)
	before := slices.Clone(seen)
	var keys []string
	for _, l := range lines {
		f := strings.Split(l, "\t")
		if len(f) < 16 {
			continue
		}
		id, title, state, kind, url, team, project, space, assignee := f[2], f[3], f[4], f[5], f[9], f[10], f[11], f[12], f[15]
		switch f[0] {
		case "project", "team":
			if duty.Has(title, "") {
				keys = append(keys, space)
				markSeen(seenFile, &seen, space)
			}
		case "ticket":
			if !duty.Has(project, team) || closedState(kind) {
				continue
			}
			keys = append(keys, id)
			if markSeen(seenFile, &seen, id) && slices.Contains(before, space) && assignee != "me" {
				where := project
				if where == "-" {
					where = team
				}
				Notify("linear", "normal", "New in "+where+": "+id, title+"\n"+state+" · "+team, url, "", 0)
			}
		}
	}
	KeepSeen(seenFile, keys)
}

// spaceTickets: its state types side by side; failing, as the worst of them
// did
func spaceTickets(ctx context.Context, t *T, me, by, id, space string) ([][]any, error) {
	found := make([][][]any, len(states))
	errs := make([]error, len(states))
	var wg sync.WaitGroup
	for i, state := range states {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cursor := "-"
			for range 10 {
				code := strings.NewReplacer("ARGS", jsonText([]string{me, by, id, space, state, cursor}),
					"SESSION", sessionJS, "ROW", rowJS, "CLOSED_WITHIN", closedWithin).Replace(pageJS)
				answer, err := linear.JS(ctx, code)
				if err != nil {
					t.complainRaw(portalSaid(err))
					errs[i] = err
					return
				}
				rows, next, err := ticketPage(answer)
				if err != nil {
					t.complainRaw("jq: error: " + err.Error())
					errs[i] = err
					return
				}
				found[i] = append(found[i], rows...)
				if next == nil || *next == "-" {
					break
				}
				cursor = *next
			}
		}()
	}
	wg.Wait()
	if err := worst(errs); err != nil {
		return nil, err
	}
	var all [][]any
	for _, f := range found {
		all = append(all, f...)
	}
	return all, nil
}

// ticketPage: a page of tickets as pageJS answers it: its rows, the next
// one's cursor (nil, "-": the last)
func ticketPage(answer string) (rows [][]any, next *string, err error) {
	var page struct {
		Rows string
		Next *string
	}
	if err = decodeJSON(answer, &page); err == nil {
		err = decodeJSON(page.Rows, &rows)
	}
	return rows, page.Next, err
}

// worst: an unconfigured one, else the first
func worst(errs []error) error {
	var first error
	for _, err := range errs {
		if errors.Is(err, mcp.ErrUnconfigured) {
			return err
		}
		if first == nil {
			first = err
		}
	}
	return first
}

// toPatch: Linear's answer, err, told; the cache locked to write it in. nil:
// over, with this exit status
func (t *T) toPatch(err error, writeLock string) (lock *os.File, code int) {
	if err != nil {
		_ = os.WriteFile(t.File(".error"), []byte(portalSaid(err)+"\n"), 0o644)
		t.PrintCache()
		if errors.Is(err, mcp.ErrUnconfigured) {
			return nil, 2
		}
		return nil, 1
	}
	_ = os.WriteFile(t.File(".error"), nil, 0o644)
	lock, ok := flock(writeLock, 30*time.Second)
	if !ok {
		return nil, t.Stale()
	}
	return lock, 0
}

// ticketPatch: a ticket in none of my spaces: its row dropped. A full
// refresh under way keeps the patches
func ticketPatch(t *T, ids []string, writeLock, patches string) int {
	if len(ids) == 0 {
		fmt.Fprintln(t.Errs, "Usage: linear-projects --ticket <id>…")
		return 2
	}
	asked := strconv.FormatInt(time.Now().Unix(), 10)
	js := strings.NewReplacer("IDS", jsonText(ids), "SESSION", sessionJS, "ROW", rowJS,
		"CLOSED_SECONDS", strconv.Itoa(closedSeconds)).Replace(ticketJS)
	answer, err := linear.JS(t.Ctx(), js)
	lock, code := t.toPatch(err, writeLock)
	if lock == nil {
		return code
	}
	defer lock.Close()
	var spaces []string
	for _, l := range Lines(t.Cache) {
		if f := strings.Split(l, "\t"); (f[0] == "project" || f[0] == "team") && len(f) > 12 && f[12] != "" && !othersProject(f) {
			spaces = append(spaces, f[12])
		}
	}
	var items []struct {
		Open any
		Row  []any
	}
	if err := decodeJSON(answer, &items); err != nil {
		return t.Stale()
	}
	var fresh []string
	for _, i := range items {
		row := ""
		if jq.Truthy(i.Open) && (slices.Contains(spaces, text(jq.At(i.Row, 11))) || slices.Contains(spaces, "team:"+text(jq.At(i.Row, 17)))) {
			if row, err = ticketLine(i.Row, map[string]any{}); err != nil {
				return t.Stale()
			}
		}
		fresh = append(fresh, tsvField(jq.At(i.Row, 1))+"\t"+asked+"\t"+row)
	}
	appendLines(patches, fresh...)
	_ = Replace(t.Cache, joinLines(withProjects(patchRows(Lines(t.Cache), fresh))))
	t.PrintCache()
	return 0
}

// projectPatch: what's told of these projects, those the cache has. A full
// refresh under way asks for it last, right before it writes: not undone by it
func projectPatch(t *T, ids []string, writeLock string) int {
	if len(ids) == 0 {
		fmt.Fprintln(t.Errs, "Usage: linear-projects --project <id>…")
		return 2
	}
	me, err := linear.JS(t.Ctx(), `async () => (await whoami()).id`)
	var facts map[string][]string
	if err == nil {
		facts, err = projectFacts(t.Ctx(), strings.Trim(strings.TrimSpace(me), `"`), ids)
	}
	lock, code := t.toPatch(err, writeLock)
	if lock == nil {
		return code
	}
	defer lock.Close()
	_ = Replace(t.Cache, joinLines(withFacts(Lines(t.Cache), facts)))
	t.PrintCache()
	return 0
}

// othersProject: a project's record, one I'm no member of
func othersProject(f []string) bool {
	return f[0] == "project" && len(f) == projectFields && f[mineField] == "no"
}

// withProjects: a cache's rows, with the projects I'm no member of its
// tickets are in, before the boards, by name; those of before kept while a
// ticket is in them
func withProjects(lines []string) []string {
	listed, others, known := map[string]bool{}, map[string][]string{}, projectLines(lines)
	var out []string
	for _, l := range lines {
		f := strings.Split(l, "\t")
		if othersProject(f) {
			continue
		}
		out = append(out, l)
		if f[0] == "project" && len(f) > 12 {
			listed[f[12]] = true
		}
	}
	for _, l := range out {
		f := strings.Split(l, "\t")
		if f[0] != "ticket" || len(f) < 13 || listed[f[12]] {
			continue
		}
		if id, ok := strings.CutPrefix(f[12], "project:"); ok {
			if others[f[12]] = known[id]; known[id] == nil {
				others[f[12]] = bareProject(id, f[11], f[10], "no")
			}
		}
	}
	var rows []string
	for _, f := range others {
		rows = append(rows, strings.Join(f, "\t"))
	}
	slices.SortFunc(rows, func(a, b string) int {
		x, y := strings.Split(a, "\t"), strings.Split(b, "\t")
		return cmp.Or(strings.Compare(strings.ToLower(x[3]), strings.ToLower(y[3])), strings.Compare(x[2], y[2]))
	})
	at := slices.IndexFunc(out, func(l string) bool { return strings.HasPrefix(l, "team\t") || strings.HasPrefix(l, "ticket\t") })
	if at < 0 {
		return out
	}
	return slices.Insert(out, at, rows...)
}

// ticketLine: cycles: each team's current one, by team id (null: none;
// missing: unknown)
func ticketLine(r []any, cycles map[string]any) (string, error) {
	updated, e1 := linearEpoch(jq.At(r, 0))
	started, e2 := linearEpoch(jq.At(r, 15))
	created, e3 := linearEpoch(jq.At(r, 20))
	if err := errors.Join(e1, e2, e3); err != nil {
		return "", err
	}
	cycle := "-"
	if team := jq.At(r, 17); team != nil {
		if c := cycles[text(team)]; c != nil {
			cycle = "no"
			if jsonText(jq.At(r, 16)) == jsonText(c) {
				cycle = "yes"
			}
		}
	}
	d := func(i int) any { return linearDash(jq.At(r, i)) }
	return tsvLine([]any{"ticket", updated, jq.At(r, 1), d(2), d(3), jq.At(r, 4), jq.At(r, 5), d(6), d(7), jq.At(r, 8), d(9), d(10),
		jq.At(r, 11), d(12), d(13), d(14), linearDash(started), cycle, d(18), d(19), linearDash(created), d(21)}), nil
}

// patchRows: a cache's rows, those of patches (<id>\t<epoch>\t<its row,
// none: gone>, the last of each id) replaced, added when missing; a row's
// cycle as the cache had it when the new one can't tell (-)
func patchRows(cache, patches []string) []string {
	rows, has := map[string]string{}, map[string]bool{}
	var order []string
	for _, p := range patches {
		f := strings.SplitN(p, "\t", 3)
		row := ""
		if len(f) == 3 {
			row = f[2]
		}
		if !has[f[0]] {
			order = append(order, f[0])
			has[f[0]] = true
		}
		rows[f[0]] = row
	}
	done := map[string]bool{}
	var out []string
	for _, l := range cache {
		f := strings.Split(l, "\t")
		if len(f) > 2 && f[0] == "ticket" && has[f[2]] {
			if row := rows[f[2]]; row != "" {
				n := strings.Split(row, "\t")
				if len(n) > 17 && n[17] == "-" && len(f) > 17 && f[17] != "" {
					n[17] = f[17]
					rows[f[2]] = strings.Join(n, "\t")
				}
				out = append(out, rows[f[2]])
			}
			done[f[2]] = true
			continue
		}
		out = append(out, l)
	}
	for _, id := range order {
		if !done[id] && rows[id] != "" {
			out = append(out, rows[id])
		}
	}
	return out
}

func tsvLine(fields []any) string {
	strs := make([]string, len(fields))
	for i, f := range fields {
		strs[i] = tsvField(f)
	}
	return strings.Join(strs, "\t")
}

func joinLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// jqCompare: null first, then strings (others by their text).
func jqCompare(a, b any) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	return strings.Compare(text(a), text(b))
}

func portalSaid(err error) string {
	if said := err.Error(); strings.HasPrefix(said, "mcp-portal: ") {
		return said
	}
	return "mcp-portal: " + err.Error()
}

func (t *T) complainRaw(line string) { appendLines(t.File(".error"), line) }
