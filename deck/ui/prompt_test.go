package ui

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textarea"
)

func TestWrappedRowsAsTextarea(t *testing.T) {
	words := []string{"a", "to", "test", "EDI-REQUEST", "/home/tlarrieu/dev/acme-books/app/tasks/maintenance/duplicate.rb", "é", "日本", " ", "  "}
	rng := rand.New(rand.NewSource(1))
	for i := range 2000 {
		var b strings.Builder
		for range rng.Intn(30) {
			b.WriteString(words[rng.Intn(len(words))])
			if rng.Intn(3) > 0 {
				b.WriteString(" ")
			}
		}
		width := 5 + rng.Intn(60)
		in := textarea.New()
		in.ShowLineNumbers, in.Prompt, in.CharLimit = false, "", 0
		in.SetWidth(width)
		in.SetValue(b.String())
		in.CursorEnd()
		if got, want := wrappedRows(b.String(), in.Width()), in.LineInfo().Height; got != want {
			t.Fatalf("#%d %q at %d: %d rows, the textarea %d", i, b.String(), in.Width(), got, want)
		}
	}
}

func TestMatching(t *testing.T) {
	people := []Person{{Handle: "xbob", Rank: 0}, {Handle: "alice", Name: "Alice Bobet", Rank: 1}, {Handle: "bob", Rank: 1}}
	var got []string
	for _, p := range Matching(people, "BOB") {
		got = append(got, p.Handle)
	}
	if strings.Join(got, " ") != "xbob alice bob" && strings.Join(got, " ") != "xbob bob alice" {
		t.Errorf("%q", got)
	}
}
