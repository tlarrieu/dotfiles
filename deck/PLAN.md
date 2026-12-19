# Code tab: filtering

Pull requests only: local work (dd, db, Pending) shows everything.

## Noise (done 2026-12-18: noise.go)

- Patterns per repository in settings.json, seeded once (the first time
  deck sees the repository) from its .gitattributes linguist-generated
  entries; settings.json the only source after that. Nothing built in.
- Matched files: last, in full, dimmed. One with a thread on it: as any
  other file, in its place.
- The Code pill counts them all, noise included.
- h: noise hidden altogether, shown again on the next press. Remembered
  per pull request. Told in a cell on the pull request's head (󰘓 N noise
  hidden).

## Specs (done 2026-12-18: specs.go)

- What a spec is: a single global list of patterns in settings.json,
  defaulting to the conventions (`*_spec.rb`, `spec/**`, `*.spec.ts(x)`,
  `*.test.ts(x)`, `__tests__/**`).
- Pairing a spec to the code it tests, by path, nothing smarter: mirrored
  (`app/x/y.rb` ↔ `spec/x/y_spec.rb`, `packs/p/app/x/y.rb` ↔
  `packs/p/spec/x/y_spec.rb`) or beside it (`Foo.tsx` ↔ `Foo.spec.tsx`);
  a controller's request spec too (`controllers/x` ↔ `requests/x`).
  A file may have several.
- View 1 (the default): the code; each spec a one-line card (path, +/−),
  right after the code it covers when paired, else in its place. Threads
  on specs don't expand them.
- View 2 (S): dropped for one file at a time (see below), full screen.

Caps (diffMaxFiles, diffMaxLines): unchanged, counting every file.

# Code tab: reading

## Hunks (done 2026-12-18: hunks.go)

- Full screen only (the rows keep þ/ß, next/previous needing me, else):
  þ/ß the next, previous hunk, atop (under its file's head), an arrow on
  it; gg, G: the first, the last (of the file shown, see below). No stop
  on threads.

## Split view (done 2026-12-18: split.go)

- Automatic, wide enough (a card's inside 160 columns at least: full
  screen on a wide terminal), unified again below it.
- Old code left, new right, aligned row for row (fillers where a side
  has no lines); a thread's card on its own side, the other filled.

## Viewed (done 2026-12-18: viewed.go)

- w: the file whose head is pinned marked viewed, collapsed to a one-line
  card in its place (󰴅 path +/−), the view moving to the next file. w on
  a viewed one: unmarked, expanded.
- Instant locally; synced to GitHub's Viewed (markFileAsViewed,
  unmarkFileAsViewed; read back from viewerViewedState) in the
  background, a failure kept local and retried.
- Changed since viewed (GitHub's DISMISSED): expanded again, marked so.
- No progress count. Pull requests only.

## One file at a time (done 2026-12-19: focus.go)

Full screen on a diff's tab (Code, Pending: local work too); the side
pane keeps every file stacked, scrolled to the file focused on leaving
full screen (its head atop, the hunk last on in sight if it fits).

- The sequence: every file in the layout's order (each code file, its
  specs after it; specs of code the PR doesn't change in their place;
  noise last, faded, out with h). Viewed files skipped.
- ctrl+n/ctrl+p (Þ/ẞ before): the next, previous file in the sequence, at its top (its first
  hunk marked). None that way: nothing.
- þ/ß: the next, previous hunk, within the file only: past its last one,
  before its first, nothing (ctrl+n/ctrl+p go file to file).
- j/k, ctrl+d/u: within the file, stopping at its ends; gg/G: its first,
  last hunk.
- ctrl+k (my alternate in nvim): from code to its first spec, from a
  spec back to its code. Several specs: ctrl+n/ctrl+p walk them (they follow the code in the sequence). No spec:
  said so (untested when new); a spec of code not in the PR: said so.
  A viewed file reached by ctrl+k or ctrl+t: in full, marked viewed.
  View 2 (specs beside their code in full) dropped, its head cell, and
  S with it (unbound).
- w: the file marked viewed, the next one in the sequence shown. None
  left: a card, all N files viewed (ctrl+p back to the last, w there
  unmarks it).
- On the file's head: on code, its specs (or untested); on a spec, the
  code it tests.
- A card pinned at the pane's bottom, over the key hints, as a file's
  head: its glyph (fa arrow right to bracket) before the next file in
  the sequence (its path), or that it's the last; in a cell at the right, its place (3/12, viewed ones
  counted, their count told).
- ctrl+t: a picker over every file (viewed, noise hidden included), the
  one picked shown. Beside the list too: the window on it, its first
  hunk marked; off a diff tab: on to Code first.
- Comment mode (enter): the file shown only; ctrl+n/ctrl+p to move on.
- The file shown remembered per pull request (as h is); first time: the
  first file not viewed.

## Later, maybe

- Commenting on a line from the Code tab (nvim's r for now).
- Smarter pre-work (rename-only, formatting-only, the review agent
  labeling files read/skim/skip): not before the rules above prove short.
