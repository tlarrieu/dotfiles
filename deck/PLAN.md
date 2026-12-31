# Checking my code before it is pushed

Agents that didn't write the code look for what it breaks, on p, before it
goes to the remote. Nothing found: pushed. Else it's held, for me to choose
what goes to the agent, or to push it as it is.

Tried by hand on two pull requests (2026-12-31): 5 of 5, then 3 of 5 of the
points a good reviewer had made, 3 to 4 minutes with short reports, about
50k tokens written a check. Prompts: check/prompts/ (common.md, then one
question each: people, meaning, failures).

## What is checked

The checkout as it is, uncommitted and untracked included: the tree CodeOf
snapshots (work/code.go), against its Base. That tree's id is the check's key:
same tree, same answer, nothing run again. Changed since: the check shown is
marked as of before.

Skipped: nothing changed, or only noise, specs, docs.

Given to them: the purpose (the ticket's description, else the pull request's,
else the commits' messages), and the lines added (people, meaning: never what
was there before, or they excuse what's wrong as old) or base and tree
(failures).

## When

On p, alone: the one moment that tells the code is to go out. On trial: to be
taken back if it doesn't find enough that convinces (checks.jsonl tells).

- p: the check starts. Nothing sure found: what p does, by itself; doubts are
  left to read in the Jobs tab.
- Sure problems: not pushed, the row asks for me. i: sent to its agent. p
  again: the same code is pushed as it is, other code checked anew.
- p while they run: pushed right away, the check stopped. x: stopped, no push.
- The code changed meanwhile: not pushed; p: again.
- That code checked already, or nothing to check in it: at once.
- They failed, or ran out of time: not pushed, told so; p again pushes.
- Not checked out here: pushed unchecked, told so.

A branch without a pull request: pushed as before, not checked.

Deck closed meanwhile: started again, it shows what it showed (a file each,
~/.local/state/deck/verifies), and goes on: over by then with nothing sure, it
pushes, if the code is still that one. Several deck: pushed by one of them.

## How they run

One-off runs of the harness, by the daemon (they outlive deck), no agents of
deck's: no row, no notification, no slot.

- agents/harness.go: an optional part, check: a context, a prompt and a
  directory in, a report out. Claude: claude -p --output-format json
  --json-schema … --no-session-persistence --strict-mcp-config --tools
  Bash,Read. A harness without it: no checks.
- In the worktree of the code, never another. No Edit, Write nor Agent tool.
  Bash can still write: the tree is snapshotted again after, a difference that
  its agent didn't make told in the report.
- DECK_CHECK in their environment: deck's hooks return at once.
- The tree changes, or the worktree is swept: they're stopped.
- One check at a time a worktree, two in all; 8 minutes at most, then what
  came is shown and the missing question told.

## What they answer

JSON, a list of problems: title, file, line, steps, expected, sure (each step
confirmed) or not, older than the change or not. And what they couldn't
check. A last call tells which are the same one, told twice.

Kept in ~/.local/state/deck/checks/<tree>.json, 30 days.

## What I see

While they run, on the row and in its panes, unlike an agent at work:

- The row: in place of the count of commits to push, a glyph of its own
  (md shield search) and the questions answered, 1/3, pulsing in the accent as
  subagents do, on a faded row too. Not the agent's face: it is done.
- The Jobs tab: a card over the jobs', its kind "check", its time; a line a
  question (what people see, what it counts as, what can go wrong): running,
  or done with its count. Beside its title, its keys ("p: push now"). Counted
  on the pill as one job. x there stops it, and nothing is pushed. The tab is there for a
  check alone too: a pull request without an agent, an agent without jobs.
- The bottom line at the press: "Verifying before the push".

Once over:

- Nothing found: the glyph gives way to the push's own, then a line: pushed,
  verified in 3m 40s.
- Problems: the glyph still, yellow, with their count; the row needs me, as
  one whose agent asks does. A notification if deck isn't on screen. The card
  stays, over the jobs still, not among those over: a problem each, its file
  and line, what goes wrong, what's expected; sure ones first. i opens the
  prompt filled with them, to cut those I don't want before it goes; its agent
  is told to check each before it changes anything. x: the card gone.
- Failed: the glyph still, red, the card telling why.

checks.jsonl beside them: time, tokens, problems, then what I did:
sent, pushed as it was, let go of.
After a few weeks: whether they're right often enough to hold a push, and which
question is worth its cost.

## Steps

All built, 4 and 5 on trial since 2026-12-31.

1. check/prompts embedded, their texts put together (purpose, added lines),
   pinned by a test as prtexts are; the schema.
2. The harness's check part, Claude's and the fake one's; DECK_CHECK in the
   hooks.
3. The daemon: check, its result stored by tree, stopped as told above. By
   hand: deck agentd check [<dir>], printing the report. Usable from here.
4. p: starting it, pushing after it, held; the row's glyph, the card, x.
5. i, the notification, checks.jsonl.
