package main

import (
	"deck/pullrequest"
	"time"
)

func diffTab(d *rowDiff, threads []pullrequest.Thread, width int, now, seen time.Time) []string {
	lines, _ := diffTabStops(d, threads, width, now, seen, codeView{})
	return lines
}

func diffTabStops(d *rowDiff, threads []pullrequest.Thread, width int, now, seen time.Time, view codeView) ([]string, []stop) {
	lines, stops, _ := diffTabHunks(d, unfolded(threads, ""), width, now, seen, view)
	return lines, stops
}
