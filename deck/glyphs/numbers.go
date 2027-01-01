package glyphs

// Digits: 1 to 9, bare
var Digits = [...]string{
	"󰬺", // md numeric 1
	"󰬻", // md numeric 2
	"󰬼", // md numeric 3
	"󰬽", // md numeric 4
	"󰬾", // md numeric 5
	"󰬿", // md numeric 6
	"󰭀", // md numeric 7
	"󰭁", // md numeric 8
	"󰭂", // md numeric 9
}

// Count: n in a disc; past 9, one telling 9+
func Count(n int) string {
	if n > 9 {
		return "󰲲"
	}
	return string(rune(0xF0C9E + 2*max(n, 0)))
}

// progressSlices: a hexagon by sixths done: none, one…, all
var progressSlices = [...]string{Hexagon, "󰫃", "󰫄", "󰫅", "󰫆", "󰫇", HexagonOn}

// Filled: some done shows, and full is all done only
func Filled(pct int) string {
	last := len(progressSlices) - 1
	at := (pct*last + 50) / 100
	switch {
	case pct >= 100:
		at = last
	case pct > 0:
		at = min(max(at, 1), last-1)
	}
	return progressSlices[at]
}

// Spin: loading, a hexagon filling up as progress is told, then over
// again; each with the cell after it, which its glyph spans too
var Spin = func() (frames []string) {
	for _, slice := range progressSlices[1:] {
		frames = append(frames, slice+" ")
	}
	return frames
}()

var Sizes = map[string]string{
	"XS": "󱎣", "S": "󱎤", "M": "󱎥", "L": "󱎦", "XL": "󱎧",
}
