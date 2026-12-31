package agentd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"deck/agentd/wire"
	"deck/check"
)

// checkCLI: deck agentd check
func checkCLI(args []string, out, errs io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintln(errs, "deck agentd check: "+strings.TrimSpace(err.Error()))
		return 1
	}
	q := Request{Do: "check", Env: os.Environ(), Harness: os.Getenv("AGENT_HARNESS")}
	dir := "."
	for len(args) > 0 {
		switch {
		case args[0] == "--again":
			q.What, args = "again", args[1:]
			continue
		case args[0] == "--stop":
			q.Do, args = "check-stop", args[1:]
			continue
		case len(args) > 1 && args[0] == "--base":
			q.Value = args[1]
		case len(args) > 1 && args[0] == "--about":
			read := func() ([]byte, error) { return os.ReadFile(args[1]) }
			if args[1] == "-" {
				read = func() ([]byte, error) { return io.ReadAll(os.Stdin) }
			}
			b, err := read()
			if err != nil {
				return fail(err)
			}
			q.Prompt = string(b)
		case len(args) == 1 && !strings.HasPrefix(args[0], "-"):
			dir, args = args[0], nil
			continue
		default:
			fmt.Fprintln(errs, "deck agentd check: unknown option, or no value: "+args[0])
			return 2
		}
		args = args[2:]
	}
	var err error
	if q.Dir, err = filepath.Abs(dir); err != nil {
		return fail(err)
	}
	c, err := wire.DialStarted()
	if err != nil {
		return fail(err)
	}
	defer c.Close()
	r, err := c.Ask(q)
	if err != nil {
		return fail(err)
	}
	if q.Do == "check-stop" {
		return 0
	}
	if r.Check == "" {
		fmt.Fprintln(out, "Nothing to check: no code changed, but specs, docs or noise")
		return 0
	}
	told := map[string]bool{}
	for {
		report, err := check.Read(r.Check)
		if err != nil {
			return fail(err)
		}
		for i, p := range report.Parts {
			if about := check.Questions[i].About; (p.State == check.Done || p.State == check.Failed) && !told[about] {
				told[about] = true
				fmt.Fprintf(errs, "%s: %s\n", about, p.State)
			}
		}
		if report.Over() {
			fmt.Fprint(out, "\n"+report.Text())
			if !report.Whole() {
				return 1
			}
			return 0
		}
		time.Sleep(200 * time.Millisecond)
	}
}
