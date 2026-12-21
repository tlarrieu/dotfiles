# Direct access to the detail pane's tabs

Draft, 2026-12-21. The keys themselves are still to be chosen (see Open
questions); everything else below is agreed.

## Today

- A row's tabs come in the order its task wants (`tabOrder`, tabs.go):
  Agent, Pending, then the row's main tab (Overview, Ticket or Issue),
  Discussion, Code, reordered per row (Discussion first when it waits on
  me, and so on).
- `ctrl+tab` / `ctrl+shift+tab` (sent by kitty as `alt+tab` /
  `alt+shift+tab`) are the only way between them: one step at a time, so
  reaching Code from Overview can take three presses, and how many depends
  on the row.
- Digits `1`–`4` picked a tab by its fixed index until 2a0a12c7
  (2026-12-09), which dropped them as dead code.

## What we want

One key per kind of tab, the same tab wherever its pill sits:

| Tab kind | Rows that have it |
|---|---|
| Agent | an agent on it, or why none started |
| Main (Overview, Ticket, Issue: `tabMain`) | pull requests, tickets, Sentry issues |
| Discussion | pull requests, tickets |
| Code | pull requests; local work, agents' work when it changed something |
| Pending | work not on origin yet |

- **Pane not showing** (a narrow window, the list alone): the key opens the
  details full screen on that tab, as `tab` would, on the tab asked.
- **Row without that tab**: nothing moves; the status line says so and why
  where it can (e.g. "No Code tab: nothing changed there", "No Discussion
  tab on local work").
- **Line mode, comment mode**: the key leaves the mode, then shows the tab
  (as stepping off the tab drops the mode today, see `lineOn`, `talkOn`).
  Line mode swallows unknown non-`ctrl+` keys (`lineKey`'s default), so the
  keys must be passed through explicitly, as `T` is.
- **The tab chosen holds** on that row like a `ctrl+tab` pick (`setTab`:
  `tabRow`), its pills reordering under it.

## Steps

1. **`showTabKind(kind)`** in tabs.go: the tab if the selected row's
   `tabOrder` has it (`setTab`), else why not told; the pane opened full
   screen when `!detailShown()`; line and comment modes left first.
   `tabMain` stands for Overview, Ticket and Issue alike.
2. **Why-not messages**: one per missing kind, from what the row is
   (`noPR`, `r.Issue`, `r.Ticket`, `codeShown`, `pendingShown`,
   `agentTabShown`).
3. **Keys**: bound in `key` (model.go), passed through `lineKey` and
   `talkKey`. Pick keys that don't clash with the per-row actions (s, a, e,
   p, l, P, v, m, O, x, f, i, …) or the chords (`gg`, `gp`, `zz`, `za`,
   `yy`).
4. **The peek** (peek.go): it has tabs too, stepped with `ctrl+tab`. Same
   keys there, or not (see Open questions).
5. **Pills**: maybe each pill tells its key (a dim letter or digit before
   its name), only when there's room. Measure the tab bar on an 80-column
   window first.
6. **Help page** (view.go `keyRows`): the keys in Side pane › Pane, next
   to `ctrl+(shift+)tab`; checked to still fit in 41 lines at 155 columns
   (see the compact fallback in `viewHelp`).
7. **Tests**: each kind from a row that has it, from one that doesn't
   (nothing moves, why said), from the list alone on a narrow window, from
   line mode and comment mode (left); the tab holding through a reorder.

## Later: a mode for editing the row

Not fleshed out yet. This is a note to come back to when we reopen the plan.

The idea is a mode dedicated to changing the current row: assignee, labels,
status, priority, project, reviewers, draft, and the like. Those keys (`s`,
`a`, `l`, `p`, `P`, `e`, `m`, `v`…) would then work only inside the mode,
which frees single letters at the top level for direct tab access. That's
the only reason to have it. Weigh it against the cost of one extra key press
for every edit.

## Open questions

- **Which keys.** Candidates, to settle before step 3:
  - digits `1`–`5`, fixed (Agent, main, Discussion, Code, Pending), as
    deck had before; on my layout they may need shift;
  - `alt+<digit>` through kitty (as `alt+tab` already is), free in every
    mode;
  - `g` + a letter (`ga`, `go`, `gd`, `gc`, `gP`), vim-like, next to `gg`
    and `gp`;
  - single letters freed lately (`R`, `d`, `b`, `n`…).
- **The peek**: the same keys on its tabs, or `ctrl+tab` alone there?
- **Pills telling their keys**: worth their width, or the help page
  enough?
- **Pressing the key of the tab already shown**: nothing, or something
  useful (back to its top, as `gg`; its first unread)?
