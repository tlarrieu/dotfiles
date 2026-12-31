package settings

import (
	"regexp"
	"strings"
)

// Matcher: whether a path is one of patterns' (noise's, specs'); nil: none
func Matcher(patterns []string) func(path string) bool {
	var res []*regexp.Regexp
	for _, p := range patterns {
		if re, err := regexp.Compile(globRegexp(p)); err == nil {
			res = append(res, re)
		}
	}
	if len(res) == 0 {
		return nil
	}
	return func(path string) bool {
		for _, re := range res {
			if re.MatchString(path) {
				return true
			}
		}
		return false
	}
}

// globRegexp: a .gitattributes pattern as a regular expression. Without a
// slash (a trailing one aside): a name at any depth; else from the root.
func globRegexp(p string) string {
	p = strings.TrimSuffix(p, "/")
	anchored := strings.Contains(p, "/")
	p = strings.TrimPrefix(p, "/")
	var b strings.Builder
	b.WriteString("^")
	if !anchored {
		b.WriteString("(?:.*/)?")
	}
	for i := 0; i < len(p); i++ {
		switch c := p[i]; {
		case strings.HasPrefix(p[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(p[i:], "**"):
			b.WriteString(".*")
			i++
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		case c == '[':
			if end := strings.IndexByte(p[i+1:], ']'); end >= 0 {
				class := p[i+1 : i+1+end]
				if strings.HasPrefix(class, "!") {
					class = "^" + class[1:]
				}
				b.WriteString("[" + strings.ReplaceAll(class, `\`, `\\`) + "]")
				i += end + 1
				continue
			}
			b.WriteString(`\[`)
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return b.String()
}

// Generated: the patterns a .gitattributes marks
// linguist-generated (set, or true; unset, false: not)
func Generated(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		if len(f) < 2 || strings.HasPrefix(f[0], "#") || strings.HasPrefix(f[0], "\"") {
			continue
		}
		for _, a := range f[1:] {
			if a == "linguist-generated" || a == "linguist-generated=true" {
				out = append(out, f[0])
				break
			}
		}
	}
	return out
}
