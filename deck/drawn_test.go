package main

import "time"

// diffTab, diffTabStops: diffTabHunks' lines, its stops, alone
func diffTab(d *rowDiff, threads []thread, width int, now, seen time.Time) []string {
	lines, _ := diffTabStops(d, threads, width, now, seen, codeView{})
	return lines
}

func diffTabStops(d *rowDiff, threads []thread, width int, now, seen time.Time, view codeView) ([]string, []stop) {
	lines, stops, _ := diffTabHunks(d, threads, width, now, seen, view)
	return lines, stops
}
