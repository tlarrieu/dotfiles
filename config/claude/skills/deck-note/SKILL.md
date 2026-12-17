---
name: deck-note
description: "Read or write the user's deck note on the ticket, pull request or Sentry issue you work on (or another one), to leave instructions for later or pick them up. Use when the user says to save something to the note, leave it for later, note it on the ticket, or to read, follow or check the note. Also when you set something up to run later (a maintenance task, a script, a follow-up) whose link and parameters the user will need again."
---

# The deck note

deck (the user's board) keeps a note of theirs on each row: a ticket, a pull request, a Sentry issue. It's markdown, private to this machine (never sent to Linear or GitHub), shown in deck as soon as it's written. Use it for what has to survive this session: instructions for later, links, parameters.

`deck note` works on the row you were started on by default. Name another with `--on`: a ticket id (`INV-31`) or its Linear link, a pull request (`owner/repo#123`) or its GitHub link, a Sentry issue (`sentry:<id>`). Outside an agent deck started, `--on` is required.

- Read it: `deck note` (or `deck note --on INV-31`). No note: it says so on stderr.
- Add to it: `deck note add`, the text on stdin. Use a heredoc for anything multi-line:
  ```sh
  deck note add <<'NOTE'
  ## Backfill totals
  Maintenance task: https://…
  Run with: `batch_size=500`, `dry_run=false`
  NOTE
  ```
- Rewrite it: `deck note set` (same input), or edit the file in place: `deck note path` gives it. Clear it: `deck note clear`.

Rules:
- Prefer `add`: the note holds the user's own words too. Rewrite or clear only what you put there, or when the user asks.
- Write what someone needs to act later without this conversation: the link, every parameter with its value, the order of steps, what to check first. No narration of what you did.
- Asked to follow the note: read it, and treat it as the user's instructions for this row.
- When something you set up will need running later (a maintenance task created for a ticket, a script to run after a deploy), save its link and parameters to the ticket's note, then tell the user you did.
