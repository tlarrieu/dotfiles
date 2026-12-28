package track

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"deck/settings"
	"deck/source"
)

func init() { Trackers["service-status"] = serviceStatus }

const statusHeader = "#service\timpact\tsince\turl\tparts\ttitle"

// statusHTTP: tests: a fake one
var statusHTTP = &http.Client{Timeout: 10 * time.Second}

// service: parts: those I rely on, as its page names them (or part of it),
// and as told; others: words of the titles telling the rest, as an incident
// often names no part.
type service struct {
	name, page string
	followed   func(settings.Settings) bool
	parts      [][2]string
	others     []string
}

var services = []service{
	{"GitHub", "https://www.githubstatus.com", func(s settings.Settings) bool { return len(s.GitHub.Repos) > 0 },
		[][2]string{{"Git Operations", "Git"}, {"API Requests", "API"}, {"Pull Requests", "pull requests"}, {"Actions", "Actions"}, {"Webhooks", "webhooks"}},
		[]string{"Copilot", "Codespaces"}},
	{"Linear", "https://linearstatus.com", func(s settings.Settings) bool { return s.Linear.MCP != "" },
		[][2]string{{"Linear application", "app"}, {"Linear API", "API"}}, nil},
}

type incident struct {
	ID, Name, Impact, Status, Shortlink string
	CreatedAt                           string `json:"created_at"`
	Components                          []struct{ Name string }
}

func (i incident) serious() bool { return i.Impact == "major" || i.Impact == "critical" }

// open: the page's own overall status isn't to be trusted: all operational,
// incidents open
func (s service) open(ctx context.Context) ([]incident, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.page+"/api/v2/summary.json", nil)
	if err != nil {
		return nil, err
	}
	r, err := statusHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %d", s.page, r.StatusCode)
	}
	var a struct {
		Incidents  *[]incident
		Status     struct{ Indicator string }
		Components []struct{ Status string }
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&a); err != nil {
		return nil, fmt.Errorf("%s: %w", s.page, err)
	}
	if a.Incidents == nil {
		// Linear's leaves them out when there are none: all clear only if the
		// rest of the answer tells so, lest it be one that changed
		if a.Status.Indicator != "none" || len(a.Components) == 0 ||
			slices.ContainsFunc(a.Components, func(c struct{ Status string }) bool { return c.Status != "operational" }) {
			return nil, fmt.Errorf("%s: no incidents told", s.page)
		}
		return nil, nil
	}
	return slices.DeleteFunc(*a.Incidents, func(i incident) bool {
		return i.Status == "resolved" || i.Status == "postmortem" || i.Impact == "maintenance"
	}), nil
}

// mine: whether i touches what I rely on, and what of it; no part named: it
// may
func (s service) mine(i incident) ([]string, bool) {
	var parts []string
	for _, p := range s.parts {
		if slices.ContainsFunc(i.Components, func(c struct{ Name string }) bool { return strings.Contains(c.Name, p[0]) }) {
			parts = append(parts, p[1])
		}
	}
	if len(i.Components) > 0 {
		return parts, len(parts) > 0
	}
	return nil, !slices.ContainsFunc(s.others, func(o string) bool { return strings.Contains(i.Name, o) })
}

// link: from the page's answer to the browser: https alone
func (s service) link(i incident) string {
	if strings.HasPrefix(i.Shortlink, "https://") {
		return breaks.Replace(i.Shortlink)
	}
	return s.page
}

// serviceStatus: serious ones (major, critical) notified, once each, then
// once over
func serviceStatus(t *T, args []string) int {
	dir := filepath.Join(source.StateHome(), "status")
	t.Setup(dir, filepath.Join(dir, "incidents.tsv"), filepath.Join(dir, "serious"))
	if len(args) > 0 && args[0] == "--cached" {
		return t.Cached()
	}
	if code, ok := t.Lock(); !ok {
		return code
	}
	t.Track("status")

	conf := settings.Load()
	found, errs := make([][]incident, len(services)), make([]error, len(services))
	var wg sync.WaitGroup
	for i, s := range services {
		if s.followed(conf) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				found[i], errs[i] = s.open(t.Ctx())
			}()
		}
	}
	wg.Wait()

	was, told := Lines(t.Cache), Lines(t.File("serious"))
	var rows, serious []string // serious: those notified: id, service, title, url
	failed := false
	for i, s := range services {
		if errs[i] != nil { // as last known
			t.Complain(errs[i])
			failed = true
			for _, l := range was {
				if strings.HasPrefix(l, s.name+"\t") {
					rows = append(rows, l)
				}
			}
		}
		for _, in := range found[i] {
			parts, mine := s.mine(in)
			if !mine {
				continue
			}
			since, _ := epoch(in.CreatedAt)
			title := cmp.Or(breaks.Replace(in.Name), "Incident")
			rows = append(rows, strings.Join([]string{s.name, cmp.Or(breaks.Replace(in.Impact), "none"), strconv.FormatInt(since, 10), s.link(in),
				cmp.Or(strings.Join(parts, ", "), "-"), title}, "\t"))
			if in.serious() && !slices.ContainsFunc(told, func(l string) bool { return strings.HasPrefix(l, in.ID+"\t") }) {
				body := title
				if len(parts) > 0 {
					body += "\n" + strings.Join(parts, ", ")
				}
				Notify("status", "critical", s.name+" incident", body, s.link(in), "", 0)
				serious = append(serious, strings.Join([]string{breaks.Replace(in.ID), s.name, title, s.link(in)}, "\t"))
			}
		}
		for _, l := range told {
			f := strings.Split(l, "\t")
			switch {
			case len(f) < 4 || f[1] != s.name:
			case errs[i] != nil || slices.ContainsFunc(found[i], func(in incident) bool { return in.ID == f[0] }):
				serious = append(serious, l)
			case s.followed(conf):
				Notify("status", "normal", s.name+" incident over", f[2], f[3], "", 0)
			}
		}
	}
	slices.SortStableFunc(rows, func(a, b string) int { return cmp.Compare(gravity(b), gravity(a)) })
	_ = Replace(t.File("serious"), joinLines(serious))
	if failed {
		if err := t.WriteCache(append([]string{statusHeader}, rows...)); err == nil && t.changed {
			Emit("service-status::changed")
		}
		return t.Stale()
	}
	return t.Publish(append([]string{statusHeader}, rows...), "service-status::changed")
}

func gravity(row string) int {
	f := strings.Split(row, "\t")
	return slices.Index([]string{"none", "minor", "major", "critical"}, f[1])
}
