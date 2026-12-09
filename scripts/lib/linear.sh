# shellcheck shell=bash
# Shared by linear-issues and deck (a ticket's details). Source it:
# . "$assets/lib/linear.sh"
#
# Linear, through the MCP portal (see mcp-portal: API keys aren't allowed on
# the workspace): each call a JavaScript function the portal runs, calling
# Linear's MCP tools (codemode.linear_mcp_server_<tool>), its result printed
# as JSON.

# Runs <code> (an async arrow function) in the portal, with p() at hand to
# read a Linear tool's answer (its text content, JSON). Prints what it
# returns, as JSON. Exits as mcp-portal does: 2 signed out or not
# configured, 1 on a failure
# Usage: linear_js <code>
linear_js() {
  local code
  code="async () => { const p = x => Array.isArray(x) ? JSON.parse(x[0].text) : (typeof x === 'string' ? JSON.parse(x) : x); return await ($1)(); }"
  "$(dirname "${BASH_SOURCE[0]}")/../mcp-portal" call portal_codemode_execute "$(jq -cn --arg code "$code" '{code: $code}')"
}

# A ticket, as deck's Ticket tab reads it: its description in full, its
# relations, the pull requests attached to it, its comments (the latest 20,
# oldest first)
# Usage: linear_issue <identifier>
linear_issue() {
  # shellcheck disable=SC2016 # JavaScript
  linear_js "async () => {
    const id = $(jq -cn --arg id "$1" '$id');
    const [issue, comments] = await Promise.all([
      codemode.linear_mcp_server_get_issue({id, includeRelations: true}).then(p),
      codemode.linear_mcp_server_list_comments({issueId: id, limit: 20, orderBy: 'createdAt'}).then(p)]);
    return {issue, comments: (comments.comments || comments).slice().reverse()};
  }"
}

# Changes a ticket: <fields> (a JSON object) as save_issue takes them
# ({"state": "<id>"}, {"priority": 0-4}, {"assignee": "me"},
# {"assignee": null}, {"addLabels": [...],
# "removeLabels": [...]}, {"project": "<id>"}, {"project": null}); prints
# the ticket's id once saved
# Usage: linear_save <identifier> <fields JSON>
linear_save() {
  # shellcheck disable=SC2016 # JavaScript
  linear_js "async () => {
    const saved = p(await codemode.linear_mcp_server_save_issue({...$(jq -c . <<<"$2"), id: $(jq -cn --arg id "$1" '$id')}));
    return saved.identifier || saved.id || true;
  }"
}

# Comments on a ticket: <body> (markdown), as a reply in the thread of
# <parent> (its first comment's id) when given; prints the comment's id
# once saved
# Usage: linear_comment <identifier> <body> [<parent comment id>]
linear_comment() {
  # shellcheck disable=SC2016 # JavaScript
  linear_js "async () => {
    const args = {issueId: $(jq -cn --arg id "$1" '$id'), body: $(jq -cn --arg b "$2" '$b')};
    const parent = $(jq -cn --arg p "${3:-}" '$p');
    if (parent) args.parentId = parent;
    const saved = p(await codemode.linear_mcp_server_save_comment(args));
    return saved.id || true;
  }"
}

# The labels a team's tickets can take (its own, the workspace's), their
# names, one a line, groups left out
# Usage: linear_labels <team name or id>
linear_labels() {
  # shellcheck disable=SC2016 # JavaScript
  linear_js "async () => {
    const team = $(jq -cn --arg t "$1" '$t'), out = [];
    for (let cursor, n = 0; n < 10; n++) {
      const r = p(await codemode.linear_mcp_server_list_issue_labels({team, limit: 100, ...(cursor ? {cursor} : {})}));
      out.push(...(r.labels || []).filter(l => !l.isGroup && !l.archivedAt).map(l => l.name));
      if (!r.hasNextPage) break;
      cursor = r.cursor;
    }
    return [...new Set(out)].sort((a, b) => a.localeCompare(b)).join('\\n'); // (a string: printed as it is)
  }"
}

# A team's members (the active ones, guests left out), me among them
# always (of it or not), one a line: their id, their name, yes when it's
# me (else -), tab separated
# Usage: linear_members <team name or id>
linear_members() {
  # shellcheck disable=SC2016 # JavaScript
  linear_js "async () => {
    const team = $(jq -cn --arg t "$1" '$t');
    // Every page of them (Linear tells 50 at a time), me asked meanwhile
    const users = async () => {
      const out = [];
      for (let cursor, n = 0; n < 20; n++) {
        const r = p(await codemode.linear_mcp_server_list_users({team, limit: 250, ...(cursor ? {cursor} : {})}));
        out.push(...(r.users || r));
        if (!r.hasNextPage) break;
        cursor = r.cursor;
      }
      return out;
    };
    const [me, all] = await Promise.all([codemode.linear_mcp_server_get_user({query: 'me'}).then(p), users()]);
    // Me always, of the team or not (a support team's ticket, say)
    if (!all.some(u => u.id === me.id)) all.unshift(me);
    return all.filter(u => u.isActive !== false && !u.isGuest)
      .map(u => [u.id, u.name, u.id === me.id ? 'yes' : '-'].join('\\t')).join('\\n'); // (a string: printed as it is)
  }"
}

# A team's statuses, one a line: their id, their name, their type (triage,
# backlog, unstarted, started, completed, canceled, duplicate), tab
# separated, in Linear's order: by type, then (started ones) in progress,
# on hold, in review (Linear tells no position)
# Usage: linear_states <team name or id>
linear_states() {
  # shellcheck disable=SC2016 # JavaScript
  linear_js "async () => {
    const team = $(jq -cn --arg t "$1" '$t');
    const types = ['triage', 'backlog', 'unstarted', 'started', 'completed', 'canceled', 'duplicate'];
    const started = n => /review/i.test(n) ? 2 : /hold/i.test(n) ? 1 : 0;
    const r = p(await codemode.linear_mcp_server_list_issue_statuses({team}));
    return (r.statuses || r).slice()
      .sort((a, b) => types.indexOf(a.type) - types.indexOf(b.type) || started(a.name) - started(b.name))
      .map(s => [s.id, s.name, s.type].join('\\t')).join('\\n'); // (a string: printed as it is)
  }"
}

# The commit a new piece of work starts from: <clone>'s default branch, as
# on origin now (fetched first, that branch alone: a monorepo has thousands;
# a minute at most, never prompting)
# Usage: git_fresh_default <clone>
git_fresh_default() {
  local head
  head=$(git -C "$1" symbolic-ref --quiet --short refs/remotes/origin/HEAD 2>/dev/null) || {
    GIT_TERMINAL_PROMPT=0 timeout 60 git -C "$1" remote set-head origin --auto </dev/null >/dev/null 2>&1
    head=$(git -C "$1" symbolic-ref --quiet --short refs/remotes/origin/HEAD) || return 1
  }
  GIT_TERMINAL_PROMPT=0 timeout 60 git -C "$1" fetch --quiet origin "${head#origin/}" </dev/null || return 1
  git -C "$1" rev-parse --verify --quiet "refs/remotes/$head^{commit}"
}
