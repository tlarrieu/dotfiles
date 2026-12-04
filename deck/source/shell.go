package source

import (
	"bytes"
	"errors"
	"os/exec"
	"strings"
)

// Shell calls one of the shell libraries' functions (lib/github.sh,
// lib/sentry.sh, lib/linear.sh, lib/agents.sh, sourced with $assets set: some need it), returning what it
// printed. When it fails, the error says why: what it printed, else its
// stderr
func Shell(fn string, args ...string) (string, error) {
	script := `assets=$0; . "$assets/lib/github.sh"; . "$assets/lib/sentry.sh"; . "$assets/lib/linear.sh"; . "$assets/lib/agents.sh"; "$@"`
	cmd := exec.Command("bash", append([]string{"-c", script, Scripts(), fn}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	out := strings.TrimRight(stdout.String(), "\n")
	if err == nil {
		return out, nil
	}
	why := strings.TrimSpace(out)
	if why == "" {
		why = strings.TrimSpace(stderr.String())
	}
	if why == "" {
		why = err.Error()
	}
	return out, errors.New(why)
}
