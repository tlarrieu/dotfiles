package main

import (
	"deck/pullrequest"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// activityTab, threadInline: the Activity tab's lines, a thread in its
// file's card, stops left out.
func activityTab(d *detail, width int, now, seen time.Time) []string {
	lines, _ := activityStops(d, width, now, seen, "")
	return lines
}

func threadInline(t pullrequest.Thread, width int, now, seen time.Time) []string {
	lines, _ := threadInlineStops(thread{Thread: t}, width, now, seen)
	return lines
}

// An open thread whose latest comment I acknowledged is marked in its head,
// as a comment is.
func TestThreadAcked(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	th := pullrequest.Thread{Path: "a.rb", Line: 3, Author: "ada", Body: "A question for someone else", At: now.Add(-time.Hour), Acked: true}
	if got := ansi.Strip(threadInline(th, 80, now, time.Time{})[1]); !strings.Contains(got, "acknowledged") {
		t.Errorf("acknowledged thread, head: %q", got)
	}
	th.Acked = false
	if got := ansi.Strip(threadInline(th, 80, now, time.Time{})[1]); strings.Contains(got, "acknowledged") {
		t.Errorf("open thread, head: %q", got)
	}
}
