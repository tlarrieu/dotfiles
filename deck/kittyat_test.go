package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestKittyWindowAt: of the windows in a directory (or below it), neovim's
// first, then a bare shell's, then any other's, the active tab breaking
// ties; those elsewhere left out, a window seen twice counted once
func TestKittyWindowAt(t *testing.T) {
	bin := t.TempDir()
	// kitty @ --to unix:@kitty-<n> ls: the windows of kitty n (stubbed)
	ls := map[string]string{
		"@kitty-1": `[{"platform_window_id": 11, "tabs": [
			{"is_active": true, "windows": [
				{"id": 1, "cwd": "/work/app", "foreground_processes": [{"cmdline": ["/usr/bin/claude"]}]},
				{"id": 2, "cwd": "/work/other", "foreground_processes": [{"cmdline": ["nvim"]}]}]},
			{"is_active": false, "windows": [
				{"id": 3, "cwd": "/work/app/src", "foreground_processes": [{"cmdline": ["fish"]}]}]}]}]`,
		"@kitty-2": `[{"platform_window_id": 22, "tabs": [
			{"is_active": false, "windows": [
				{"id": 4, "cwd": "/work/application", "foreground_processes": [{"cmdline": ["nvim"]}]},
				{"id": 5, "cwd": "/work/app", "foreground_processes": [{"cmdline": ["fish"]}, {"cmdline": ["/usr/bin/nvim", "."]}]}]}]}]`,
	}
	script := "#!/bin/sh\ncase $3 in\n"
	for s, out := range ls {
		f := filepath.Join(bin, s+".json")
		if err := os.WriteFile(f, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		script += "unix:" + s + ") cat '" + f + "' ;;\n"
	}
	script += "*) exit 1 ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "kitty"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	for _, c := range []struct {
		why     string
		sockets []string
		want    kittyWindow
		ok      bool
	}{
		{"neovim's first, wherever its tab", []string{"@kitty-1", "@kitty-2"}, kittyWindow{"unix:@kitty-2", 22, 5}, true},
		{"then a bare shell's, below the directory", []string{"@kitty-1"}, kittyWindow{"unix:@kitty-1", 11, 3}, true},
		{"none answering: none", []string{"@kitty-3"}, kittyWindow{}, false},
	} {
		got, ok := kittyWindowAt("/work/app", c.sockets)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: %+v %v, want %+v %v", c.why, got, ok, c.want, c.ok)
		}
	}
	// A mere prefix of the directory: not in it
	if got, ok := kittyWindowAt("/work/applic", []string{"@kitty-2"}); ok {
		t.Errorf("/work/applic: %+v, a mere prefix of /work/application", got)
	}
}
