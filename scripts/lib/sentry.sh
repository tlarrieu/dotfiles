# shellcheck shell=bash
# Shared by sentry-issues and deck (an issue's latest event). Source it:
# . "$assets/lib/sentry.sh"
#
# The view followed: its page's URL (https://<org>.sentry.io/issues/views/<id>/)
# in ~/.config/sentry/view, private: out of the dotfiles (gitignored). The
# token: $SENTRY_API_KEY, else the one ~/.env exports (the trackers run
# outside my shell).

sentry_config="${XDG_CONFIG_HOME:-$HOME/.config}/sentry/view"

# The view followed: its organization in $sentry_org, its id in
# $sentry_view_id. Without one: complains on stderr, notifies once (until
# fixed, see <state dir>/.misconfigured) and exits 2.
# Usage: sentry_view <script name> <state dir>
sentry_view() {
  local script=$1 dir=$2 url message
  url=$(grep -vE '^\s*(#|$)' "$sentry_config" 2>/dev/null | head -n1)
  if [[ $url =~ ^https://([a-z0-9-]+)\.sentry\.io/issues/views/([0-9]+) ]]; then
    # shellcheck disable=SC2034 # for the scripts sourcing this
    sentry_org=${BASH_REMATCH[1]} sentry_view_id=${BASH_REMATCH[2]}
    rm -f "$dir/.misconfigured"
    return
  fi
  message="$sentry_config is missing"
  [ -f "$sentry_config" ] && message="$sentry_config holds no view's URL"
  message="$message: put the page of the issues view to follow there (https://<org>.sentry.io/issues/views/<id>/)"
  echo "$script: $message" >&2
  if [ ! -f "$dir/.misconfigured" ]; then
    touch "$dir/.misconfigured"
    notify-send --app-name=sentry --urgency=critical "Sentry not followed" "$message"
  fi
  exit 2
}

# GET a path of Sentry's API (after /api/0/), its parameters as curl's -G
# data (-d, --data-urlencode). Fails on an HTTP error. The token goes
# through a file descriptor, out of the process list
# Usage: sentry_api <path> [<curl args>…]
sentry_api() {
  local path=$1
  shift
  [ -n "$SENTRY_API_KEY" ] || SENTRY_API_KEY=$(bash -c '. ~/.env >/dev/null 2>&1; printf %s "$SENTRY_API_KEY"')
  [ -n "$SENTRY_API_KEY" ] || { echo "No Sentry token: export SENTRY_API_KEY (~/.env)" >&2; return 1; }
  curl -sSf --max-time 30 -G -H @<(printf 'Authorization: Bearer %s\n' "$SENTRY_API_KEY") \
    "https://sentry.io/api/0/$path" "$@"
}

# An issue's latest event, as deck's Issue tab reads it: its release and
# environment, its exceptions (the one raised, the issue's, then its causes), each
# with its frames in my code, innermost first
# Usage: sentry_issue_event <issue id>
sentry_issue_event() {
  sentry_view sentry_issue_event "${XDG_STATE_HOME:-$HOME/.local/state}/sentry/issues" || return
  local event # kept first: through a pipe, its failure would be jq's success
  event=$(sentry_api "organizations/$sentry_org/issues/$1/events/latest/") || return
  jq -c '{
    tags: ([.tags[]? | {(.key): .value}] | add // {} | {release, environment}),
    exceptions: ([.entries[]? | select(.type == "exception") | .data.values[]?
      | {type, value,
         frames: ([.stacktrace.frames[]? | select(.inApp)
           | {file: (.filename // .module // .absPath), line: .lineNo, function}] | reverse)}] | reverse)
  }' <<<"$event"
}
