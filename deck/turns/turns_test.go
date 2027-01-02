package turns

import (
	"deck/glyphs"
	"deck/theme"
	"deck/transcript"
	"deck/ui"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func plainText(lines []string) string { return ansi.Strip(strings.Join(lines, "\n")) }

func entry(kind transcript.Kind, name, text string) transcript.Entry {
	return transcript.Entry{Kind: kind, Name: name, Text: text}
}

func colorsOn(t *testing.T, p termenv.Profile) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(p)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
}

// A card each turn: the prompt, a rule under it, then its answer; no blank
// line at their ends. What came before a prompt is a card of its own.
func TestTranscriptCards(t *testing.T) {
	e := func(kind transcript.Kind, text string) transcript.Entry {
		return transcript.Entry{Kind: kind, Text: text}
	}
	got := plainText(renderTranscript([]transcript.Entry{
		e(transcript.Text, "resumed"),
		e(transcript.Prompt, "first"), e(transcript.Text, "an answer"),
		{Kind: transcript.Tool, Name: "Grep", Text: "TODO"}, {Kind: transcript.Result, Text: "x.go:1"},
		e(transcript.Prompt, "second"),
	}, 30))
	want := strings.Join([]string{
		"╭────────────────────────────╮",
		"│ \uf5ee resumed                  │",
		"╰────────────────────────────╯",
		"╭────────────────────────────╮",
		"│ " + glyphs.Prompt + " first                    │",
		"├────────────────────────────┤",
		"│ \uf5ee an answer                │",
		"│                            │",
		"│ \uf5f6 Grep TODO                │",
		"│ ╰─ x.go:1                  │",
		"╰────────────────────────────╯",
		"╭────────────────────────────╮",
		"│ " + glyphs.Prompt + " second                   │",
		"╰────────────────────────────╯",
	}, "\n")
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// One tool alone is not folded.
func TestToolsFolded(t *testing.T) {
	e := func(kind transcript.Kind, name, text string, failed bool) transcript.Entry {
		return transcript.Entry{Kind: kind, Name: name, Text: text, Error: failed}
	}
	lines := renderTranscript([]transcript.Entry{
		e(transcript.Tool, "Bash", "ls", false), e(transcript.Result, "", "a", false),
		e(transcript.Tool, "Read", "a.go", false), e(transcript.Tool, "Bash", "make", false),
		e(transcript.Result, "", "", false), e(transcript.Result, "", "boom", true),
		e(transcript.Tool, "mcp__x__y", "", false),
		e(transcript.Text, "", "done", false),
		e(transcript.Tool, "Grep", "TODO", false), e(transcript.Result, "", "x.go:1", false),
	}, 80)
	got := strings.Join(ui.Uncopied(lines), "\n")
	if want := "\uf5ee Ran 2 commands, read 1 file, used 1 tool, 1 failed · h to show"; !strings.Contains(got, want) {
		t.Errorf("no %q in:\n%s", want, got)
	}
	if strings.Contains(got, "make") || strings.Contains(got, "boom") {
		t.Errorf("folded tools shown:\n%s", got)
	}
	if !strings.Contains(got, "Grep TODO") || !strings.Contains(got, "x.go:1") {
		t.Errorf("a tool alone folded:\n%s", got)
	}
}

// The last prompt and its answer stay as they are; the rest is faint without
// a theme.
func TestTranscriptPastFaint(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	defer func(s, p lipgloss.Style) { theme.Soft, theme.Past = s, p }(theme.Soft, theme.Past)
	theme.Soft, theme.Past = theme.Dim, theme.Dim
	e := func(kind transcript.Kind, text string) transcript.Entry {
		return transcript.Entry{Kind: kind, Text: text}
	}
	turns := transcriptTurns([]transcript.Entry{
		e(transcript.Prompt, "first"), e(transcript.Text, "an `old` answer"),
		e(transcript.Prompt, "second"), e(transcript.Text, "a `step` on the way"),
		entry(transcript.Tool, "Bash", "ls"), entry(transcript.Result, "", "a"),
		entry(transcript.Tool, "Read", "a.go"), entry(transcript.Result, "", "b"),
		e(transcript.Text, "and one more"),
		entry(transcript.Tool, "Grep", "TODO"), entry(transcript.Result, "", "x.go:1"),
		e(transcript.Text, "the `new` one"),
	}, 40, false)
	if len(turns) != 2 {
		t.Fatalf("%d turns, want 2", len(turns))
	}
	for _, l := range append(turns[0], turns[1]...) {
		if l == ui.CardRule {
			continue
		}
		plain := ansi.Strip(l)
		old := !strings.Contains(plain, "second") && !strings.Contains(plain, "new") &&
			!strings.Contains(plain, "step") && !strings.Contains(plain, "one more")
		if l != "" && strings.HasPrefix(l, "\x1b[2m") != old {
			t.Errorf("%q: faint %v, want %v", plain, !old, old)
		}
		if old && l != "" && strings.Count(l, "\x1b[0m") != 1 {
			t.Errorf("%q: faint not kept after a reset: %q", plain, l)
		}
	}
}

// Earlier turns' prompts and answers are not faint; their tools and what
// they returned are.
func TestPastSaid(t *testing.T) {
	wasPast := theme.Past
	colorsOn(t, termenv.TrueColor)
	defer func() { theme.Past = wasPast }()
	theme.Past = lipgloss.NewStyle().Foreground(lipgloss.Color("#646464"))
	on := "\x1b[38;2;100;100;100m"
	e := entry
	turns := transcriptTurns([]transcript.Entry{
		e(transcript.Prompt, "", "old ask"), e(transcript.Text, "", "old answer"),
		e(transcript.Tool, "Bash", "make"), e(transcript.Result, "", "built"),
		e(transcript.Prompt, "", "new ask"), e(transcript.Text, "", "new answer"),
	}, 60, false)
	for _, l := range append(turns[0], turns[1]...) {
		p := ansi.Strip(l)
		if p == "" || l == ui.CardRule {
			continue
		}
		said, past := strings.Contains(p, "ask") || strings.Contains(p, "answer"), !strings.Contains(p, "new")
		if strings.HasPrefix(l, on) != (said && past) || strings.HasPrefix(l, "\x1b[2m") != !said {
			t.Errorf("%q", l)
		}
	}
	if got := toned("a"+theme.Dim.Render("b")+"c", theme.Past); got != on+"a\x1b[2mb\x1b[0m"+on+"c\x1b[0m" {
		t.Errorf("%q", got)
	}
}

// The last turn's tools sit between its text and what's faint; without a
// theme, faint.
func TestLastCallsSoft(t *testing.T) {
	wasSoft := theme.Soft
	colorsOn(t, termenv.TrueColor)
	defer func() { theme.Soft = wasSoft }()
	e := entry
	entries := []transcript.Entry{
		e(transcript.Prompt, "", "first"), e(transcript.Tool, "Bash", "old"), e(transcript.Result, "", "past"),
		e(transcript.Prompt, "", "second"), e(transcript.Tool, "Bash", "make"), e(transcript.Result, "", "built"),
		e(transcript.Text, "", "so far"), e(transcript.Tool, "Read", "a.go"), e(transcript.Tool, "Bash", "ls"),
	}
	line := func(open bool, what string) string {
		t.Helper()
		for _, turn := range transcriptTurns(entries, 60, open) {
			for _, l := range turn {
				if strings.Contains(ansi.Strip(l), what) {
					return l
				}
			}
		}
		t.Fatalf("no %q", what)
		return ""
	}
	theme.Soft = lipgloss.NewStyle().Foreground(lipgloss.Color("#646464"))
	on := "\x1b[38;2;100;100;100m"
	for _, open := range []bool{false, true} {
		if l := ui.Uncopied([]string{line(open, "make")})[0]; !strings.Contains(l, on+" make") || strings.Contains(l, "\x1b[2m") {
			t.Errorf("open %v, a call: %q", open, l)
		}
		for _, what := range []string{"old", "built"} {
			if l := line(open, what); !strings.HasPrefix(l, "\x1b[2m") || strings.Contains(l, on) {
				t.Errorf("open %v, %s not faint: %q", open, what, l)
			}
		}
		if l := line(open, "so far"); strings.Contains(l, on) || strings.Contains(l, "\x1b[2m") {
			t.Errorf("open %v, its text: %q", open, l)
		}
	}
	if l := line(false, "Read 1 file"); !strings.Contains(l, on+"Read 1 file") {
		t.Errorf("folded: %q", l)
	}
	theme.Soft = theme.Dim
	if l := line(false, "make"); !strings.HasPrefix(l, "\x1b[2m") {
		t.Errorf("no theme: %q", l)
	}
}

// Calls made at once: one line down their results, unfolded by h or by the
// search
func TestResultsInARow(t *testing.T) {
	entries := []transcript.Entry{{Kind: transcript.Tool, Name: "Bash", Text: "a", Input: `{"command":"a"}`},
		{Kind: transcript.Tool, Name: "Bash", Text: "b", Input: `{"command":"b"}`},
		{Kind: transcript.Result, Text: "one\ntwo", Lines: 2}, {Kind: transcript.Result, Text: "three\nfour", Lines: 2}}
	want := glyphs.Bullet + " Bash a\n" + glyphs.BulletTie + " Bash b\n├─ one\n│  two\n│\n╰─ three\n   four"
	trimmed := func(lines []string) string {
		for i, l := range lines {
			lines[i] = strings.TrimRight(ansi.Strip(l), " ")
		}
		return strings.TrimSpace(strings.Join(lines, "\n"))
	}
	turns := turnsIn(entries, 60, View{Open: true})
	if len(turns) != 1 || trimmed(turns[0]) != want {
		t.Errorf("open: %q, want %q", turns, want)
	}
	if got := trimmed(WholeRun(entries, 60)); got != want {
		t.Errorf("found: %q, want %q", got, want)
	}
}

// The hint unfolding a failure is dimmer than the rest of the line.
func TestToolsHintDimmer(t *testing.T) {
	wasSoft := theme.Soft
	colorsOn(t, termenv.TrueColor)
	defer func() { theme.Soft = wasSoft }()
	theme.Soft = lipgloss.NewStyle().Foreground(lipgloss.Color("#777777"))
	tool := transcript.Entry{Kind: transcript.Tool, Name: "Bash", Text: "make"}
	lines := transcriptTurns([]transcript.Entry{{Kind: transcript.Prompt, Text: "Go"}, tool, tool, {Kind: transcript.Result, Text: "boom", Error: true}}, 60, false)[0]
	line := lines[len(lines)-1]
	if hint := strings.TrimSuffix(hintTools(), "\x1b[0m"); !strings.HasPrefix(hint, "\x1b[2;") || !strings.Contains(line, hint) {
		t.Errorf("not dimmer: %q", line)
	}
}

// A failure's output shows whole, wrapped; a success's is cut to its first
// lines.
func TestFailureWhole(t *testing.T) {
	long := strings.Repeat("word ", 30) + "tail"
	text := strings.Repeat("line\n", 30) + long + "\nend"
	turn := func(failed, open bool) string {
		return plainText(transcriptTurns([]transcript.Entry{{Kind: transcript.Tool, Name: "Bash", Text: "make", Input: `{"command":"make"}`},
			{Kind: transcript.Result, Text: text, Lines: 32, Error: failed}}, 60, open)[0])
	}
	if got := turn(true, true); !strings.Contains(got, "tail") || !strings.Contains(got, "end") || strings.Contains(got, "…") {
		t.Errorf("a failure cut:\n%s", got)
	}
	if got := turn(false, true); strings.Contains(got, "tail") || !strings.Contains(got, "… +20 lines") {
		t.Errorf("a success not cut:\n%s", got)
	}
	for _, failed := range []bool{true, false} {
		if got := turn(failed, false); !strings.Contains(got, "… +31 lines · h to show") {
			t.Errorf("a tool alone, folded (failed: %v), no key told:\n%s", failed, got)
		}
	}
}

// Told whatever the prompt's length: under it on its card with no room left
func TestCancelledFits(t *testing.T) {
	for _, prompt := range []string{"Short", strings.Repeat("word ", 7), strings.Repeat("word ", 60)} {
		card := cancelledAfter(ui.Wrap(strings.TrimSpace(prompt), 36, theme.Bold), 36, theme.Bold)
		if last := card[len(card)-1]; !strings.HasSuffix(ansi.Strip(last), "cancelled") || ui.Width(last) > 36 {
			t.Errorf("on its card: %q", card)
		}
	}
}

// A prompt scrolled out of sight is pinned atop, its answer cut to 3 lines
// at most with …; what's under it stays where it was.
func TestPinPrompt(t *testing.T) {
	const width, room = 40, 12
	e := func(kind transcript.Kind, text string) transcript.Entry {
		return transcript.Entry{Kind: kind, Text: text}
	}
	answer := strings.Repeat("some\n\n", 12) + "end"
	for _, long := range []bool{false, true} {
		second := "second"
		if long {
			second += strings.Repeat(" word", 40)
		}
		full := renderTranscript([]transcript.Entry{e(transcript.Prompt, "first"), e(transcript.Text, answer),
			e(transcript.Prompt, second), e(transcript.Text, answer)}, width)
		pins := map[string]int{}
		for start := 0; start+room <= len(full); start++ {
			window := ui.Torn(full[start:start+room:start+room], start, len(full)-start-room, width)
			got, _ := PinPrompt(full, start, window, width)
			if len(got) != room {
				t.Fatalf("at %d: %d lines", start, len(got))
			}
			for _, l := range got {
				if ui.Width(l) != width {
					t.Errorf("at %d: %q, %d wide", start, ansi.Strip(l), ui.Width(l))
				}
			}
			head := ansi.Strip(got[1])
			if strings.Join(got, "\n") == strings.Join(window, "\n") {
				continue
			}
			n := slices.IndexFunc(got, func(l string) bool { return strings.HasPrefix(ansi.Strip(l), "├") })
			if n < 2 || n > 1+PinnedLines || !strings.Contains(ansi.Strip(got[0]), "↑ "+strconv.Itoa(start)) ||
				strings.Join(got[n+1:], "\n") != strings.Join(window[n+1:], "\n") {
				t.Errorf("at %d:\n%s", start, plainText(got))
			}
			for _, p := range []string{"first", "second"} {
				if strings.Contains(head, glyphs.Prompt+" "+p) {
					pins[p]++
				}
			}
			if strings.Contains(head, "second") && strings.Contains(ansi.Strip(got[n-1]), "…") != long {
				t.Errorf("at %d, long %v: %q", start, long, ansi.Strip(got[n-1]))
			}
		}
		if pins["first"] == 0 || pins["second"] == 0 {
			t.Errorf("long %v, pinned: %v", long, pins)
		}
		end := len(full) - room
		if lines, _ := PinPrompt(full, end, full[end:], width); !strings.Contains(ansi.Strip(lines[1]), glyphs.Prompt+" second") {
			t.Errorf("at its end, not pinned: %q", ansi.Strip(lines[1]))
		}
	}
	card := ui.CardBox(append(append(cancelledAfter(ui.Wrap(glyphs.Prompt+strings.Repeat(" word", 40), width-4, theme.Bold), width-4, theme.Bold), ui.CardRule),
		strings.Split(strings.Repeat("x\n", 20), "\n")...), width)
	if got, _ := PinPrompt(card, 12, card[12:24], width); !strings.Contains(ansi.Strip(got[3]), "…"+cancelled) || ui.Width(got[3]) != width {
		t.Errorf("cancelled not told: %q", ansi.Strip(got[3]))
	}
	if got, _ := PinPrompt(card, 1, card[1:13], width); strings.Join(got, "") != strings.Join(card[1:13], "") {
		t.Error("a long prompt in sight still, pinned")
	}
}

func renderTranscript(entries []transcript.Entry, width int) []string {
	cards, _, last := Draw(entries, width, View{})
	return append(cards, last...)
}

func transcriptTurns(entries []transcript.Entry, width int, open bool) [][]string {
	return turnsIn(entries, width, View{Open: open})
}
