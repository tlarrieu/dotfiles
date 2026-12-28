// Package lineartest: a fake Linear, for tests: the JavaScript the portal is
// asked to run run by node.
package lineartest

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"deck/linear"
)

// node: found as the tests start, their HOME not changed yet: asdf's shims
// look for their versions there (and take a while)
var node = func() string {
	path, err := exec.LookPath("node")
	if err != nil {
		return ""
	}
	if out, err := exec.Command(path, "-p", "process.execPath").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return path
}()

// Start: linear.Call's calls run on db's Linear (see portal.mjs), as it is
// then; before: each, its error answered instead; changed: what changed it,
// each as "<tool> <its arguments as JSON>"
func Start(t *testing.T, db func() any, before func(code string) error, changed func(call string)) {
	t.Helper()
	if node == "" {
		t.Skip("no node to run what the portal would")
	}
	_, here, _, _ := runtime.Caller(0)
	cmd := exec.Command(node, filepath.Join(filepath.Dir(here), "..", "testdata", "portal.mjs"))
	cmd.Stderr = os.Stderr
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	answers := bufio.NewReader(out)
	var mu sync.Mutex
	was := linear.Call
	linear.Call = func(_ context.Context, _ string, args any) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		code := args.(map[string]string)["code"]
		if err := before(code); err != nil {
			return "", err
		}
		if err := json.NewEncoder(in).Encode(map[string]any{"db": db(), "code": code}); err != nil {
			return "", err
		}
		line, err := answers.ReadBytes('\n')
		if err != nil {
			return "", err
		}
		var said struct {
			OK    string
			Calls [][]json.RawMessage
			Error string
		}
		if err := json.Unmarshal(line, &said); err != nil {
			return "", err
		}
		if said.Error != "" {
			return "", errors.New("mcp-portal: " + said.Error)
		}
		for _, c := range said.Calls {
			changed(strings.Trim(string(c[0]), `"`) + " " + string(c[1]))
		}
		return said.OK, nil
	}
	t.Cleanup(func() { linear.Call = was; in.Close(); _ = cmd.Wait() })
}
