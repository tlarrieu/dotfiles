// Package clean keeps what others wrote (pull requests, comments, tickets,
// Sentry events, CI logs, diffs, transcripts quoting them) from driving the
// terminal deck draws in: their control characters dropped, as they come
// in, so that none reaches the frame. An ESC there could write the
// clipboard (OSC 52), make a link of anything (OSC 8), move the cursor
// over deck's own lines, or pass for deck's own markers (see picMark)
package clean

import (
	"bytes"
	"encoding/json"
	"strings"
)

// String: s, its control characters gone (C0 but newlines and tabs, DEL,
// C1), invalid UTF-8 as is
func String(s string) string {
	if strings.IndexFunc(s, control) < 0 {
		return s
	}
	return strings.Map(func(r rune) rune {
		if control(r) {
			return -1
		}
		return r
	}, s)
}

func control(r rune) bool {
	return r < 0x20 && r != '\n' && r != '\t' || r == 0x7f || r >= 0x80 && r <= 0x9f
}

// Unmarshal: json.Unmarshal, every string in data cleaned first (see
// String), those nested in JSON kept raw (json.RawMessage) too, keys alike
func Unmarshal(data []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber() // (numbers as they were: no float64 rounding a big id)
	var doc any
	if err := d.Decode(&doc); err != nil {
		return json.Unmarshal(data, v) // (its own error, as it tells it)
	}
	if !dirty(doc) {
		return json.Unmarshal(data, v)
	}
	cleaned, err := json.Marshal(walk(doc))
	if err != nil {
		return err
	}
	return json.Unmarshal(cleaned, v)
}

// dirty: whether any string in doc has a control character to drop
func dirty(doc any) bool {
	switch x := doc.(type) {
	case string:
		return strings.IndexFunc(x, control) >= 0
	case []any:
		for _, e := range x {
			if dirty(e) {
				return true
			}
		}
	case map[string]any:
		for k, e := range x {
			if dirty(k) || dirty(e) {
				return true
			}
		}
	}
	return false
}

func walk(doc any) any {
	switch x := doc.(type) {
	case string:
		return String(x)
	case []any:
		for i, e := range x {
			x[i] = walk(e)
		}
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[String(k)] = walk(e)
		}
		return out
	}
	return doc
}
