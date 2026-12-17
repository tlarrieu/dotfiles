package source

import "strings"

// Writing records, as the trackers print them (see scripts/lib/records.sh,
// read back by Parse, awesome's records.lua): a "#<field>\t<field>…"
// header, then a line each, its values tab separated (as github_tsv_jq's
// tsv: tabs, line breaks in a value turned to spaces; "-" for none: the
// writer's to give, as the trackers' or_dash)

// Header: the header line naming fields (no line break)
func Header(fields ...string) string { return "#" + strings.Join(fields, "\t") }

// Line: a record's line, its values in its header's order (no line break)
func Line(values ...string) string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = tsvValue.Replace(v)
	}
	return strings.Join(out, "\t")
}

var tsvValue = strings.NewReplacer("\t", " ", "\n", " ", "\r", " ")
