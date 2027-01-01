package diff

import (
	"deck/ui"
	"fmt"
	"testing"
)

// Hunk rows side by side: removed lines pair with added ones, first with
// first; the side with fewer gets blanks.
func TestSplitRows(t *testing.T) {
	lines := []ui.DiffLine{{Sign: ' ', Num: 10, Text: "a", Mark: false, Show: 0, Local: false}, {Sign: '-', Num: 11, Text: "b", Mark: false, Show: 0, Local: false}, {Sign: '-', Num: 12, Text: "c", Mark: false, Show: 0, Local: false}, {Sign: '+', Num: 11, Text: "B", Mark: false, Show: 0, Local: false},
		{Sign: ' ', Num: 12, Text: "d", Mark: false, Show: 0, Local: false}, {Sign: '+', Num: 13, Text: "e", Mark: false, Show: 0, Local: false}, {Sign: '-', Num: 14, Text: "f", Mark: false, Show: 0, Local: false}}
	got := fmt.Sprint(splitRows(lines, 10))
	if want := "[{0 0 10} {1 3 0} {2 -1 0} {4 4 13} {-1 5 0} {6 -1 0}]"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}
