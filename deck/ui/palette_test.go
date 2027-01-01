package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func writeTheme(t *testing.T, file, text string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The palette follows the variant coloriage links theme.json to
func TestPaletteSwitch(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		writeTheme(t, filepath.Join(dir, name), text)
	}
	link := func(variant string) {
		theme := filepath.Join(dir, "theme.json")
		_ = os.Remove(theme)
		if err := os.Symlink(filepath.Join(dir, variant+".json"), theme); err != nil {
			t.Fatal(err)
		}
	}
	write("light.json", `{"accent": "#28579e", "band": "#b4bdc5", "bg": "#f1e9d6", "prompt": "#e5ddc9"}`)
	write("dark.json", `{"accent": "#6ba6f0", "band": "#303f52", "bg": "#17140f", "fg": "#d0cbc2"}`)

	link("light")
	light := LoadTheme(filepath.Join(dir, "theme.json"))
	link("dark")
	dark := LoadTheme(filepath.Join(dir, "theme.json"))

	if got := light.Band.GetBackground(); got != lipgloss.Color("#b4bdc5") {
		t.Errorf("light band %v", got)
	}
	if got := dark.Band.GetBackground(); got != lipgloss.Color("#303f52") {
		t.Errorf("dark band %v", got)
	}
	if got := dark.Band.GetForeground(); got != lipgloss.Color("#6ba6f0") {
		t.Errorf("the band's title %v, not in the accent", got)
	}

	if got := light.prompt.GetBackground(); got != lipgloss.Color("#e5ddc9") {
		t.Errorf("light prompt %v", got)
	}
	// A theme from before its prompt's color: blended from its own.
	if got := dark.prompt.GetBackground(); got != lipgloss.Color("#201d18") {
		t.Errorf("dark prompt %v, not blended", got)
	}

	_ = os.Remove(filepath.Join(dir, "theme.json"))
	if p := LoadTheme(filepath.Join(dir, "theme.json")); !p.Band.GetReverse() || !p.prompt.GetBold() {
		t.Error("no fallback without a theme")
	}
}

// Search matches take my nvim's Search and CurSearch colors, a unit off at
// most: coloriage cuts where deck rounds.
func TestFoundAsNvim(t *testing.T) {
	dir := t.TempDir()
	writeTheme(t, filepath.Join(dir, "theme.json"), `{"accent": "#d9541c", "band": "#ebbfa7", "bg": "#f4ede4", "fg": "#2b2826"}`)
	p := LoadTheme(filepath.Join(dir, "theme.json"))
	for _, c := range []struct {
		name      string
		got, want any
	}{
		{"Search's text", p.found.GetForeground(), "#2b2826"}, {"Search's background", p.found.GetBackground(), "#f1ddd0"},
		{"CurSearch's text", p.foundHere.GetForeground(), "#d9541c"}, {"CurSearch's background", p.foundHere.GetBackground(), "#eecebc"},
	} {
		var a, b [3]int
		_, err := fmt.Sscanf(fmt.Sprint(c.got), "#%02x%02x%02x", &a[0], &a[1], &a[2])
		if _, bad := fmt.Sscanf(c.want.(string), "#%02x%02x%02x", &b[0], &b[1], &b[2]); err != nil || bad != nil {
			t.Fatalf("%s: %v", c.name, c.got)
		}
		for i := range a {
			if d := a[i] - b[i]; d < -1 || d > 1 {
				t.Errorf("%s: %v, not %s", c.name, c.got, c.want)
				break
			}
		}
	}
}

// Lost on the bar's grey: brought toward its ink, as little as it takes
func TestLegible(t *testing.T) {
	for _, c := range [][4]string{
		{"#b07a12", "#f3ede3", "#7b7772", "#ffd26d"}, // a light ink: lighter
		{"#e6b45e", "#282828", "#9a9088", "#5d3c00"}, // a dark one: darker
		{"#e6b45e", "#ebdbb2", "#3f4130", "#e6b45e"}, // seen already
		{"3", "7", "8", "3"},                         // the terminal's own
	} {
		if got := Legible(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("%s on %s: %s, want %s", c[0], c[2], got, c[3])
		}
	}
}
