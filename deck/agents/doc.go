// Package agents: the agents, coding assistant sessions run by a harness
// (Claude Code today, others side by side), which the rest knows only
// through their state files (below): the panel
// (config/awesome/widgets/agents.lua, through agent-list), deck, the
// GitHub notifications' Fix action, agent-jump, agent-sweep, local-work.
// The scripts of the agents' lifecycle (agent-state, agent-list,
// agent-spawn, agent-pr, agent-sweep, agent-jump…, Claude's hooks) run
// here, as deck agent <name>, behind wrappers of those names; so do deck's
// helpers about them: their terminals (kitty's remote control), their
// states, the prompts told, the spawns under way.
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
//   - launch [--prompt] [--context]: the fish command running an agent in
//     the current directory (agent-spawn): its first prompt in fish
//     variable $prompt with --prompt (else interactive), more instructions
//     in $context with --context; it exits non-zero on failure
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
//   - idle_shown <kitty socket> <kitty window> <since>: whether its
//     terminal shows it idle, its turn (since <since>) over: what an
//     interrupt leaves no trace of in the transcript tells
//   - handed_over <transcript>: whether it continued in another session
//     it shows (it lists as an agent of its own)
//   - background <pid>: whether it runs without a terminal; terminals
//     <session> <transcript>: those showing it, one per line, <X window>
//     <kitty socket> <kitty window>; attach <session>: the command showing
//     it in a new one (agent-jump can't reach them)
//   - busy <pid>: whether its turn left something running (no monitoring
//     state: done at once)
//   - tools <pid>: the tools it runs, one pid a line (a permission granted
//     shows as attention until the tool is over: see the tools field)
//   - watch: how an agent is to wait on something that takes a while (a
//     CI job), in words, for prompts (agent-pr's; else: in the
//     background, not by sleeping in the foreground)
//   - skills [dir]: the skills a first prompt can call, one a line:
//     <name>, a tab, <description> (deck's first prompt dialog lists
//     them); [dir]: the repository it would start in
//
// # State files
//
// Live sessions, one state file each in $XDG_RUNTIME_DIR/agents, named
// after the session id (written by agent-state, through a rename; dot
// files are temporary, or no session's: marks, notifications' ids). A
// state file holds one line: these fields (see fields), space separated,
// missing values written as -:
//   - state: running, done, idle or attention (agent-list tells monitoring
//     too); view: continued in another session, which it shows (agent-list
//     leaves them out)
//   - pid: the agent's process (the harness's)
//   - started: when the session started (epoch)
//   - window: its terminal's X window id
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
package agents
