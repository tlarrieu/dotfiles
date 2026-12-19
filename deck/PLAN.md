# Agents: worktrees kept in place

A spawn waits 2.6-2.9s on `git worktree add` (132k files), then 1.2-2s of
setup beside its agent (deck agent spawn-times, 2026-12-18/19). Goal: under
250ms to a worktree ready, setup included, by reusing them.

Done: slots 1-5 (were 11-19: Redis has 16 databases), their test databases
made once (the old 11-17 and per-branch ones dropped; per-branch databases
opted out of in ~/.env, sourced by fish and the X session).

## The pool

- 5 worktrees a repository, made ahead of time in
  `<parent>/<repo>-agents/<repo>-<1-5>`, kept for good: an agent ending
  frees its slot, never removes its worktree.
- Past 5: made as needed in `/tmp/<repo>-agents/<repo>-<6…>` (slots 6-15,
  Redis's room), removed as today once their agent ends (and gone on
  reboot: /tmp is emptied at boot).
- A pool slot whose worktree is gone (removed by hand, broken): made
  again, by the next spawn needing it or the warm-up command.
- Kept as today: a worktree holding uncommitted changes or commits on no
  branch, its slot taken (told once).

## An agent ending (sweep)

- Its processes stopped, as today.
- Pool worktree: HEAD detached (its branch free to check out elsewhere),
  its own branch deleted if empty, its pull request's ref deleted, as
  today; its files, tmp and caches left; the slot idle.
- Overflow worktree: removed, as today.

## A spawn (reuse)

- An idle pool slot first (the lowest), else a new one (a missing pool
  slot made again, else overflow).
- Reused: `git clean -fd` (untracked, ignored files kept), then
  `git checkout --detach <commit>`, or the branch.
- Its setup: a refresh hook (`~/.config/deck/agent-setup/<repo>.refresh`,
  new): generated files that changed copied again; links, node_modules,
  databases already there. A new worktree: the full hook, as today.
- Timed in spawn-times as today (worktree, setup, setup-done).

## A view of them in deck

- ç: an overlay over deck (as help, a peek), esc closing it.
- A row a slot, the pool's and the overflow's: its slot, its state (idle,
  busy, kept, missing), its agent when busy (its title), its branch else
  the commit it's detached at, its size on disk (du, measured behind).
- Actions on the row: recreate (removed, made again, the full setup),
  remove, open a shell in it (a kitty window); on the pool: warm up (its
  missing slots made now).

## Later, maybe

- Idle worktrees moved to master's latest in the background, so a reuse
  checks out few files: only if reuse is still over 250ms.
- Code tab: commenting on a line (nvim's r for now).
- Code tab: smarter pre-work (rename-only, formatting-only, the review
  agent labeling files read/skim/skip): not before the rules (noise,
  specs, viewed, a file at a time) prove short.
