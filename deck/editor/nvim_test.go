package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The file picked: in the checkout, as asked; gone from it, its old path
// at its old line, at the base
func TestPick(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.rb"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	o := target{dir: dir}
	o.pick("a.rb", 3, "", 2)
	if o.file != "a.rb" || o.line != 3 || o.rev != "" {
		t.Errorf("there: %+v", o)
	}
	o = target{dir: dir}
	o.pick("b.rb", 3, "old/b.rb", 7)
	if o.file != "old/b.rb" || o.line != 7 || o.rev != "HEAD" { // no git there: HEAD
		t.Errorf("gone: %+v", o)
	}
}

// What neovim's told to open: the file, at its line (escaped as Ex has
// it), its old revision through fugitive
func TestOpen(t *testing.T) {
	for _, c := range []struct {
		open target
		want string
	}{
		{target{dir: "/w"}, ""},
		{target{dir: "/w", file: "a b.rb"}, `drop /w/a\ b.rb`},
		{target{dir: "/w", file: "a.rb", line: 12}, "drop +12 /w/a.rb"},
		{target{dir: "/w", file: "%x#.rb", rev: "abc", line: 3}, `Gedit abc:\%x\#.rb|3`},
	} {
		if got := strings.Join(c.open.excmds(), "|"); got != c.want {
			t.Errorf("%+v: %q, want %q", c.open, got, c.want)
		}
	}
	line := target{dir: "/w", file: "a.rb", line: 2}.command()
	if got := strings.Join(line, " "); got != "fish -c nvim $argv -- -c drop +2 /w/a.rb" {
		t.Errorf("command: %q", got)
	}
	t.Setenv("DECK_BIN", "/opt/it's/deck")
	line = target{dir: "/w", file: "a.rb"}.held("acme/api#4127")
	if got := strings.Join(line, " "); got != `fish -c '/opt/it\'s/deck' agent hold $argv -- /w acme/api#4127 -- -c drop /w/a.rb` {
		t.Errorf("held: %q", got)
	}
}
