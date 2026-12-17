# shellcheck shell=bash
# Shared by linear-issues and deck (a ticket's details). Source it:
# . "$assets/lib/linear.sh"
#
# Linear, through the MCP portal (see mcp-portal: API keys aren't allowed on
# the workspace): each call a JavaScript function the portal runs, calling
# Linear's MCP tools (codemode.linear_mcp_server_<tool>), its result printed
# as JSON.

# shellcheck source-path=SCRIPTDIR source=settings.sh
. "$(dirname "${BASH_SOURCE[0]}")/settings.sh"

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

# JavaScript defining sessionOf(<ticket id>, <its delegate's name>), for
# linear_js code: the state of the agent's latest session on it, as deck
# tells its own agents', from its comments (Linear tells no more: its
# progress, said as it works, is no comment): "running:<epoch>" since its
# thread opened (Linear's "This thread is for an agent session with …"),
# or someone spoke in it last; "done:<epoch>" when the agent did; null: no
# delegate, no session
# shellcheck disable=SC2016,SC2034 # JavaScript; used by the scripts sourcing us
linear_session_js='
  const sessionOf = async (id, delegate) => {
    if (!delegate) return null;
    const r = p(await codemode.linear_mcp_server_list_comments({issueId: id, limit: 100, orderBy: "createdAt"}));
    const all = (r.comments || r).slice().sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt));
    const root = all.filter(c => !c.parentId && /^This thread is for an agent session with /.test(c.body || "")).pop();
    if (!root) return null;
    const thread = all.filter(c => c.parentId === root.id), last = thread[thread.length - 1] || root;
    const at = Math.floor(Date.parse(last.createdAt) / 1000);
    return ((last.author || {}).name === delegate ? "done:" : "running:") + at;
  };'

# The talk on done tickets acknowledged (e in deck, see linear-issues): a
# line each, <id>, a tab, its latest comment's id; that comment's ticket no
# longer listed for it, till another comes (the latest 200 kept)
# shellcheck disable=SC2034 # used by the scripts sourcing us
linear_acked_file=${XDG_STATE_HOME:-$HOME/.local/state}/linear/issues/acknowledged

# Acknowledge a done ticket's talk, up to its comment given
# Usage: linear_acknowledge <id> <comment id>
linear_acknowledge() {
  [ -n "$1" ] && [ -n "$2" ] || return 1
  mkdir -p "${linear_acked_file%/*}"
  (
    flock 9 || exit 1
    { tail -n 199 "$linear_acked_file" 2>/dev/null; printf '%s\t%s\n' "$1" "$2"; } >"$linear_acked_file.tmp" &&
      mv "$linear_acked_file.tmp" "$linear_acked_file"
  ) 9>>"$linear_acked_file.lock"
}

# Whether a comment is mine, me being get_user's answer for me: by its
# author's id, else name; who I am not known (null): none. Usage, in
# linear_js: its text in the script (see linear_issue), then mineOf(me)(comment)
# shellcheck disable=SC2016,SC2034 # JavaScript; used by the scripts sourcing us
linear_mine_js='
  const mineOf = me => c => {
    const author = (c.author && c.author.id) || c.authorId;
    if (!me) return false;
    if (author) return !!me.id && author === me.id;
    return !!c.author && !!c.author.name && c.author.name === me.name;
  };'

# A ticket, as deck's Ticket tab reads it: its description in full, its
# relations, the pull requests attached to it, its comments (the latest 20,
# oldest first, their authors' usernames: displayName)
# Usage: linear_issue <identifier>
linear_issue() {
  local known out
  known=$(jq -c 'objects' "$linear_users_file" 2>/dev/null) || known='{}'
  # shellcheck disable=SC2016 # JavaScript
  out=$(linear_js "async () => {
    const id = $(jq -cn --arg id "$1" '$id'), known = $known;
    const [issue, comments, me] = await Promise.all([
      codemode.linear_mcp_server_get_issue({id, includeRelations: true}).then(p),
      codemode.linear_mcp_server_list_comments({issueId: id, limit: 20, orderBy: 'createdAt'}).then(p),
      codemode.linear_mcp_server_get_user({query: 'me'}).then(p).catch(() => null)]);
    // Mine (see linear_mine_js): deck lands on what waits on me
    $linear_mine_js
    const mine = mineOf(me);
    // Their authors' usernames (a comment tells their id and name alone):
    // to mention them, of the ticket's team or not (see deck's mentionsFor).
    // Those known (see linear_users_file) not asked again; those asked
    // told back (found), to keep
    const list = (comments.comments || comments).slice().reverse();
    const ids = [...new Set(list.map(c => c.author && c.author.id).filter(Boolean))].filter(id => !(id in known));
    const found = Object.fromEntries((await Promise.all(ids.map(id =>
      codemode.linear_mcp_server_get_user({query: id}).then(p).catch(() => null))))
      .filter(u => u && u.displayName).map(u => [u.id, u.displayName]));
    const names = {...known, ...found};
    return {issue, found, comments: list.map(c => ({...c, mine: mine(c),
      author: c.author && {...c.author, displayName: names[c.author.id] || null}}))};
  }") || { local failed=$?; printf '%s\n' "$out"; return "$failed"; }
  # The usernames found kept (under its lock: tickets fetched at once)
  if [ "$(jq -c '.found // {} | length' <<<"$out" 2>/dev/null)" != 0 ]; then
    mkdir -p "${linear_users_file%/*}"
    (
      flock 9 || exit 0
      jq -c --argjson found "$(jq -c '.found' <<<"$out")" '(objects // {}) + $found' "$linear_users_file" 2>/dev/null \
        >"$linear_users_file.tmp" || jq -cn --argjson found "$(jq -c '.found' <<<"$out")" '$found' >"$linear_users_file.tmp"
      mv "$linear_users_file.tmp" "$linear_users_file"
    ) 9>>"$linear_users_file.lock"
  fi
  jq -c 'del(.found)' <<<"$out" 2>/dev/null || printf '%s\n' "$out"
}

# Linear's usernames (displayName), by user id, as linear_issue found them:
# a JSON object (usernames hardly change: kept, never asked again)
# shellcheck disable=SC2034 # used by the scripts sourcing us
linear_users_file=${XDG_STATE_HOME:-$HOME/.local/state}/linear/users.json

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

# A comment of mine on a ticket (its id) written anew: <body> (markdown);
# prints its id once saved
# Usage: linear_edit_comment <comment id> <body>
linear_edit_comment() {
  # shellcheck disable=SC2016 # JavaScript
  linear_js "async () => {
    const saved = p(await codemode.linear_mcp_server_save_comment({id: $(jq -cn --arg id "$1" '$id'), body: $(jq -cn --arg b "$2" '$b')}));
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
# always (of it or not), then the agents to delegate to (deck's
# linear.agents setting: app users, by name, of no team), one a line:
# their id, their name, yes when it's me (agent: an agent; else -), their
# username (displayName: a mention's, see deck's mention.go; else -), tab
# separated
# Usage: linear_members <team name or id>
linear_members() {
  local agents
  agents=$(deck_setting .linear.agents | jq -Rsc 'split("\n") | map(select(. != ""))')
  # shellcheck disable=SC2016 # JavaScript
  linear_js "async () => {
    const team = $(jq -cn --arg t "$1" '$t'), agentNames = $agents;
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
    // An agent: the app user (its email Linear's apps', @oauthapp.linear.app)
    // by that name, any case (none such: left out)
    const agent = async name => {
      const r = p(await codemode.linear_mcp_server_list_users({query: name, limit: 50}));
      return (r.users || r).find(u => u.name.toLowerCase() === name.toLowerCase() && (u.email || '').endsWith('@oauthapp.linear.app'));
    };
    const [me, all, agents] = await Promise.all([codemode.linear_mcp_server_get_user({query: 'me'}).then(p), users(),
      Promise.all(agentNames.map(agent))]);
    // Me always, of the team or not (a support team's ticket, say)
    if (!all.some(u => u.id === me.id)) all.unshift(me);
    const line = (u, whose) => [u.id, u.name, whose, u.displayName || '-'].join('\\t');
    return [...all.filter(u => u.isActive !== false && !u.isGuest).map(u => line(u, u.id === me.id ? 'yes' : '-')),
      ...agents.filter(u => u && u.isActive !== false && !all.some(m => m.id === u.id)).map(u => line(u, 'agent'))]
      .join('\\n'); // (a string: printed as it is)
  }"
}

# A team's statuses, one a line: their id, their name, their type (triage,
# backlog, unstarted, started, completed, canceled, duplicate), tab
# separated, in Linear's order: by type, then (started ones) in progress,
# on hold, in review, then validation, verification, QA (Linear tells no
# position: told by their names)
# Usage: linear_states <team name or id>
linear_states() {
  # shellcheck disable=SC2016 # JavaScript
  linear_js "async () => {
    const team = $(jq -cn --arg t "$1" '$t');
    const types = ['triage', 'backlog', 'unstarted', 'started', 'completed', 'canceled', 'duplicate'];
    const started = n => /validat|verif|\\bQA\\b/i.test(n) ? 3 : /review/i.test(n) ? 2 : /hold/i.test(n) ? 1 : 0;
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
