// Package agents: the agents, coding assistant sessions run by a harness
// (Claude Code today, others side by side), which the rest knows only
// through their state files (below): the panel
// (config/awesome/widgets/agents.lua, through agent-list), deck, the
// GitHub notifications' Fix action, agent-jump, agent-sweep, local-work.
// The scripts of the agents' lifecycle (agent-state, agent-list,
// agent-spawn, agent-pr, agent-sweep, agent-jump…, Claude's hooks) run
// here, as deck agent <name>, behind wrappers of those names; so do deck's
// helpers about them: their states, the prompts told, the spawns under
// way.
//
// They run in deck's daemon (deck/agentd), which tells their states, and
// through which they're told anything. One I started by hand past it, in a
// terminal: known by its hooks and its transcript alone, told nothing, until
// deck takes it over (see deck agentd adopt).
//
// # Harnesses
//
// Each harness has an adapter filling this contract, its parts called
// through do (Claude's: harness.go and claude.go; the fake one's, the
// smallest, required parts and transcript readers only: fake.go), and a
// label, an icon and a sound (its branding: notifications, their sound;
// see brand).
//
// Required:
//   - an adapter of deck's daemon, which runs it (deck/agentd: adapter.go)
//   - alive <pid>: whether a pid is one of its sessions (agent-list, sweep)
//   - its states: each session's told as it changes, through agent-state,
//     from its hooks (Claude: deck agent claude-hook; the fake one's agent
//     tells them itself); without hooks, agent-list would have to guess
//     from the process
//
// Optional (what goes without it, in parentheses):
//   - title <transcript>: a session's title (deck's rows, notifications)
//   - last_words <transcript>: what it said last (the "Done"
//     notifications' body, when agent-state isn't told)
//   - first_prompt <transcript>: the prompt it started on (agent-pr's
//     agents tell their pull request by it; else by branch only)
//   - interrupted <transcript>: whether its turn ended on an interrupt (it
//     shows as busy until its next state)
//   - handed_over <transcript>: whether it continued in another session
//     it shows (it lists as an agent of its own)
//   - background <pid>: whether it runs in its harness's own background,
//     without a terminal (what it inherited of one isn't its; not adopted)
//   - busy <pid>: whether its turn left something running (no monitoring
//     state: done at once)
//   - tools <pid>: the tools it runs, one pid a line (a permission granted
//     shows as attention until the tool is over: see the tools field)
//   - watch: how an agent is to wait on something that takes a while (a
//     CI job), in words, for prompts (agent-pr's; else: in the
//     background, not by sleeping in the foreground)
//   - skills [dir]: the skills a first prompt can call, one a line:
//     <name>, a tab, <description>, then a tab, <what it takes> if it
//     tells (deck's first prompt dialog lists them); [dir]: the repository it would start in
//
// # State files
//
// Live sessions, one state file each in $XDG_RUNTIME_DIR/agents, named
// after the session id (written by agent-state, through a rename; dot
// files are temporary, or no session's: marks, notifications' ids). A
// state file holds one line: these fields (source.AgentFields), space separated,
// missing values written as -:
//   - state: running, done, idle or attention (agent-list tells monitoring
//     too); view: continued in another session, which it shows (agent-list
//     leaves them out)
//   - pid: the agent's process (the harness's)
//   - started: when the session started (epoch)
//   - window: its terminal's X window id (this one and the next two: of an
//     agent in a terminal, done there: seen once on screen)
//   - listen_on: its kitty's remote control socket
//   - kitty_window: its kitty window id
//   - project: the git repository (or directory) it runs in
//   - transcript: its transcript path
//   - since: when the current turn started (epoch)
//   - pr: the pull request it works on, as <owner/repo>#<number> (see
//     sessionPR), as of its last hook
//   - root: the top of its worktree (- when it holds a space)
//   - untold: yes: done, its turn over on something left running
//     (monitoring), its "Done" not told yet (see State)
//   - harness: the harness running it; missing in older files: Harness()
//   - tools: attention: the tools it ran as it asked (see tools in the
//     contract), comma separated: a new one tells it got what it asked for
//     (a permission: no hook tells, until the tool is over), see List
//   - daemon: yes: run by deck's daemon, no terminal of its own (see
//     deck/agentd): told, stopped through it
package agents
