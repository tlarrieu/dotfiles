# e archives a row, as in Gmail

Draft, 2026-12-29. Nothing here is built. What I recommend is written as the
plan; the choices left to you are under Open questions.

## Today

- A row leaves deck when its work ends: a pull request merged or closed, a
  ticket done (folded, `za` shows it).
- `e` marks handled: comments, threads, a mention, a flag. The row stays,
  dimmed. Pressed again on a pull request with nothing left, it undoes that.
- One exception: on a done ticket talked about since, `e` already makes the
  row leave the board. No list shows what was dismissed that way.
- Items I'm only mentioned on follow the standard flow since today: listed
  until closed, dim once I answered or pressed `e`. So they pile up: a ticket
  that stays open for months stays listed for months.

## What we want

**`e` puts a row away; it's never lost, and comes back by itself when
something happens on it.**

### What `e` does

| Row | `e` |
|---|---|
| Someone else's: a review, a pull request or ticket I'm mentioned on | archives it |
| My ticket, done but talked about since | archives it (replaces the exception above) |
| My open pull request or ticket | marks handled, as today: my own work doesn't leave my sight |
| With a feature flag to enable | the flag first, as today |
| With an agent on it, or work not pushed | refused, saying why |
| Sentry issues, local work | nothing, as today |

Archiving also acknowledges what was said so far, so a row coming back only
counts what's new.

The status line says `archived · ge: see them`, and the cursor goes to the
next row.

### Where archived rows are

- **`ge` opens the archive**, a view like the projects' (`b`): the latest
  archived first, each telling when. Details, tabs and the filter work there
  as anywhere. `ge` or `q` goes back.
- **`e` there brings the row back.** `ge` then `e` is thus the undo: the row
  just archived is the first one.
- A section with archived rows says so on the line that tells its done ones:
  `3 done · za: show · 2 archived · ge`.
- Archived rows count nowhere: not in the focus view, `þ`/`ß`, nor the
  reviews counter in the awesome bar.
- The filter outside the archive doesn't list them, but says when some match:
  `2 archived match · ge`.

### What brings a row back by itself

- Someone else says anything there, **mentioning me or not**. This is the
  case you raised: the conversation going on without naming me again.
- I'm mentioned again, or my review is asked again.
- It becomes mine (assigned to me), or an agent starts on it.

Not: a push, CI, a label, a status, a bot, or my own words. It comes back
where it was, marked new.

### When it leaves the archive for good

When its work ends, as any row: merged or closed; for a ticket, done (30 days
later for one of mine still being talked about). The archive is what I put
away among what's still open, not a history.

## How

- **One file**, `~/.local/state/deck/archived`, a line per row: its key, when,
  and the latest word it had *as shown* when I pressed `e`. Compared with
  that, not with the time of the key press: a comment posted a minute before,
  that deck hadn't fetched yet, must still bring the row back.
- **deck decides, the trackers keep listing.** An archived row stays in the
  caches, so it can be shown and can come back without a fetch.
- **Linear lacks a signal.** Pull requests tell when someone else last spoke
  (`said`). Tickets only tell their last update, which moves on any edit,
  mine included. `linear-issues` needs a `said` column too, asked for
  archived tickets alone, to keep the tracker as fast as it is.
- **A failed or partial fetch never prunes the archive**, as `pruneAcked`
  does already.
- `acknowledged-mentions` stays: my own rows still need it.

## Steps

Each leaves deck working. Steps 1 to 3 land together: `e` must not hide
anything before `ge` exists.

1. **The archive** (new `archive.go`): the file, archive / bring back / is it
   back, pruning. Tests: a word already posted but not fetched, my own words,
   a bot's, a new mention, a review asked again, a failed fetch.
2. **`said` on tickets** (`track/linear.go`, `linearjs.go`, the fake portal).
3. **The view and `e`** (`model.go`, `ack.go`, `view.go`): `ge`, `e` by the
   table above, the section line, the filter's. A row whose child is still
   listed stays shown above it, dim, as done ones do.
4. **Outside deck**: the review tracker tells archived ones in its cache, for
   the awesome counter.
5. **The old exception dropped**: done tickets talked about go through the
   archive; what was dismissed before stays dismissed.
6. **Help**: `e` and `ge` on the help page (already full at 155x41: a row has
   to go or be shared), `deck help` texts.

## Open questions

None answered yet (2026-12-29): to settle before step 1. The plan above is
written as if my recommendations held; 1 and 2 change the table of what `e`
does, 3 what brings a row back.

1. **`e` on my own open pull requests and tickets.** I'd keep "mark handled".
   The alternative is archiving everywhere: one meaning for the key, but a
   pull request of mine could sit forgotten while waiting on someone.
2. **A review asked of me and not done: can `e` archive it?** I'd say yes, it
   comes back when asked again or talked about. The risk is a reviewer
   forgotten because nobody spoke again. The alternative is to refuse until I
   gave a verdict.
3. **Mute.** Gmail has it for threads that never stop: archived, back only
   when I'm mentioned. I'd leave it out until the archive proves too noisy.
4. **`ge`** as the key: free today, next to `gp` and `gd`. `e` then reads the
   same in both places.
