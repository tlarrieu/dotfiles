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
  hidden), as S is (󱈬 spec mode).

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
- View 2 (S), "is this change tested right": each code file, its specs
  after it as full cards, back to back; code with no spec a one-line card,
  marked untested when new (one there before may have its own); specs of code the PR doesn't change, alone. Noise left
  out entirely.
- The view remembered per pull request.

Caps (diffMaxFiles, diffMaxLines): unchanged, counting every file.

# Code tab: reading

## Hunks (done 2026-12-18: hunks.go)

- Full screen only (the rows keep þ/ß, next/previous needing me, else):
  þ/ß the next, previous hunk, atop (under its file's head), an arrow on it; gg, G: the first, the last. Hunks only: no stop on files,
  nor threads.

## Split view

- Automatic, wide enough (full screen on a wide terminal; threshold to
  pick, about 160 columns: each side a usual line's width), unified
  again below it.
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

## Later, maybe

- Commenting on a line from the Code tab (nvim's r for now).
- Smarter pre-work (rename-only, formatting-only, the review agent
  labeling files read/skim/skip): not before the rules above prove short.
