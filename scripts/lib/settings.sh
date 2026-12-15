# shellcheck shell=bash
# deck's settings: what ties it and the scripts to a workplace, kept out of
# the dotfiles, in ~/.config/deck/settings.json. Source it:
# . "$assets/lib/settings.sh"
#
#   github.repos             the repositories watched (owner/repo)
#   github.review_teams      my teams, one at least to ask for a review (owner/slug)
#   github.ignored_checks    checks the CI leaves out: no say on merging
#   github.review_workflows  prefixes of the workflows a bot reviews with: no CI
#   github.bots              reviewers that are bots, though GitHub sees users
#   github.muted             those whose words deck ignores (logins, Linear's bot
#                            say): not counted on rows, not shown in the details
#   github.deploy.workflow   the workflow deploying the default branch, and
#   github.deploy.tested     the one testing it (see merge-queue's Deploys)
#   sentry.view              the issues view followed (https://<org>.sentry.io/issues/views/<id>/)
#   sentry.token             the token reaching Sentry's API: the file's mine alone (600)
#   linear.mcp               the MCP portal reaching Linear (see mcp-portal)
#   linear.pinned            projects (or teams) I focus on, by name: first in
#                            deck's projects view, in this order (gp in deck)
#   linear.mine              my areas' labels (Backend, say): a ticket of
#                            another area's (one of linear.others, none of
#                            these) faded, under the others, in the projects view
#   linear.others            the other areas' labels (Frontend, say)
#   linear.glyphs            labels' glyphs, the glyph itself ({"Bug": "󰃤"}):
#                            the projects view's rows show those, not names
#   linear.agents            Linear's agents (app users) to delegate a ticket
#                            to, by name: in deck's assign picker (a)
#   agents.projects          projects in order, [{name, short}]: the short
#                            name shown, when any (see agent-list, deck)
#
# Beside it, agent-setup/<repository>: scripts preparing an agent's worktree
# (see agent-spawn).
#
# Also read by deck itself (source/source.go), mcp-portal, the git hooks
# (config/git/hooks) and awesome (widgets/agents.lua)

deck_settings_file="${XDG_CONFIG_HOME:-$HOME/.config}/deck/settings.json"
# As told (~ for my home): "missing <setting> in $deck_settings_shown"
deck_settings_shown=${deck_settings_file/#$HOME/\~}

# Missing: created, every setting there unset (empty), to fill in; mine
# alone (a token goes there)
if [ ! -f "$deck_settings_file" ]; then
  mkdir -p "$(dirname "$deck_settings_file")"
  (umask 077; jq -n '{
    github: {repos: [], review_teams: [], ignored_checks: [], review_workflows: [], bots: [], muted: [],
             deploy: {workflow: "", tested: ""}},
    sentry: {view: "", token: ""},
    linear: {mcp: "", pinned: [], mine: [], others: [], glyphs: {}, agents: []},
    agents: {projects: []}
  }' >"$deck_settings_file.$$") && mv -n "$deck_settings_file.$$" "$deck_settings_file"
  rm -f "$deck_settings_file.$$"
fi

# As JSON: {} unreadable (jq says why on stderr)
deck_settings=$(jq -c . "$deck_settings_file") || deck_settings='{}'

# A setting's value (a list: its items, one per line), nothing when unset
# Usage: deck_setting <jq path> (.github.bots, say)
deck_setting() {
  jq -r "$1 // empty | if type == \"array\" then .[] else . end" <<<"$deck_settings"
}

# Sets a setting: its value, JSON (the file written over in one go, mine
# alone still)
# Usage: deck_set_setting <jq path> <JSON value> (.linear.pinned '["Billing"]', say)
deck_set_setting() {
  local tmp
  tmp=$(mktemp "$deck_settings_file.XXXXXX") || return
  if jq --argjson v "$2" "$1 = \$v" "$deck_settings_file" >"$tmp"; then
    mv "$tmp" "$deck_settings_file"
  else
    rm -f "$tmp"
    return 1
  fi
}
