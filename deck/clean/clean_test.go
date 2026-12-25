package clean

import (
	"encoding/json"
	"testing"
)

// Control characters go, but not newlines or tabs; the text around them is
// kept, accents and glyphs too.
func TestString(t *testing.T) {
	for in, want := range map[string]string{
		"plain\tline\nnext é 日本 󰋙":        "plain\tline\nnext é 日本 󰋙",
		"\x1b]52;c;aGk=\x07copied":        "]52;c;aGk=copied",
		"\x1b]8;;file:///etc\x1b\\link":   "]8;;file:///etc\\link",
		"\x1b_deck-pic;1;u\x1b\\":         "_deck-pic;1;u\\",
		"a\rb\bc\x00d\x7fe\u0085f\u009bg": "abcdefg",
		"\x1b[2J\x1b[Hspoof":              "[2J[Hspoof",
	} {
		if got := String(in); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
}

// JSON strings are cleaned once decoded, escapes included, nested raw ones
// too; numbers stay whole.
func TestUnmarshal(t *testing.T) {
	var v struct {
		Title string
		ID    int64
		Raw   json.RawMessage
		Tags  map[string][]string
	}
	in := `{"Title":"a\u001b]52;c;x\u0007b","ID":9007199254740993,"Raw":{"t":"\u001b[2Jc"},"Tags":{"k\u001b":["\u009bv"]}}`
	if err := Unmarshal([]byte(in), &v); err != nil {
		t.Fatal(err)
	}
	var raw struct{ T string }
	if err := json.Unmarshal(v.Raw, &raw); err != nil {
		t.Fatal(err)
	}
	if v.Title != "a]52;c;xb" || v.ID != 9007199254740993 || raw.T != "[2Jc" || v.Tags["k"][0] != "v" {
		t.Errorf("%+v %+v", v, raw)
	}
	if err := Unmarshal([]byte(`{"Title":`), &v); err == nil {
		t.Error("broken JSON, no error")
	}
}
