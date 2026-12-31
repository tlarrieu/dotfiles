package track

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	"deck/github"
)

// world: a tracker's, in a home of its own, its notifications logged instead
// of shown
type world struct {
	t         *testing.T
	home, log string
}

func newWorld(t *testing.T, settings string) *world {
	t.Helper()
	home := t.TempDir()
	w := &world{t: t, home: home, log: filepath.Join(home, "notified")}
	bin := filepath.Join(home, "bin")
	for name, script := range map[string]string{
		// $7…: urgency, title, body, url, repo, number (see Notify)
		"setsid": `if [ "$2" = sh ]; then
  printf '%s|%s|%s|%s|%s|%s\n' "$7" "$8" "$(printf %s "$9" | tr '\n' ' ')" "${10}" "${11}" "${12}"
else
  shift; echo "ran ${*#$DECK_BIN }"
fi >> "$NOTIFIED"`,
		"notify-send":    `echo "notify-send" >> "$NOTIFIED"`,
		"awesome-client": ``,
	} {
		write(t, filepath.Join(bin, name), "#!/bin/sh\n"+script+"\n")
	}
	write(t, filepath.Join(home, "config", "deck", "settings.json"), settings)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("NOTIFIED", w.log)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("DECK_BIN", "")
	return w
}

func (w *world) state(path ...string) string {
	return filepath.Join(append([]string{w.home, "state"}, path...)...)
}

// fakeDeck: the deck the trackers run, a shell script
func (w *world) fakeDeck(script string) {
	bin := filepath.Join(w.home, "bin", "deck")
	write(w.t, bin, "#!/bin/sh\n"+script+"\n")
	w.t.Setenv("DECK_BIN", bin)
}

type toServer struct{ srv *httptest.Server }

func (s toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	u, _ := url.Parse(s.srv.URL)
	r = r.Clone(r.Context())
	r.Header.Set("Asked-Host", r.URL.Host)
	r.URL.Scheme, r.URL.Host = u.Scheme, u.Host
	return http.DefaultTransport.RoundTrip(r)
}

func (w *world) fakeGitHub(serve http.HandlerFunc) {
	w.t.Helper()
	srv := httptest.NewServer(serve)
	c, err := github.New(api.ClientOptions{Host: "github.com", AuthToken: "t0ken", Transport: toServer{srv}})
	if err != nil {
		w.t.Fatal(err)
	}
	was := gitHub
	gitHub = func() (*github.Client, error) { return c, nil }
	w.t.Cleanup(func() { gitHub = was; srv.Close() })
}

type asked struct {
	Query     string
	Variables map[string]any
}

func question(r *http.Request) (q asked) {
	body, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(body, &q)
	return q
}

func answer(rw http.ResponseWriter, data any) {
	rw.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(rw).Encode(data)
}

// result: rows: its header left out
type result struct {
	code       int
	head       []string
	rows, told []string
	errs       string
}

func (w *world) track(name string, args ...string) result {
	w.t.Helper()
	_ = os.Remove(w.log)
	var out, errs bytes.Buffer
	r := result{code: Main(append([]string{name}, args...), &out, &errs), errs: errs.String()}
	for _, l := range strings.Split(strings.TrimRight(out.String(), "\n"), "\n") {
		if h, ok := strings.CutPrefix(l, "#"); ok {
			r.head = strings.Split(h, "\t")
		} else if l != "" {
			r.rows = append(r.rows, l)
		}
	}
	r.told = Lines(w.log)
	return r
}

// columns: those named, of each row, space separated
func (r result) columns(names ...string) []string {
	var out []string
	for _, l := range r.rows {
		f := strings.Split(l, "\t")
		var got []string
		for _, n := range names {
			v := "?"
			if i := slices.Index(r.head, n); i >= 0 && i < len(f) {
				v = f[i]
			}
			got = append(got, v)
		}
		out = append(out, strings.Join(got, " "))
	}
	return out
}

func (w *world) same(when string, got []string, want ...string) {
	w.t.Helper()
	if !slices.Equal(got, want) {
		w.t.Errorf("%s: got\n%s\nwant\n%s", when, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// fine: a run that ends well, notifying want alone
func (w *world) fine(r result, when string, want ...string) result {
	w.t.Helper()
	if r.code != 0 {
		w.t.Errorf("%s: exit %d %s", when, r.code, r.errs)
	}
	w.same(when+": told", r.told, want...)
	return r
}

// stale: a run that fails, its rows those of the last one, why said to
// awesome and deck
func (w *world) stale(r result, dir, when, why string) {
	w.t.Helper()
	b, _ := os.ReadFile(filepath.Join(dir, ".stale"))
	if got := strings.TrimSpace(string(b)); r.code != 1 || r.told != nil || !strings.HasPrefix(got, why) {
		w.t.Errorf("%s: exit %d, told %q, stale %q, want %q", when, r.code, r.told, got, why)
	}
}

// started: ago's now: the same date each time a test asks for it, a second
// passing in between or not (a request is known by its date)
var started = time.Now()

func ago(d time.Duration) string { return started.Add(-d).UTC().Format(time.RFC3339) }

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o755); err != nil {
		t.Fatal(err)
	}
}
