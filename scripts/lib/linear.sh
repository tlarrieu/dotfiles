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
