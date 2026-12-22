# Claude's stream-json, headless

What `claude -p --input-format stream-json --output-format stream-json`
speaks, as found on 2.1.355 (2026-12-22): undocumented for direct use, the
sessions recorded here pin it (see TestClaudeRead).

- **`--permission-prompt-tool stdio` is needed** (undocumented value, the
  Agent SDK's): without it requests are denied without asking us, and
  AskUserQuestion / ExitPlanMode aren't even among the tools.
- **Control messages**, both ways: `control_request` {request_id, request:
  {subtype…}}, answered by `control_response` {response: {subtype:
  success|error, request_id, response}}. Ours: `initialize` (first; its
  response lists commands, models, agents: the `/` and model pickers),
  `interrupt`, `set_model` {model}, `set_permission_mode` {mode}.
- **Requests**: `can_use_tool` {tool_name, input, tool_use_id, description,
  permission_suggestions}. Answers: {behavior: allow, updatedInput} or
  {behavior: deny, message}. Until answered, the turn waits.
- **Always allow**: the suggestions sent back as `updatedPermissions`;
  Claude writes the rule itself (localSettings: the project's
  `.claude/settings.local.json`). Send only the `addRules` one: the others
  open the directory and switch to acceptEdits for the session.
  Its first such write also adds `**/.claude/settings.local.json` to the
  global gitignore (home/.gitignore here).
- **Questions**: AskUserQuestion is a `can_use_tool` too, allowed with
  `answers` {question: label} added to its input. **Plans**: ExitPlanMode
  likewise, its `input.plan` the text.
- **Interrupt**: the turn ends in `result/error_during_execution`, the
  session goes on. A request waiting is taken back by
  `control_cancel_request`: its dialog must close.
- **A prompt sent mid-turn** joins the running turn (one `result` for
  both), as in the TUI: don't count results per prompt.
- **`system/init` comes with each turn**, not once at launch, and not
  before the first prompt: a session spawned without one needs its id from
  us (`--session-id`).
- **Commands**: skills, `/compact` (`compact_boundary`), `/clear` go as
  plain prompts. `/clear` changes the session id (`conversation_reset`,
  then a new `init`): the daemon needs an id of its own for an agent.
- **Killed mid-turn**, then `--resume <id>`: same history, idle.
- **MCP servers** (2.1.356): `mcp_status` ({mcpServers: [{name, status:
  connected|needs-auth|failed|disabled|pending, error, transport, scope,
  tools}]}), `mcp_reconnect`, `mcp_toggle` {enabled}, `mcp_clear_auth`,
  each with {serverName}; `mcp_authenticate` answers {authUrl}, to open: it
  listens for the sign-in's end itself, then connects.
- **Cost**: each `result`'s `total_cost_usd`, the session's so far (kept
  past a `--resume`); `get_usage` answers {session: {total_cost_usd,
  total_api_duration_ms, total_duration_ms, total_lines_added,
  total_lines_removed, model_usage: {<model>: {costUSD, inputTokens…}}}}.
- **Effort**: `apply_flag_settings` {settings: {effortLevel}}, any value
  taken without a word; what it runs on, `get_settings`' `applied` {model,
  effort: null when its model takes none}.
- **Settings**: `set_model` checks the model, both answer errors in words.
  `generate_session_title` {description, persist: true} writes the title
  in the transcript (headless, Claude doesn't by itself).
- **A user message with `shouldQuery: false`** is added without a turn,
  but still ends in a `result`, `num_turns: 0`: not to be taken for a
  turn's end. So do `/compact` and `/clear`.
- **Not tried**: claude's own idle behaviour over hours.
- **Subagents' messages** carry `parent_tool_use_id`; only whole ones, no
  pieces. **A background command over** wakes it: a turn with no prompt
  of ours, told by `status: requesting`.
