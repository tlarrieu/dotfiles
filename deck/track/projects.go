package track

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"deck/linear"
	"deck/mcp"
	"deck/source"
)

func init() { Trackers["linear-projects"] = linearProjects }

// projectsHeader: linear-projects' records' fields (see
// deck help linear-projects)
const projectsHeader = "#kind\tupdated\tid\ttitle\tstate\ttype\tpriority\testimate\tdue\turl\tteam\tproject\tspace\tparent\tlabels\tassignee\tstarted\tcycle\tdelegate\tsession\tcreated\tcreator"

// closedWithin: the closed tickets listed, those updated within this (an
// ISO-8601 duration back, as Linear takes it)
const (
	closedWithin  = "-P7D"
	closedSeconds = 7 * 24 * 3600
)

// states: the state types, open ones first
var states = []string{"triage", "backlog", "unstarted", "started", "completed", "canceled", "duplicate"}

// linearProjects: the Linear projects I'm a member of, under way, and the
// boards of my teams, each with its open tickets, whoever's, and those
// closed within the week: deck's projects' view. --ticket <id>…: those
// alone, their rows patched in the cache
//
// Its usage: deck help linear-projects (help/text/linear-projects.txt)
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
		// (in the order the script's glob read them: 0, 1, 10, 11…, 2)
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
		// (unique_by(.[1]): sorted by it, the first of each kept)
		slices.SortStableFunc(rows, func(a, b []any) int { return strings.Compare(text(at(a, 1)), text(at(b, 1))) })
		for _, r := range rows {
			if k := text(at(r, 1)); !seen[k] {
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

	// The tickets' teams' current cycles: my teams' known already, the
	// others' asked for
	cycles := map[string]any{}
	for k, v := range spaces.Cycles {
		cycles[k] = v
	}
	var others []string
	for _, r := range tickets {
		if team, ok := at(r, 17).(string); ok {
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
				for k, v := range more {
					cycles[k] = v
				}
			}
		}
	}

	lines := []string{projectsHeader}
	for _, p := range spaces.Projects {
		var teams []string
		for _, tm := range list(p["teams"]) {
			teams = append(teams, tsvJoined(tm))
		}
		lines = append(lines, tsvLine([]any{"project", "-", p["id"], linearDash(p["name"]), linearDash(p["status"]),
			"-", "-", "-", "-", linearDash(p["url"]), linearDash(strings.Join(teams, ",")), "-", "project:" + text(p["id"]),
			"-", "-", "-", "-", "-"}))
	}
	for _, tm := range spaces.Teams {
		lines = append(lines, tsvLine([]any{"team", "-", tm["id"], linearDash(tm["name"]), "-", "-", "-", "-", "-", "-",
			linearDash(tm["key"]), "-", "team:" + text(tm["id"]), "-", "-", "-", "-", "-"}))
	}
	// (sort_by(.[0]) | reverse: last updated first, ties reversed too)
	slices.SortStableFunc(tickets, func(a, b []any) int { return jqCompare(at(a, 0), at(b, 0)) })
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
	var nonEmpty []string
	for _, l := range lines {
		if l != "" {
			nonEmpty = append(nonEmpty, l)
		}
	}
	if err := Replace(t.Cache, joinLines(patchRows(nonEmpty, kept))); err != nil {
		return t.Failed(err)
	}
	t.PrintCache()
	return 0
}

// spaceTickets: a space's open tickets, then those closed lately, its
// state types side by side: as JSON arrays (see pageJS); failing, as the
// worst of them did (unconfigured, else failed)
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
					"SESSION", sessionJS, "CLOSED_WITHIN", closedWithin).Replace(pageJS)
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

// worst: of failures, an unconfigured one, else the first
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

// ticketPatch: --ticket: those tickets, each as a full refresh would list
// it, in its space (one of mine; else gone, its row dropped): their rows
// replaced in the cache (added when missing), a full refresh under way
// keeping them (see patches)
func ticketPatch(t *T, ids []string, writeLock, patches string) int {
	if len(ids) == 0 {
		fmt.Fprintln(t.Errs, "Usage: linear-projects --ticket <id>…")
		return 2
	}
	asked := strconv.FormatInt(time.Now().Unix(), 10)
	code := strings.NewReplacer("IDS", jsonText(ids), "SESSION", sessionJS,
		"CLOSED_SECONDS", strconv.Itoa(closedSeconds)).Replace(ticketJS)
	answer, err := linear.JS(t.Ctx(), code)
	if err != nil {
		_ = os.WriteFile(t.File(".error"), []byte(portalSaid(err)+"\n"), 0o644)
		t.PrintCache()
		if errors.Is(err, mcp.ErrUnconfigured) {
			return 2
		}
		return 1
	}
	_ = os.WriteFile(t.File(".error"), nil, 0o644)
	lock, ok := flock(writeLock, 30*time.Second)
	if !ok {
		return t.Stale()
	}
	defer lock.Close()
	// In a space of mine (the cache's): its row, else none
	var spaces []string
	for _, l := range Lines(t.Cache) {
		if f := strings.Split(l, "\t"); (f[0] == "project" || f[0] == "team") && len(f) > 12 && f[12] != "" {
			spaces = append(spaces, f[12])
		}
	}
	var items []struct {
		Open  any
		Space any
		Row   []any
	}
	if err := decodeJSON(answer, &items); err != nil {
		return t.Stale()
	}
	var fresh []string
	for _, i := range items {
		row := ""
		if truthy(i.Open) && slices.Contains(spaces, text(i.Space)) {
			if row, err = ticketLine(i.Row, map[string]any{}); err != nil {
				return t.Stale()
			}
		}
		fresh = append(fresh, tsvJoined(at(i.Row, 1))+"\t"+asked+"\t"+row)
	}
	f, err := os.OpenFile(patches, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		_, _ = f.WriteString(joinLines(fresh))
		f.Close()
	}
	_ = Replace(t.Cache, joinLines(patchRows(Lines(t.Cache), fresh)))
	t.PrintCache()
	return 0
}

// ticketLine: a ticket's fields (see pageJS) as its record; cycles: each
// team's current cycle, by team id (null: none; missing: unknown)
func ticketLine(r []any, cycles map[string]any) (string, error) {
	updated, e1 := linearEpoch(at(r, 0))
	started, e2 := linearEpoch(at(r, 15))
	created, e3 := linearEpoch(at(r, 20))
	if err := errors.Join(e1, e2, e3); err != nil {
		return "", err
	}
	cycle := "-"
	if team := at(r, 17); team != nil {
		if c := cycles[text(team)]; c != nil {
			cycle = "no"
			if jsonText(at(r, 16)) == jsonText(c) {
				cycle = "yes"
			}
		}
	}
	d := func(i int) any { return linearDash(at(r, i)) }
	return tsvLine([]any{"ticket", updated, at(r, 1), d(2), d(3), at(r, 4), at(r, 5), d(6), d(7), at(r, 8), d(9), d(10),
		at(r, 11), d(12), d(13), d(14), linearDash(started), cycle, d(18), d(19), linearDash(created), d(21)}), nil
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

// tsvLine: fields as a record's line (see tsvField), tab separated
func tsvLine(fields []any) string {
	strs := make([]string, len(fields))
	for i, f := range fields {
		strs[i] = tsvField(f)
	}
	return strings.Join(strs, "\t")
}

// tsvJoined: a value as jq's join has it (null: "")
func tsvJoined(v any) string {
	if v == nil {
		return ""
	}
	return text(v)
}

// joinLines: lines, each ended
func joinLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// jqCompare: jq's order, for what tickets' first fields hold: null first,
// then strings (others by their text)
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

// portalSaid: a portal call's failure, as mcp-portal said it
func portalSaid(err error) string {
	if said := err.Error(); strings.HasPrefix(said, "mcp-portal: ") {
		return said
	}
	return "mcp-portal: " + err.Error()
}

// complainRaw: a line added to .error, as it is
func (t *T) complainRaw(line string) { appendLine(t.File(".error"), line) }
