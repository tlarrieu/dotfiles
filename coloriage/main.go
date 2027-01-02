package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/tlarrieu/coloriage/commands"
)

// goHome: to the palettes and templates, beside the binary, wherever it's run
// from; not there (go run): left where we are
func goHome() {
	self, err := os.Executable()
	if err != nil {
		return
	}
	dir := filepath.Dir(self)
	if _, err := os.Stat(filepath.Join(dir, "palettes")); err == nil {
		_ = os.Chdir(dir)
	}
}

func main() {
	goHome()
	switch os.Args[1] {
	case "l", "list":
		commands.List()
	case "a", "apply":
		if len(os.Args) > 2 {
			commands.Apply(os.Args[2])
			commands.Notify("󱨍 " + os.Args[2])
		} else {
			commands.Refresh()
		}
	case "t", "toggle":
		commands.Toggle()
	case "s", "set":
		commands.SetMode(os.Args[2])
	case "r", "random":
		name := commands.Random()
		commands.Notify("  " + name)
	case "p", "pick":
		if err := commands.Pick(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	default:
		panic("Unrecognized command")
	}
}
