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

## First, making room: single-letter actions folded together

Fewer top-level letters taken, so the tab keys can have some. One action at
a time; each designed here before it's built.

### Merging folds into `s`, the pull request's lifecycle

Agreed and built 2026-12-21 (prstatus.go; `m` unbound). `s` already means
"its state" on tickets and Sentry issues (a status picker each, see
`openStates`, `setIssueStatus`); on a pull request it only toggles draft /
ready behind a confirm. It becomes a status picker too, merging in it, and
`m` is freed.

- **`s` on one of my open pull requests**: a picker, `acme/api#4127:
  status`, its items in lifecycle order, each with its face's glyph, the
  current one marked `now` (as the ticket picker):
  1. `Draft`
  2. `Ready for review`
  3. the merge step, as the queue allows it (`r.Merge.Queue`):
     - `out`: `Merge when ready` (joins the queue, the check before
       queueing kept: `queue_concerns`, then `concerns`);
     - `in`: `Leave the merge queue`;
     - `page` (not ready for the queue): `Merge on GitHub`, its page's
       merge box opened, as `m` did.
  4. `Close` (confirmed: a yes/no, as `confirm`); on a closed one,
     `Reopen` instead.
- **Always the picker**, never a toggle: from an open one, back to a
  draft or on to the queue, in one press of `s` and a pick (the
  confirm and its wording gone: it read as if the pull request were a
  draft when it offered to make it one).
- **No confirm for draft / ready**: picking is the deliberate step.
- **Items not possible now are shown dimmed**, not pickable, why told
  where the note goes (`pickItem` gets a `disabled` reason): on a draft,
  the merge step ("a draft can't be merged: ready for review first");
  queued, `Draft` ("in the merge queue: leave it first"). Picking one: the
  why said, the picker kept open.
- **Picking the current one** (`now`): nothing, as the ticket picker.
- **Someone else's pull request, a merged one**: no picker, why said, as
  `toggleDraft` says it today.
- **`m`**: unbound, the help page's GitHub group updated (`s`: status,
  merge, close).

To check while building: closed pull requests leave the board at the next
refresh, so `Reopen` shows only between closing one and that refresh,
unless deck comes to show closed ones.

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
   p, l, P, v, O, x, f, i, …; m freed, see above) or the chords (`gg`, `gp`, `zz`, `za`,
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

## Decided

Chosen 2026-12-21:

- **Free single letters** for the tabs, which ones once room is made (see
  above). Considered and set aside: digits `1`–`5` (shifted on my
  layout), `alt+<digit>` through kitty, `g` + a letter.
- **The peek** takes the same keys.
- **Pills tell their keys**: a dim letter before the name, when there's
  room.
- **The key of the tab already shown**: nothing.

### Nothing more folds

Decided 2026-12-21: merging is the only action folded. Considered and
set aside: `O` (merge queue in browser) into `s`'s picker; `L` (MCP
login) into `r` while signed out; `x` into an agent picker on `t`; the
agent actions (`f`, `i`, `p`, `x`, `t`) in one picker; a ticket's fields
(`p`, `l`, `P`, `a`) in one picker. The tab keys take from what's free:
`b`, `d`, `m`, `n` and uppercase `B D E F H M N Q R S U V W X Y Z`.

## Open questions

- **Which letters**, among those free (see above).
