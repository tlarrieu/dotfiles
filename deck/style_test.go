package main

import "testing"

func TestCountGlyph(t *testing.T) {
	for n, want := range map[int]rune{0: 0xF0C9E, 1: 0xF0CA0, 3: 0xF0CA4, 9: 0xF0CB0, 10: 0xF0CB2, 42: 0xF0CB2} {
		if got := []rune(countGlyph(n))[0]; got != want {
			t.Errorf("countGlyph(%d) = U+%X, want U+%X", n, got, want)
		}
	}
}
