# shellcheck shell=bash
# Shared by sentry-issues and deck (an issue's latest event, whom to assign
# it to, its updates). Source it:
# . "$assets/lib/sentry.sh"
#
# The view followed: its page's URL (https://<org>.sentry.io/issues/views/<id>/),
# deck's sentry.view setting (see settings.sh). The token: its sentry.token.

# shellcheck source-path=SCRIPTDIR source=settings.sh
. "$(dirname "${BASH_SOURCE[0]}")/settings.sh"

# The view followed: its organization in $sentry_org, its id in
# $sentry_view_id. Without one: complains on stderr, notifies once (until
# fixed, see <state dir>/.misconfigured) and exits 2.
# Usage: sentry_view <script name> <state dir>
sentry_view() {
  local script=$1 dir=$2 url message
  url=$(deck_setting .sentry.view)
  if [[ $url =~ ^https://([a-z0-9-]+)\.sentry\.io/issues/views/([0-9]+) ]]; then
    # shellcheck disable=SC2034 # for the scripts sourcing this
    sentry_org=${BASH_REMATCH[1]} sentry_view_id=${BASH_REMATCH[2]}
    rm -f "$dir/.misconfigured"
    return
  fi
  message="missing view in $deck_settings_shown"
  [ -n "$url" ] && message="invalid view in $deck_settings_shown (https://<org>.sentry.io/issues/views/<id>/)"
  echo "$script: $message" >&2
  if [ ! -s "$dir/.misconfigured" ]; then
    echo "$script: $message" >"$dir/.misconfigured" # its reason, for --cached and deck (an empty one: not read)
    notify-send --app-name=sentry --urgency=critical "Sentry not followed" "$message"
  fi
  exit 2
}

# Sentry's API, for the organization followed: its region's (us, de), where
# its data lives: sentry.io's own forwards there, and fails on its own at
# times (503s from its proxy, the region answering). Found once (the region
# knowing it), kept in <state>/sentry/region.<org>; neither answering
# (offline, say), sentry.io's, found again next time
# Usage: sentry_base <token>
sentry_base() {
  local cache="${XDG_STATE_HOME:-$HOME/.local/state}/sentry/region.$sentry_org" host
  if [ -s "$cache" ]; then
    cat "$cache"
    return
  fi
  for host in us.sentry.io de.sentry.io; do
    if curl -sf --max-time 10 -o /dev/null -H @<(printf 'Authorization: Bearer %s\n' "$1") \
      "https://$host/api/0/organizations/$sentry_org/"; then
      mkdir -p "$(dirname "$cache")"
      echo "https://$host" | tee "$cache"
      return
    fi
  done
  echo https://sentry.io
}

# A request to a path of Sentry's API (after /api/0/), curl's arguments
# after it. Fails on an HTTP error. The token goes through a file
# descriptor, out of the process list. $sentry_api_base set: that API's
# (https://sentry.io: users/me, which a region's lacks), not the region's
# Usage: sentry_curl <path> [<curl args>…]
sentry_curl() {
  local path=$1 token base
  shift
  token=$(deck_setting .sentry.token)
  [ -n "$token" ] || { echo "missing token in $deck_settings_shown" >&2; return 1; }
  base=${sentry_api_base:-$(sentry_base "$token")}
  curl -sSf --max-time 30 -H @<(printf 'Authorization: Bearer %s\n' "$token") "$@" "$base/api/0/$path"
}

# GET a path of Sentry's API, its parameters as curl's -G data (-d,
# --data-urlencode)
# Usage: sentry_api <path> [<curl args>…]
sentry_api() {
  local path=$1
  shift
  sentry_curl "$path" -G "$@"
}

# An issue, as deck's Issue tab heads it, one not listed (a link to it,
# peeked at: see deck's peek.go): its short id, title, level, substatus,
# priority, exception (metadata), culprit, counts, first seen, assignee
# (me: "me"), project, permalink, unhandled
# Usage: sentry_issue <issue id>
sentry_issue() {
  sentry_view sentry_issue "${XDG_STATE_HOME:-$HOME/.local/state}/sentry/issues" || return
  local issue me # kept first: through a pipe, its failure would be jq's success
  issue=$(sentry_api "organizations/$sentry_org/issues/$1/") || return
  me=$(cat "${XDG_STATE_HOME:-$HOME/.local/state}/sentry/issues/.me" 2>/dev/null)
  jq -c --arg me "$me" '{id, shortId, title, level, substatus, priority, culprit, permalink,
    count: (.count | tonumber? // 0), userCount, firstSeen, isUnhandled, project: .project.slug,
    type: (.metadata.type // .title), value: .metadata.value, filename: .metadata.filename,
    function: .metadata.function,
    assignee: (if .assignedTo == null then null elif .assignedTo.type == "user" and .assignedTo.id == $me then "me"
               elif .assignedTo.type == "team" then "#\(.assignedTo.name)" else .assignedTo.name end)}' <<<"$issue"
}

# An issue's latest event, as deck's Issue tab reads it: its release and
# environment, its exceptions (the one raised, the issue's, then its causes), each
# with its frames in my code, innermost first (each with its code around
# its line, as Sentry keeps it: context)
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
           | {file: (.filename // .module // .absPath), line: .lineNo, function,
              context: [.context[]? | {line: .[0], code: .[1]}]}] | reverse)}] | reverse)
  }' <<<"$event"
}

# Every page of a list from Sentry's API (as sentry_api, a hundred a page,
# its Link header telling the next one), as one JSON array
# Usage: sentry_api_all <path> [<curl args>…]
sentry_api_all() {
  local path=$1 cursor='' headers pages n
  shift
  headers=$(mktemp) pages=$(mktemp)
  for n in $(seq 1 20); do
    sentry_api "$path" -d per_page=100 ${cursor:+-d "cursor=$cursor"} -D "$headers" "$@" >"$pages.$n" ||
      { rm -f "$headers" "$pages" "$pages".*; return 1; }
    cursor=$(tr -d '\r' <"$headers" | grep -i '^link:' |
      grep -o 'rel="next"; results="true"; cursor="[^"]*"' | sed 's/.*cursor="//; s/"$//')
    [ -n "$cursor" ] || break
  done
  jq -cs 'add // []' "$pages".*
  rm -f "$headers" "$pages" "$pages".*
}

# Whom an issue can be assigned to, one a line: their id (user:<id>, team:<id>,
# as Sentry takes them), their name (a user's, out of their email when it's
# all Sentry has: Jane Doe; a team's: #<slug>), yes when it's me (else -),
# tab separated. Me first, my teams' members, then my teams. Their members
# take a token with member:read (sentry.token, see settings.sh); without:
# the organization's users, all of them
# Usage: sentry_assignees
sentry_assignees() {
  sentry_view sentry_assignees "${XDG_STATE_HOME:-$HOME/.local/state}/sentry/issues" || return
  local me users teams slug # (files: too long for jq's arguments)
  me=$(mktemp) users=$(mktemp) teams=$(mktemp)
  # shellcheck disable=SC2064 # the files now
  trap "rm -f $me $users $teams $teams.mine $users.*" RETURN
  # (each read whole first: through a pipe, a failure would be jq's success)
  sentry_api_base=https://sentry.io sentry_api users/me/ >"$me" && sentry_api_all "organizations/$sentry_org/teams/" >"$teams" || return
  jq -c '[.[] | select(.isMember)] | unique_by(.id)' "$teams" >"$teams.mine" && mv "$teams.mine" "$teams" || return
  for slug in $(jq -r '.[].slug' "$teams"); do
    sentry_api_all "teams/$sentry_org/$slug/members/" >"$users.$slug" 2>/dev/null || {
      rm -f "$users".*
      break
    }
  done
  if compgen -G "$users.*" >/dev/null; then
    jq -cs 'add // []' "$users".* >"$users"
  else # (no member:read: everyone)
    sentry_api_all "organizations/$sentry_org/users/" >"$users" || return
  fi
  jq -rn --slurpfile me "$me" --slurpfile users "$users" --slurpfile teams "$teams" '
    $me[0] as $me | $users[0] as $users | $teams[0] as $teams
    | def named: if test("@") | not then .
      else split("@")[0] | split(".") | map(select(. != "") | (.[:1] | ascii_upcase) + .[1:]) | join(" ") end;
    ([$users[] | .user // . | select(.id != null and .id != $me.id)] | unique_by(.id)) as $all
    | (([$me] + $all)[]
       | ["user:\(.id)", (.name // .email // .username | named), (if .id == $me.id then "yes" else "-" end)]),
      ($teams[] | ["team:\(.id)", "#\(.slug)", "-"])
    | @tsv'
}

# Updates an issue: its fields, as Sentry's API takes them (assignedTo:
# user:<id>, team:<id>, "" no one, as sentry_assignees names them; status:
# resolved, resolvedInNextRelease, ignored, with substatus
# archived_until_escalating, archived_forever, or
# archived_until_condition_met and statusDetails {ignoreCount: <events>})
# Usage: sentry_update <issue id> <JSON fields>
sentry_update() {
  sentry_view sentry_update "${XDG_STATE_HOME:-$HOME/.local/state}/sentry/issues" || return
  sentry_curl "organizations/$sentry_org/issues/$1/" -X PUT -H 'Content-Type: application/json' --data "$2" >/dev/null
}
