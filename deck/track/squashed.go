package track

import (
	"context"
	"maps"
	"slices"
	"strings"

	"deck/work"
)

// squashes: whether branches were squashed into the default one, as looked
// for already, kept in file, by the branch's tip: merged, or <the default's
// tip> not (looked for up to there). used: this run's, the only ones kept
type squashes struct {
	file        string
	known, used map[string]string
}

func loadSquashes(file string) *squashes {
	s := &squashes{file: file, known: map[string]string{}, used: map[string]string{}}
	for _, l := range Lines(file) {
		if tip, verdict, _ := strings.Cut(strings.TrimLeft(l, " \t"), " "); tip != "" {
			s.known[tip] = strings.TrimSpace(verdict)
		}
	}
	return s
}

func (s *squashes) save() {
	var out strings.Builder
	for _, tip := range slices.Sorted(maps.Keys(s.used)) { // in order: the same ones aren't written again
		out.WriteString(tip + " " + s.used[tip] + "\n")
	}
	_ = Replace(s.file, out.String())
}

// merged: whether a commit of onto has all of ref's changes
func (s *squashes) merged(ctx context.Context, clone, ref, onto string) bool {
	tip, _ := work.Git(ctx, clone, "rev-parse", ref)
	to, _ := work.Git(ctx, clone, "rev-parse", onto)
	was := s.known[tip]
	if was == "merged" || was == to+" not" {
		s.used[tip] = was
		return was == "merged"
	}
	found, whole := squashedIn(ctx, clone, tip, to, was)
	if !whole { // again next time
		s.used[tip] = was
		return false
	}
	verdict := to + " not"
	if found {
		verdict = "merged"
	}
	s.known[tip], s.used[tip] = verdict, verdict
	return found
}

// squashedIn: whether a commit of to, since tip left it, or since what was
// looked for up to (was), is tip's changes squashed. Diffs without context
// (-U0): it changes with what's merged before. whole: false: not all looked at
func squashedIn(ctx context.Context, clone, tip, to, was string) (found, whole bool) {
	base, err := work.Git(ctx, clone, "merge-base", to, tip)
	if err != nil {
		return false, true
	}
	from := base
	if seen, ok := strings.CutSuffix(was, " not"); ok {
		if _, err := work.Git(ctx, clone, "merge-base", "--is-ancestor", seen, to); err == nil {
			from = seen
		}
	}
	diff, failed := work.Git(ctx, clone, "diff", "-U0", base, tip)
	if mine := patchIDs(ctx, diff); len(mine) > 0 && mine[0] != "" {
		var log string
		log, failed = work.Git(ctx, clone, "log", "-p", "-U0", "--format=commit %H", from+".."+to)
		found = slices.Contains(patchIDs(ctx, log), mine[0])
	}
	return found, failed == nil && ctx.Err() == nil
}
