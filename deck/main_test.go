package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run by a git hook of a repository: git, asked of another, answers of that
// one all the same
func TestLeaveRepo(t *testing.T) {
	dir := t.TempDir()
	for _, repo := range []string{"hook", "other"} {
		if out, err := exec.Command("git", "init", "-q", filepath.Join(dir, repo)).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	for _, v := range gitRepo { // (put back as they were, once over)
		t.Setenv(v, "")
		_ = os.Unsetenv(v)
	}
	at := func() string {
		out, _ := exec.Command("git", "-C", filepath.Join(dir, "other"), "rev-parse", "--absolute-git-dir").Output()
		return filepath.Base(filepath.Dir(strings.TrimSpace(string(out))))
	}
	_ = os.Setenv("GIT_DIR", filepath.Join(dir, "hook", ".git"))
	if at() != "hook" {
		t.Fatal("GIT_DIR not followed: nothing to test")
	}
	if leaveRepo(); at() != "other" {
		t.Errorf("still answered of %s", at())
	}
}
