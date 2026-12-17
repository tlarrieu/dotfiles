package help

import (
	"io/fs"
	"strings"
	"testing"

	"deck/source"
)

// Every command has its help, every help its command; asked by name or by
// subcommand alike
func TestEveryCommandHelped(t *testing.T) {
	for name, sub := range source.Commands {
		text, ok := Text(name)
		if !ok || !strings.Contains(text, "Usage") {
			t.Errorf("%s: no help, or no usage in it", name)
		}
		if again, _ := Text(sub...); again != text {
			t.Errorf("%s: not the same help by %q", name, sub)
		}
		if summary(name) == "" {
			t.Errorf("%s: no summary", name)
		}
	}
	files, _ := fs.Glob(texts, "text/*.txt")
	for _, f := range files {
		name := strings.TrimSuffix(strings.TrimPrefix(f, "text/"), ".txt")
		if _, ok := source.Commands[name]; !ok {
			t.Errorf("%s: help for no command", f)
		}
	}
	if _, ok := Text("nope"); ok {
		t.Error("help for nothing")
	}
}
