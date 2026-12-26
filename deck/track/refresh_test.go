package track

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRefresh(t *testing.T) {
	w := newWorld(t, `{}`)
	ran := filepath.Join(w.home, "ran")
	w.fakeDeck(`echo "$*" >> ` + ran + `.tmp; mv ` + ran + `.tmp ` + ran)
	for _, c := range []struct{ args, errs, ran string }{
		{"", "Usage: ", ""},
		{"--after", "Usage: ", ""},
		{"--after 12", "Usage: ", ""},
		{"merge-queue linear-issues", "github-refresh: unknown tracker linear-issues", ""},
		{"merge-queue local-work", "", "track github-refresh-detached  merge-queue local-work"},
		{"--after 12 review-queue", "", "track github-refresh-detached 12 review-queue"},
	} {
		_ = os.Remove(ran)
		var errs strings.Builder
		code := Main(append([]string{"github-refresh"}, strings.Fields(c.args)...), io.Discard, &errs)
		if !strings.HasPrefix(errs.String(), c.errs) || (code == 2) != (c.errs != "") {
			t.Errorf("%q: exit %d, %q", c.args, code, errs.String())
		}
		if c.ran == "" {
			continue
		}
		for deadline := time.Now().Add(5 * time.Second); Lines(ran) == nil && time.Now().Before(deadline); {
			time.Sleep(5 * time.Millisecond)
		}
		w.same(c.args, Lines(ran), c.ran)
	}
}

// Not before the push is over
func TestRefreshDetached(t *testing.T) {
	w := newWorld(t, `{}`)
	ran := filepath.Join(w.home, "ran")
	w.fakeDeck(`echo "$*" >> ` + ran)
	push := exec.Command("sleep", "60")
	if err := push.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan int)
	go func() {
		done <- Main([]string{"github-refresh-detached", strconv.Itoa(push.Process.Pid), "merge-queue", "local-work"}, io.Discard, io.Discard)
	}()
	time.Sleep(50 * time.Millisecond)
	if early := Lines(ran); early != nil {
		t.Errorf("before it's over: %q", early)
	}
	_ = push.Process.Kill()
	_ = push.Wait()
	if code := <-done; code != 0 {
		t.Errorf("exit %d", code)
	}
	got := Lines(ran)
	slices.Sort(got)
	w.same("once over", got, "track local-work", "track merge-queue")
}
