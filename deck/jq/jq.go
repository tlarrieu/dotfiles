// Package jq: JSON values of any shape, read as jq reads them.
package jq

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
)

func List(v any) []any {
	l, _ := v.([]any)
	return l
}

func At(l []any, i int) any {
	if i < len(l) {
		return l[i]
	}
	return nil
}

func Truthy(v any) bool { return v != nil && v != false }

func Or(a, b any) any {
	if Truthy(a) {
		return a
	}
	return b
}

// Number: an integer without a fraction
func Number(f float64) json.Number {
	if f == float64(int64(f)) {
		return json.Number(strconv.FormatInt(int64(f), 10))
	}
	return json.Number(strconv.FormatFloat(f, 'g', -1, 64))
}

// TSV: as @tsv: tabs, line breaks and backslashes escaped
func TSV(fields ...string) string {
	esc := strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`)
	for i, f := range fields {
		fields[i] = esc.Replace(f)
	}
	return strings.Join(fields, "\t")
}

// Lit: v as JSON, on a line, no HTML escapes
func Lit(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}
