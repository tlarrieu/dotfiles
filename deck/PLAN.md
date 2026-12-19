# Commenting: from the Discussion tab, written in place

Comments written where they go: a new one in a box at the Discussion
tab's bottom (as a chat's), a reply right under what it answers, an
edit in the comment's own place. Comment mode on the Discussion tab
alone, c its key; enter gone from the pane.

Now: enter toggles comment mode (Discussion, Code tabs), edits the
description (Overview); c, from any tab, a dialog answering the latest
comment (ctrl+n/p older ones, a new comment past the latest); C the
dialog editing my latest. All of that goes.

## Keys

- Discussion tab (a pull request's, a ticket's):
  - c: comment mode, on the first comment in sight; none at all: the
    bottom box.
  - cc (the second c within 300ms of the first): my latest comment
    selected, edited in place; none of mine: said so, comment mode on
    where c put it.
  - C: the bottom box, always (a new comment), in comment mode too.
- Comment mode (as now: j/k, J/K, gg/G, x, +, y/o, esc): c on someone's
  comment: a reply, its box right under it (in its thread, else quoting
  it, its author mentioned, as now); on mine (a draft of my pending
  review too): it edited in place. A reply in a thread of mine alone:
  none (C, a new comment, instead).
- Overview tab: c edits the title and description (enter did).
- Elsewhere (the list beside, Agent, Overview's C, Code outside line
  mode): c and C nothing. enter: nothing in the pane.
- Code tab: no comment mode; line mode takes over its threads (see
  below).

## The boxes

- The bottom box: pinned at the tab's bottom, as the Agent tab's prompt
  (see inline.go), the tab full screen while it's open (back beside the
  list after, as that one), scrolled to its end.
- Inline: a card drawn in the tab's lines, under the selected comment
  (replying) or instead of it (editing, its text in it), the comment
  framed above it; the tab scrolled to keep it in sight as it grows.
- Both: the textarea as now (markdown, @-mentions, alt+enter a line
  break); enter sends, esc closes. What's typed and not sent kept as a
  draft, by row and target (new comment, reply to a comment, edit of
  one), back in its box next time, told on it.
- Sent: shown at once as now (talkChange), its details fetched again.
- The dialog's ctrl+n/p (another comment answered) goes: the cursor
  picks what's answered.

## Line mode (Code tab)

- j/k step onto the threads under a line too (each one a stop, after
  the line it ends on, before the next line), as onto lines: on someone's
  thread, c a reply in it (its box under the thread), x it resolved
  (unresolved); on my draft, c it edited in place, x it deleted.
- On a line: c a new comment on it, always (a thread there or not: the
  thread's own stop answers it), its box under the line; v then c a new
  one on the range, under its last line.
- Editing my draft: in its place.

# Code tab: annotating an agent's work

Steering an agent from its diff: notes on the lines of its work (a work
row's Code tab, its Pending tab when never pushed), written while
reading, sent to it in one prompt, each with its file, its lines and
their code, so it knows what I mean without my saying where.

Already there: line mode (lines.go: the cursor, j/k, h/l, þ/ß, v a
range, c, x), off on local work (workDiff); the inline prompt's sending
(sendPieces, queued while the agent's at work, see inline.go); spawning
in place (agent-spawn, AGENT_DIR, AGENT_IN_PLACE: as agent-pr does).

## The mode

- c on a work row's Code tab (its Pending tab too), full screen, a file
  shown: line mode, as on a pull request's, its keys the same.
- c, enter: a note written (the text prompt, headed with the file and
  its lines), on the cursor's lines or the range; on a note of mine
  there, it written anew; x: that note dropped (no confirming: nothing
  sent yet).
- v out of the mode (the Code tab, the Pending tab): the notes sent (see
  Sending); none: said so. In the mode, v stays the range.
- The bottom line telling the mode, and how many notes wait (as a
  pending review's count).

## The notes

- Kept by the row's work (its diff key, work:<dir>), in memory only:
  deck quitting drops them.
- Each one: its path, its lines (first, last: side and number, as
  lineRef), their code as the diff had it (the lines' text, +/- kept),
  its text, sent or not.
- Drawn under their last line as a draft thread is (diffThreads: none
  for local work now), told apart from GitHub's (mine, local, its own
  mark); sent ones dimmed.

## Following the code

The agent keeps editing: the work's diff fetched again (as now, while
shown), each note found again by its code, not its numbers.

- Its lines' code found again in the file's new diff (the same lines,
  in order, the same side): the note moved there, its numbers updated.
- Not found:
  - sent: dropped (taken as dealt with);
  - not sent yet: kept, outdated, at its file's top (as GitHub's
    outdated threads), still sent with the rest, its code as it was;
    c on it written anew, x dropping it.
- Its file gone from the diff (reverted, committed: work_diff's base
  moved): as not found.

## Sending

- v: a dialog asking for a message (optional, on top of the notes),
  then sent as one prompt: the message, then each note in turn:

      path:12-14
      ```
      + the annotated lines, as the diff showed them
      ```
      the note

  (outdated ones told so: "these lines have changed since").
- Its agent up: sent as the inline prompt sends (sendPieces), queued
  while it's at work, shown pending in its Agent tab until its
  transcript has it; the notes marked sent, kept on their lines.
- No agent on the row: one spawned in place, in the row's checkout
  (agent-spawn, AGENT_DIR=r.Dir, AGENT_IN_PLACE), the prompt its first;
  the row's spawn mark as ever (see spawnFor).
- Failed: told why, the notes left unsent.

## To check while building

- That paneCodes, cursorRow shading, the range work as they are on
  work_diff's output (a unified diff like GitHub's: they should).
- How a work row's Pending tab draws its diff (the same diffTabHunks?):
  the mode wired there too.
- Spawning in place on a row with no agent: its Dir a worktree with a
  branch (most), the main checkout itself (AGENT_IN_PLACE there too?).
