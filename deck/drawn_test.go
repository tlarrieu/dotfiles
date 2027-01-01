package main

import (
	"deck/diff"
	"deck/pullrequest"
	"time"
)

func diffTab(d *rowDiff, threads []pullrequest.Thread, width int, now, seen time.Time) []string {
	lines, _ := diffTabStops(d, threads, width, now, seen, diff.View{})
	return lines
}

func diffTabStops(d *rowDiff, threads []pullrequest.Thread, width int, now, seen time.Time, view diff.View) ([]string, []stop) {
	lines, stops, _ := diffTabHunks(d, unfolded(threads, ""), width, now, seen, view)
	return lines, stops
}
