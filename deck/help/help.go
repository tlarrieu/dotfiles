// Package help: deck's help, text/<name>.txt each; the name is the
// command's, with dashes (agent-pr: deck agent pr).
package help

import (
	"embed"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"

	"deck/source"
)

//go:embed text/*.txt
var texts embed.FS

// Text: the help of a command, by its name (agent-pr) or subcommand (agent
// pr); ok false: none.
func Text(name ...string) (string, bool) {
	n := Name(name...)
	if n == "" {
		return "", false
	}
	b, err := texts.ReadFile("text/" + n + ".txt")
	return string(b), err == nil
}

// Name: a command's name, given it or its subcommand (agent pr:
// agent-pr); "" when none is
func Name(words ...string) string {
	joined := strings.Join(words, " ")
	if _, ok := source.Commands[joined]; ok {
		return joined
	}
	for name, sub := range source.Commands {
		if strings.Join(sub, " ") == joined {
			return name
		}
	}
	return ""
}

// summary: what name's help says first: its first paragraph's opening,
// up to its first stop (a period, a colon), its asides (parentheses) left
// out, cut to 72 characters
func summary(name string) string {
	text, _ := Text(name)
	para, _, _ := strings.Cut(text, "\n\n")
	line := strings.Join(strings.Fields(para), " ")
	line = aside.ReplaceAllString(line, "")
	if i := strings.IndexAny(line, ".:;"); i > 0 {
		line = line[:i]
	}
	if r := []rune(line); len(r) > 72 {
		line = string(r[:71]) + "…"
	}
	return line
}

var aside = regexp.MustCompile(` ?\((?:[^()]|\([^()]*\))*\)`)

// Commands: those under group ("": all).
func Commands(out io.Writer, group string) {
	var lines []string
	for name, sub := range source.Commands {
		if group != "" && sub[0] != group {
			continue
		}
		lines = append(lines, fmt.Sprintf("  deck %-28s %s", strings.Join(sub, " "), summary(name)))
	}
	sort.Strings(lines)
	fmt.Fprintln(out, strings.Join(lines, "\n"))
}

func Asked(args []string) bool {
	return len(args) > 0 && (args[0] == "--help" || args[0] == "-h")
}
