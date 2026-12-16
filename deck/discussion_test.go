package main

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// An open thread whose latest comment I acknowledged: marked so in its
// head, as an acknowledged comment is; not one: not marked
func TestThreadAcked(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	th := thread{Path: "a.rb", Line: 3, Author: "ada", Body: "A question for someone else", At: now.Add(-time.Hour), Acked: true}
	if got := ansi.Strip(threadInline(th, 80, now, time.Time{})[0]); !strings.Contains(got, "acknowledged") {
		t.Errorf("acknowledged thread, head: %q", got)
	}
	th.Acked = false
	if got := ansi.Strip(threadInline(th, 80, now, time.Time{})[0]); strings.Contains(got, "acknowledged") {
		t.Errorf("open thread, head: %q", got)
	}
}
