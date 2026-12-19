# Code tab: commenting on lines

Review comments written from deck's Code tab, on a pull request's diff
(others', mine), as nvim's :Review does: each one a draft in my GitHub
pending review, v submitting them all (no comment posted on its own).

Already there: github_draft_comment (github/drafts.go: a path, a side, a
line range, refused when the pull request was pushed to since the diff,
or my pending review is on an older commit); my drafts drawn under their
lines; comment mode (enter) editing a draft (C), deleting it (x).

## Line mode

- c on the Code tab, full screen, a file shown (one at a time): a line
  cursor, on the marked hunk's first line (the one in sight else, see
  hunkShown). Elsewhere, c stays as it is (a comment on the pull request).
- j/k: a line down, up (the view following), across the file's hunks,
  never onto its head, a hunk's head, a card; þ/ß: the next, previous
  hunk's first line; ctrl+n/p: the next, previous file (as now), the
  cursor on its first hunk.
- v: a range from the cursor, j/k growing it, across hunks as well
  (within its file), across sides too: its first line's side, its last
  line's, each told GitHub (startSide, side). Both taken by GitHub's API
  (checked 2026-12-19, a throwaway pending review: RIGHT 4 to RIGHT 13
  over two hunks, LEFT 14 to RIGHT 13), though its web view keeps a
  selection to a hunk.
  v again, esc: the range dropped, the cursor kept. Outside the mode, v
  stays my review's verdict.
- c or enter: the comment written in the inline prompt (as a reply's,
  @-mentions too), headed with the file and its lines; esc: out of the
  mode (out of the range first).
- The cursor line shaded across (cursorRow), a range's lines too.

## Its draft

- Sent as github_draft_comment: the diff's head commit, the path, the
  range's first and last lines, each with its side (LEFT: a removed
  line, its old number; RIGHT: an added or unchanged one, its new
  number). It takes one side for both now: a start side added.
- Shown at once under its last line, as a draft (as my drafts are), the
  pull request's details fetched again behind it; refused (pushed to
  since, an older pending review): told why, the text kept as a draft to
  try again.
- Not on: local work never pushed (no pull request), a binary file (no
  lines), a line the diff hides (noise folded).

## The diff's commit

- The diff (github_pr_diff: GitHub's unified diff) tells no commit: its
  head fetched with it (the pull request's head.sha, a call beside),
  kept with the diff. github_draft_comment checks it against the pull
  request's head now: pushed to since the diff, refused, the diff
  fetched again.
- Lines past the diff's context: out of reach (GitHub takes comments on
  a hunk's lines only), as nvim's are.

# Later, maybe

- Code tab: smarter pre-work (rename-only, formatting-only, the review
  agent labeling files read/skim/skip): not before the rules (noise,
  specs, viewed, a file at a time) prove short.
