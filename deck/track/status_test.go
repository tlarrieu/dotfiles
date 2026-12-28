package track

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

type statusWorld struct {
	*world
	open  map[string]any // incidents, by host (nil: an answer without any)
	asked []string
	down  string // the host not answering
	parts []obj  // the components answered with no incidents (Linear's, none open)
}

func newStatusWorld(t *testing.T, settings string) *statusWorld {
	w := &statusWorld{world: newWorld(t, settings), open: map[string]any{ghStatus: []obj{}, liStatus: []obj{}}}
	mu := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu <- struct{}{}
		defer func() { <-mu }()
		host := r.Header.Get("Asked-Host")
		w.asked = append(w.asked, host)
		if r.URL.Path != "/api/v2/summary.json" || host == w.down {
			http.Error(rw, "down", http.StatusBadGateway)
			return
		}
		told := obj{"status": obj{"indicator": "none"}, "incidents": w.open[host]}
		if w.open[host] == nil {
			delete(told, "incidents")
			told["components"] = w.parts
		}
		answer(rw, told)
	}))
	was := statusHTTP
	statusHTTP = &http.Client{Transport: toServer{srv}}
	t.Cleanup(func() { statusHTTP = was; srv.Close() })
	return w
}

const (
	ghStatus = "www.githubstatus.com"
	liStatus = "linearstatus.com"
	both     = `{"github": {"repos": ["acme/api"]}, "linear": {"mcp": "https://mcp.example.com"}}`
)

func opened(id, impact, name string, parts ...string) obj {
	var on []any
	for _, p := range parts {
		on = append(on, obj{"name": p})
	}
	return obj{"id": id, "impact": impact, "name": name, "status": "investigating", "shortlink": "https://stspg.example/" + id,
		"created_at": "2026-12-28T10:09:10.000Z", "components": on}
}

func (w *statusWorld) run() result { return w.track("service-status") }

func TestServiceStatus(t *testing.T) {
	w := newStatusWorld(t, both)
	resolved := opened("r", "major", "Over", "Actions")
	resolved["status"] = "resolved"
	linear := opened("l", "minor", "Slow to connect")
	linear["components"], linear["shortlink"] = nil, nil
	w.open[liStatus] = []obj{linear}
	w.open[ghStatus] = []obj{resolved, opened("p", "critical", "Pages down", "Pages"), opened("c", "major", "Copilot slow"),
		opened("a", "minor", "Late runs", "Actions", "Pages", "Git Operations")}
	r := w.fine(w.run(), "minor ones")
	w.same("minor ones", r.columns("service", "impact", "since", "url", "parts", "title"),
		"GitHub minor 1798452550 https://stspg.example/a Git, Actions Late runs",
		"Linear minor 1798452550 https://linearstatus.com - Slow to connect")

	down := opened("a", "major", "No runs", "Actions")
	w.open[ghStatus] = []obj{down}
	w.fine(w.run(), "graver", "critical|GitHub incident|No runs Actions|https://stspg.example/a|-|-")
	down["name"], down["impact"] = "Some runs", "minor"
	w.fine(w.run(), "told already")

	// Not answering: as last known, nothing over
	w.down = ghStatus
	if r := w.run(); r.code != 1 || r.told != nil || len(r.rows) != 2 {
		t.Errorf("GitHub's not answering: %d %q %q", r.code, r.told, r.rows)
	}
	w.down, w.open[ghStatus] = "", nil
	if r := w.run(); r.code != 1 || r.told != nil || len(r.rows) != 2 {
		t.Errorf("no incidents in its answer: %d %q %q", r.code, r.told, r.rows)
	}
	w.open[ghStatus], w.open[liStatus] = []obj{}, []obj{}
	if r := w.fine(w.run(), "over", "normal|GitHub incident over|No runs|https://stspg.example/a|-|-"); len(r.rows) != 0 {
		t.Errorf("over: %q", r.rows)
	}
	w.fine(w.run(), "over since")
}

// None open, Linear's page leaves the incidents out: over, if all of its
// parts are operational
func TestServiceStatusLeftOut(t *testing.T) {
	w := newStatusWorld(t, both)
	w.open[liStatus] = []obj{opened("l", "major", "Down", "US Region – Linear API")}
	w.fine(w.run(), "down", "critical|Linear incident|Down API|https://stspg.example/l|-|-")
	w.open[liStatus], w.parts = nil, []obj{{"status": "operational"}, {"status": "degraded_performance"}}
	if r := w.run(); r.code != 1 || r.told != nil || len(r.rows) != 1 {
		t.Errorf("a part degraded: %d %q %q", r.code, r.told, r.rows)
	}
	w.parts[1]["status"] = "operational"
	if r := w.fine(w.run(), "over", "normal|Linear incident over|Down|https://stspg.example/l|-|-"); len(r.rows) != 0 {
		t.Errorf("over: %q", r.rows)
	}
}

// Those followed alone; a link that isn't one: its page
func TestServiceStatusFollowed(t *testing.T) {
	w := newStatusWorld(t, `{"github": {"repos": ["acme/api"]}}`)
	odd := opened("a", "minor", "Late\truns")
	odd["shortlink"] = "javascript:alert(1)"
	w.open[ghStatus] = []obj{odd}
	r := w.fine(w.run(), "GitHub alone")
	w.same("asked", w.asked, ghStatus)
	w.same("rows", r.columns("url", "title"), "https://www.githubstatus.com Late runs")
}
