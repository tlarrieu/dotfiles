# shellcheck shell=bash
# Shared by the GitHub trackers (review-queue, merge-queue) and deck (the
# merge queue, a pull request's details). Source it:
# . "$assets/lib/github.sh"
#
# Tracker outputs are records (see records.sh): readers go by field name, so
# the tracker printing them is the only place their order lives.

# shellcheck source-path=SCRIPTDIR source=records.sh
. "$(dirname "${BASH_SOURCE[0]}")/records.sh"

# shellcheck source-path=SCRIPTDIR source=settings.sh
. "$(dirname "${BASH_SOURCE[0]}")/settings.sh"

# The repositories to watch, as a search qualifier ("(repo:owner/name OR
# …)": GitHub's advanced search, see github_search_prs, ANDs them else), in
# $repos. Without any: complains on stderr, notifies once (until fixed, see
# <state dir>/.misconfigured) and exits 2.
# Usage: github_repos <script name> <app name> <notification title> <state dir>
github_repos() {
  local script=$1 app=$2 title=$3 dir=$4 message
  repos=$(deck_setting .github.repos | sed 's/^/repo:/' | paste -sd '\v' | sed 's/\v/ OR /g')
  [ -z "$repos" ] || repos="($repos)"
  if [ -n "$repos" ]; then
    rm -f "$dir/.misconfigured"
    return
  fi
  message="missing repos in $deck_settings_shown"
  echo "$script: $message" >&2
  if [ ! -s "$dir/.misconfigured" ]; then
    echo "$script: $message" >"$dir/.misconfigured" # its reason, for --cached and deck (an empty one: not read)
    notify-send --app-name="$app" --urgency=critical "$title" "$message"
  fi
  exit 2
}

# The clone of <owner/repo>: the one in ~/dev or ~/git whose origin it is
# (any remote URL form: git@github.com:owner/repo(.git),
# https://github.com/owner/repo(.git)). Prints its path, or fails.
# Usage: github_clone <owner/repo>
github_clone() {
  local dir origin
  for dir in ~/dev/*/ ~/git/*/; do
    origin=$(git -C "$dir" remote get-url origin 2>/dev/null) || continue
    origin=${origin%.git} origin=${origin%/}
    if [[ ${origin,,} == *[:/]"${1,,}" ]]; then
      echo "${dir%/}"
      return 0
    fi
  done
  return 1
}

# Where a pull request's merge ref is kept, fetched (see github_prefetch_pr):
# where codediff's CodeDiff pr keeps it too, neovim's :Review reading it (see
# config/nvim/lua/review/), opening at once when it's at the head GitHub has
github_pr_refs=refs/codediff/pull-requests/origin

# The Sentry issues a pull request names in its body (a string, on stdin):
# by their page URL (short id or id), or as Sentry's "Fixes <short id>"
# (fixes, fixed, resolves…), unique. Shared by sentry-issues, which links
# them through a search, and merge-queue, which tells them of mine (the
# search lagging behind one just opened, deck links them from there too).
# A ticket's "Fixes ABC-12" is caught too: matched against Sentry's issues,
# it links none
# shellcheck disable=SC2016,SC2034 # jq; used by the trackers sourcing this
github_sentry_ids_jq='
  def sentry_ids:
    [scan("sentry\\.io/(?:organizations/[^/]+/)?issues/([A-Za-z0-9-]+)"),
     scan("(?i)\\b(?:fix(?:es|ed)?|resolve[sd]?)\\s+([A-Z][A-Z0-9_]*-[0-9A-Z]+)") | .[0]] | unique;
'

# Pull request <owner/repo>#<number>'s merge ref fetched, in the background,
# into <dir> (where it's checked out; empty: its clone, see github_clone):
# reviewing it then needs nothing fetched. Fetching it again, unchanged since,
# downloads nothing. Fails when it has none (conflicts, say)
# Usage: github_prefetch_pr <dir> <owner/repo> <number>
github_prefetch_pr() {
  local dir=$1
  [[ -n $dir && -d $dir ]] || dir=$(github_clone "$2") || return 1
  GIT_TERMINAL_PROMPT=0 timeout 120 git -C "$dir" fetch --quiet --no-tags --no-write-fetch-head origin \
    "+refs/pull/$3/merge:$github_pr_refs/$3/merge" </dev/null
}

# The pull requests' refs (see github_pr_refs) of every clone (in ~/dev,
# ~/git) deleted, but for those given (<owner/repo>#<number>, the ones I'm
# asked to review): so prefetching doesn't pile them up, their objects left
# to git's own gc (gc --auto, run by the fetches: unreachable, pruned once
# gc.pruneExpire old). Prints the refs deleted
# Usage: github_prune_pr_refs [<owner/repo>#<number>...]
github_prune_pr_refs() {
  local -A keep=()
  local key dir origin repo ref number refs deletes
  for key; do keep[${key,,}]=1; done
  for dir in ~/dev/*/ ~/git/*/; do
    refs=$(git -C "$dir" for-each-ref --format='%(refname)' "$github_pr_refs/" 2>/dev/null) || continue
    [[ -n $refs ]] || continue
    origin=$(git -C "$dir" remote get-url origin 2>/dev/null) || continue
    origin=${origin%.git} origin=${origin%/}
    [[ $origin == *github.com[:/]*/* ]] || continue
    repo=${origin#*github.com[:/]}
    deletes=''
    while read -r ref; do
      number=${ref#"$github_pr_refs/"} number=${number%%/*}
      [[ -n ${keep[${repo,,}#$number]} ]] && continue
      deletes+="delete $ref"$'\n'
      echo "$ref"
    done <<<"$refs"
    [[ -z $deletes ]] || git -C "$dir" update-ref --stdin <<<"${deletes%$'\n'}"
  done
}

# One refresh at a time, so that timer runs and clicked ones don't notify
# twice. One already running? It may have asked GitHub before what we were
# called for (a push, say): queue behind it, to run next. Another one queued
# already? It starts after we were called, so it is ours too: wait for it,
# then print the cache it wrote and exit (bursts of refreshes, pushes and
# polls coalesce into one more run). Waits are bounded (gh calls time out): a
# stalled GitHub can't pile runs up, and a clicked refresh still reports what
# GitHub said. Past that, print the (stale) cache and exit 1, as when GitHub
# can't be reached. Holds fd 9 (see github_notify).
# Usage: github_lock <state dir> <cache>
github_lock() {
  exec 9>"$1/.lock"
  flock -n 9 && return
  exec 8>"$1/.next"
  if flock -n 8; then
    # Next: once running, the next one to come queues behind us
    flock -w 90 9 || { cat "$2"; exit 1; }
    flock -u 8
    exec 8>&-
    return
  fi
  # The queued one takes the lock once it starts, then holds it until done
  if ! { flock -w 90 8 && flock -u 8 && flock -w 90 9; }; then cat "$2"; exit 1; fi
  cat "$2"
  exit 0
}

# How the tracker's refresh ends, for --cached to replay it (see
# github_cached): failing (exit 1, its cache stale): <state dir>/.stale,
# why it did, a line (see github_why: deck shows it after its provider's
# name); else none. Its calls' complaints: in <state dir>/.error, emptied
# as it starts (see github_gh). Call it once holding the lock (a lock given
# up on is no refresh); a tracker trapping EXIT itself calls github_tracked
# there. provider: whose complaints they are (github, sentry, linear)
# Usage: github_track <state dir> [<provider>]
github_track() {
  github_track_dir=$1 github_provider=${2:-github} github_stale_why=
  : >"$1/.error"
  trap 'github_tracked $?' EXIT
}
github_tracked() {
  if [ "$1" = 1 ]; then
    github_why >"$github_track_dir/.stale"
  else
    rm -f "$github_track_dir/.stale"
  fi
}

# Why the refresh failed, said: github_stale's, else what its calls
# complained of (in .error) told as what it means, what to do (but to
# wait: "retrying", the poll trying again on its own), else its first
# line, its file to see
github_why() {
  local file="$github_track_dir/.error" text shown reset
  shown=${file/#$HOME/\~}
  if [ -n "$github_stale_why" ]; then
    echo "$github_stale_why"
    return
  fi
  text=$(grep -v '^[[:space:]]*$' "$file" 2>/dev/null | sed 's/^mcp-portal: //; s/^Error: //')
  case $text in
    *"timed out"*) echo "timed out · retrying" ;;
    *"Dynamic worker concurrency limit"*) echo "portal busy (too many calls at once) · retrying" ;;
    *"rate limit"* | *"returned error: 429"*)
      if [ "$github_provider" = github ] &&
        reset=$(timeout 10 gh api rate_limit --jq '[.resources.core, .resources.graphql] | map(select(.remaining == 0).reset) | max // empty' 2>/dev/null) &&
        [ -n "$reset" ]; then
        echo "rate limited until $(date -d "@$reset" +%H:%M)"
      else
        echo "rate limited · retrying"
      fi
      ;;
    *"gh auth login"* | *"HTTP 401"* | *"Bad credentials"*) echo "signed out · run gh auth login" ;;
    *"returned error: 401"* | *"returned error: 403"*) echo "token rejected · renew sentry.token in $deck_settings_shown" ;;
    *"missing token in"*) grep -o 'missing token in .*' <<<"$text" | head -1 ;;
    *"error connecting to"* | *"dial tcp"* | *"no such host"* | *"Could not resolve host"* | *"Failed to connect"* | \
      *"name resolution"* | *"Network is unreachable"* | *"could not reach the portal"*) echo "offline · retrying" ;;
    "") echo "failed without saying why" ;;
    *) echo "$(head -1 <<<"$text" | cut -c1-120) · see $shown" ;;
  esac
}

# The refresh failing, why (github_why says it, over what .error tells)
# Usage: github_stale <why>
github_stale() { github_stale_why=$1; }

# A refresh's answer not as expected (a jq failing on it): said, its file
# to see (jq's complaint in it)
# Usage: github_unexpected
github_unexpected() {
  github_stale "unexpected answer to $(basename "$0") · see ${github_track_dir/#$HOME/\~}/.error"
}

# gh, given <seconds> at most, for a call a refresh fails without: its
# complaint kept (see github_track; none tracked: dropped), a timeout said
# Usage: github_gh <seconds> <gh args>…
github_gh() {
  local limit=$1 errors=/dev/null status
  shift
  [ -z "$github_track_dir" ] || errors="$github_track_dir/.error"
  timeout "$limit" gh "$@" 2>>"$errors"
  status=$?
  [ "$status" != 124 ] || echo "gh: timed out" >>"$errors"
  return "$status"
}

# --cached: the cache, ending as the last refresh did: 2, not configured or
# signed out (why on stderr: the reason .misconfigured holds, printed
# instead), 1 stale (see github_track), else 0
# Usage: github_cached <state dir> <cache>
github_cached() {
  if [ -s "$1/.misconfigured" ]; then
    cat "$1/.misconfigured" >&2
    exit 2
  fi
  cat "$2"
  [ ! -f "$1/.stale" ] || exit 1
  exit 0
}

# A notification which, clicked, opens <url>. Given one of my pull requests
# needing a fix, a second action: Fix with an agent (see agent-pr: back
# to the agent already on it, else one fixing it). Waiting for that click
# happens detached, so that we don't hold our caller's output open (nor our
# lock)
# Usage: github_notify <app name> <urgency> <title> <body> <url> [<owner/repo> <number>]
github_notify() {
  local fix=()
  [ -n "$7" ] && fix=(--action=fix="Fix with an agent")
  # shellcheck disable=SC2016 # $1..$8 belong to the inner sh
  setsid -f sh -c 'app=$1 urgency=$2 title=$3 body=$4 url=$5 repo=$6 number=$7 assets=$8; shift 8
    case "$(notify-send --app-name="$app" --urgency="$urgency" --action=default=Open "$@" --wait "$title" "$body")" in
      default) exec browser-kiosk "$url" ;;
      fix) exec "$assets/agent-pr" fix "$repo" "$number" ;;
    esac' sh "$1" "$2" "$3" "$4" "$5" "${6:--}" "${7:--}" "$(dirname "${BASH_SOURCE[0]}")/.." "${fix[@]}" >/dev/null 2>&1 9>&-
}

# A pull request's CI, from its last commit's checks: FAILURE when one fails,
# else PENDING when one runs (or is expected), else SUCCESS (no check too).
# Of each workflow, only its latest run counts, as on GitHub's pull request
# page: a newer one (marking it ready for review, say) cancels and replaces
# it, its cancelled checks are no failure. Commit statuses, and checks from
# other apps, all count. A check with a conclusion is done, whatever its
# status: GitHub sometimes leaves a finished one in progress, conclusion and
# completion time set (its rollup goes by the conclusion too)
# Some checks are left out (github_ignored_checks): the required reviewers
# one, failing until approvals come in, which the review state tells already;
# and the optional ones, whose failure doesn't block merging. So are the
# review workflows' (github_review_workflows, prefixes of their names): a bot
# reviewing the pull request is no CI, bot_reviewing tells it instead (the
# ignored ones left out there too: a review workflow's own risk check, say).
# Reads the checks themselves, 100 from each end of the list (counting them
# by state per workflow run instead costs GitHub more: it then refuses a
# search for more than a few pull requests). Past 200, those in the middle
# are missed.
# github_ci_query: the GraphQL selection to put in a PullRequest's fields
# github_ci_jq: jq definitions reading it from such a PullRequest: ci, and
# bot_reviewing (true while a review workflow's check runs), bot_review_failed
# (true when one failed, none running)
# These four are deck's settings (see settings.sh; unset: none):
# github.ignored_checks, github.review_workflows, github.bots, github.muted
# Each as a JSON array of strings, read at once (one jq, not one each: every
# script sourcing us pays for it): github_ignored_checks, github_review_workflows,
# github_bot_users (reviewers that are bots, though GitHub sees users;
# GitHub Apps, Bot to GitHub, are bots anyway: no one to wait a review from)
# and github_muted_users (those whose words are ignored, see github_heard_jq)
{ read -r github_ignored_checks; read -r github_review_workflows; read -r github_bot_users; read -r github_muted_users; } < <(
  jq -c 'def list: if . == null then [] elif type == "array" then map(tostring) else [tostring] end;
         (.github.ignored_checks | list), (.github.review_workflows | list), (.github.bots | list),
         (.github.muted | list)' <<<"$deck_settings")
github_ignored_checks=${github_ignored_checks:-[]} github_review_workflows=${github_review_workflows:-[]}
github_bot_users=${github_bot_users:-[]} github_muted_users=${github_muted_users:-[]}
# github_mine: the search qualifier of my pull requests: mine, or a bot's
# (an agent's, as github_bot_users tells) assigned to me
# shellcheck disable=SC2034 # used by the scripts sourcing us
github_mine=$(jq -r 'if length == 0 then "author:@me"
  else "(author:@me OR (assignee:@me (" + (map("author:" + .) | join(" OR ")) + ")))" end' <<<"$github_bot_users")

# The comments I acknowledged (see github_acknowledge): still shown, no
# longer counted as open. A line each: <owner/repo>#<number>, a tab, its
# GraphQL id. github_acked_ids: those ids, as a JSON array
github_acked_file=${XDG_STATE_HOME:-$HOME/.local/state}/github/acknowledged
github_acked_ids=$(jq -Rsc 'split("\n") | map(split("\t")[1] // empty)' "$github_acked_file" 2>/dev/null)
github_acked_ids=${github_acked_ids:-[]}
github_ci_checks='nodes {
            ... on CheckRun { id name status conclusion checkSuite { workflowRun { createdAt workflow { databaseId name } } } }
            ... on StatusContext { id state }
          }'
# github_ci_rollup: the same, in a Commit's fields (a merge queue entry's
# merge group commit, say: ci reads it from {commits: {nodes: [{commit: …}]}})
# shellcheck disable=SC2034 # for the scripts sourcing this
github_ci_rollup="statusCheckRollup {
          head: contexts(first: 100) { $github_ci_checks }
          tail: contexts(last: 100) { $github_ci_checks }
        }"
# shellcheck disable=SC2034 # for the scripts sourcing this
github_ci_query="commits(last: 1) { nodes { commit { $github_ci_rollup } } }"
# jq: an array as a record's line (see records.sh), its fields tab
# separated. Not @tsv, which escapes backslashes (and readers don't undo
# that: a title's backslash showed doubled); tabs and line breaks within a
# field (titles) become spaces, nulls empty fields, as there
# shellcheck disable=SC2034 # for the scripts sourcing this
github_tsv_jq='
  def tsv: map(if . == null then "" else tostring | gsub("[\t\n\r]"; " ") end) | join("\t");
'
# shellcheck disable=SC2016,SC2034 # jq variables; for the scripts sourcing this
github_ci_jq='
  def latest_checks:
    '"$github_review_workflows"' as $reviewing
    | .commits.nodes[0].commit.statusCheckRollup as $rollup
    | ([$rollup.head.nodes[]?, $rollup.tail.nodes[]?] | unique_by(.id)) as $all
    | [$all[] | select(.status != null) | if .conclusion != null then .status = "COMPLETED" else . end] as $checks
    | ($checks | map(.checkSuite.workflowRun | select(.)) | group_by(.workflow.databaseId)
       | map({key: (.[0].workflow.databaseId | tostring), value: (map(.createdAt) | max)})
       | from_entries) as $newest
    | {checks: [$checks[]
               | .checkSuite.workflowRun as $run
               | select($run == null or $run.createdAt == $newest[$run.workflow.databaseId | tostring])
               | . + {review: ($run != null and ($run.workflow.name as $name
                                                 | any($reviewing[]; . as $prefix | $name | startswith($prefix))))}],
       statuses: [$all[] | select(.state != null)]};
  def failing_conclusions: ["FAILURE", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE"];
  def ignored_check:
    .name | IN('"$github_ignored_checks"'[]);
  def bot_reviewing:
    any(latest_checks.checks[] | select(ignored_check | not); .review and .status != "COMPLETED");
  def bot_review_failed:
    failing_conclusions as $failing
    | [latest_checks.checks[] | select(ignored_check | not)] as $checks
    | (any($checks[]; .review and .status != "COMPLETED") | not)
      and any($checks[]; .review and .status == "COMPLETED" and (.conclusion | IN($failing[])));
  def ci_counts:
    failing_conclusions as $failing
    | '"$github_ignored_checks"' as $ignored
    | latest_checks as $latest
    | [$latest.checks[] | select((.review | not) and (.name | IN($ignored[]) | not))] as $counted
    | $latest.statuses as $statuses
    | {failed: (([$counted[] | select(.status == "COMPLETED" and (.conclusion | IN($failing[])))] | length)
                + ([$statuses[] | select(.state | IN("FAILURE", "ERROR"))] | length)),
       pending: (([$counted[] | select(.status != "COMPLETED")] | length)
                 + ([$statuses[] | select(.state | IN("PENDING", "EXPECTED"))] | length))};
  def ci:
    ci_counts | if .failed > 0 then "FAILURE" elif .pending > 0 then "PENDING" else "SUCCESS" end;
  # ci_running: yes while checks still run (a FAILURE one: not all of them
  # done yet), else no
  def ci_running:
    if ci_counts.pending > 0 then "yes" else "no" end;
'

# github_heard_jq: jq definitions. heard: whether a review or a comment
# (its author, body, isMinimized) is worth telling, on a row as in the
# details (see github_pr_details): kept, not hidden on GitHub. kept: not by
# one muted (github.muted), not a bot's "No issues found" (the details'
# hidden ones: kept, folded, see github_pr_details). hidden: why GitHub
# hides it (its minimizedReason, lowercase), else null
# shellcheck disable=SC2034,SC2016 # for the scripts sourcing this
github_heard_jq='
  def kept:
    (.author.login // "") as $who
    | ($who | IN('"$github_muted_users"'[]) | not)
      and (($who | IN('"$github_bot_users"'[])) and (.body // "" | test("^\\W*No issues found"; "i")) | not);
  def heard: kept and (.isMinimized | not);
  def hidden: if .isMinimized then (.minimizedReason // "hidden" | ascii_downcase | gsub("_"; "-")) else null end;
'

# Open comments: a pull request's comments on no line, the bodies of its
# reviews (their top-level comment, as a bot leaves for findings it can't
# anchor) and those of its conversation (a bot's nudge, say), out of the last
# 50 of each. They have no resolved state, hiding one is how it gets
# settled: those counted aren't hidden, nor empty, nor mine, nor a dismissed
# review (nor a pending one, which only its author sees), nor a bot's saying
# it found nothing, nor by one muted (see github_heard_jq), nor one I
# acknowledged (see github_acknowledge)
# github_comments_query: the GraphQL selection to put in a PullRequest's fields
# github_comments_jq: jq definitions reading it from such a PullRequest:
# open_comment_nodes (reviews and comments, oldest first), open_comments (how
# many there are); said_comment_nodes, the same with those acknowledged
# shellcheck disable=SC2034 # for the scripts sourcing this
github_comments_query='reviews(last: 50) { nodes { id author { __typename login } state body isMinimized viewerDidAuthor createdAt } }
conversation: comments(last: 50) { nodes { id author { __typename login } body isMinimized viewerDidAuthor createdAt } }'
# shellcheck disable=SC2034,SC2016 # for the scripts sourcing this
github_comments_jq="$github_heard_jq"'
  def said_comment_nodes:
    [(.reviews.nodes[] | select(.state | IN("DISMISSED", "PENDING") | not)), (.conversation.nodes // [])[]
       | select((.body | test("\\S")) and heard and (.viewerDidAuthor | not))]
    | sort_by(.createdAt);
  def open_comment_nodes: [said_comment_nodes[] | select(.id | IN('"$github_acked_ids"'[]) | not)];
  def open_comments: open_comment_nodes | length;
'

# A pull request's review threads, for the rows' counts: github_threads_query,
# the GraphQL selection to put in a PullRequest's fields; github_threads_jq's
# unresolved_thread_nodes, those unresolved (out of the first 100) but my
# drafts' (started in my pending review: only I see them, until I submit
# it); unresolved_threads, how many of them count: not those whose latest
# comment I acknowledged (see github_acknowledge: a reply, counted again); and
# drafts, how many comments my pending review holds (threads it starts,
# replies to others'), 0 without one. Each thread's author: its first
# comment's (see review-queue's bot_unaddressed)
# shellcheck disable=SC2034 # for the scripts sourcing this
github_threads_query='reviewThreads(first: 100) { nodes { isResolved comments(first: 1) { nodes { state author { login } } }
  latest: comments(last: 1) { nodes { id } } } }
drafts: reviews(states: PENDING, first: 1) { nodes { comments { totalCount } } }'
# shellcheck disable=SC2034,SC2016 # for the scripts sourcing this
github_threads_jq='
  def unresolved_thread_nodes: [.reviewThreads.nodes[] | select((.isResolved | not) and .comments.nodes[0].state != "PENDING")];
  def unresolved_threads: [unresolved_thread_nodes[] | select(.latest.nodes[0].id // "" | IN('"$github_acked_ids"'[]) | not)] | length;
  def drafts: [.drafts.nodes[].comments.totalCount] | add // 0;
'

# A pull request's stack (GitHub's stacked pull requests): github_stack_query,
# the GraphQL selection to put in a PullRequest's fields; github_stack_jq's
# stack, reading it from such a PullRequest: <position>/<size> (1: on the
# base branch, as GitHub shows it), - when in none
# shellcheck disable=SC2034 # for the scripts sourcing this
github_stack_query='stackEntry { position stack { size } }'
# shellcheck disable=SC2034,SC2016 # for the scripts sourcing this
github_stack_jq='
  def stack: if .stackEntry then "\(.stackEntry.position)/\(.stackEntry.stack.size)" else "-" end;
'

# Searches pull requests (<query>: as in GitHub's search box), fetching
# <selection> (a PullRequest's fields) for them, github_search_batch at a
# time: in one search, a heavy selection (the CI's checks) runs into GitHub's
# resource limits past 15 pull requests or so. The first batch comes with the
# search itself (the usual handful: one call); past it, the others are found
# by id, then fetched by batch. GitHub's advanced search: OR, AND and
# parentheses hold (the classic one ignores them). Prints what one search would have,
# {data: {viewer: {login}, search: {nodes}}}, in the search's order (the
# first 100). Fails when GitHub does (or can't be reached).
# Usage: github_search_prs <query> <selection>
github_search_batch=10
github_search_prs() {
  local first found answer i batch
  local -a ids answers=()
  # shellcheck disable=SC2016 # GraphQL variables
  first=$(github_gh 60 api graphql -f q="$1" -f query='query($q: String!) {
    viewer { login }
    search(type: ISSUE_ADVANCED, first: '"$github_search_batch"', query: $q) {
      issueCount
      nodes { ... on PullRequest { id '"$2"' } }
    }
  }' 2>/dev/null) || return 1
  if [ "$(jq '.data.search.issueCount' <<<"$first")" -gt "$github_search_batch" ]; then
    # shellcheck disable=SC2016 # GraphQL variables
    found=$(github_gh 60 api graphql -f q="$1" -f query='query($q: String!) {
      search(type: ISSUE_ADVANCED, first: 100, query: $q) { nodes { ... on PullRequest { id } } }
    }' 2>/dev/null) || return 1
    mapfile -t ids < <(jq -r --argjson skip "$github_search_batch" '.data.search.nodes[$skip:][].id // empty' <<<"$found")
    for ((i = 0; i < ${#ids[@]}; i += github_search_batch)); do
      batch=$(printf '"%s", ' "${ids[@]:i:github_search_batch}")
      answer=$(github_gh 60 api graphql -f query="query { nodes(ids: [${batch%, }]) { ... on PullRequest { id $2 } } }" 2>/dev/null) || return 1
      answers+=("$answer")
    done
  fi
  # Each once, should the search have changed in between
  printf '%s\n' "$first" "${answers[@]}" | jq -sc '
    {data: {viewer: .[0].data.viewer,
            search: {nodes: ([.[0].data.search.nodes[], (.[1:][].data.nodes[])]
                             | reduce .[] as $n ([]; if any(.[]; .id == $n.id) then . else . + [$n] end))}}}'
}

# Adds a pull request to the merge queue (GitHub's "Merge when ready": it
# waits there for its checks), printing where it stands, or removes it
# Usage: toggle_queue <owner/repo> <number> <out (add it) or in (remove it)>
# shellcheck disable=SC2016 # GraphQL variables
toggle_queue() {
  local id
  id=$(timeout 30 gh pr view "$2" -R "$1" --json id --jq .id) || return 1
  if [ "$3" = in ]; then
    timeout 30 gh api graphql -f id="$id" --jq 'empty' -f query='
      mutation($id: ID!) { dequeuePullRequest(input: {id: $id}) { clientMutationId } }'
  else
    timeout 30 gh api graphql -f id="$id" -f query='
      mutation($id: ID!) { enqueuePullRequest(input: {pullRequestId: $id}) { mergeQueueEntry { position state } } }' \
      --jq '.data.enqueuePullRequest.mergeQueueEntry | "In the merge queue, position \(.position) (\(.state | ascii_downcase | gsub("_"; " ")))"'
  fi
}

# The open comments of a pull request (see github_comments_jq), oldest
# first, a line each: a JSON object, {author, bot, state (a review's: its
# state; a comment's: null), body, at}, for deck to draw as the Discussion
# tab does. Nothing when GitHub can't tell
# Usage: comment_excerpts <owner/repo> <number>
# shellcheck disable=SC2016 # GraphQL and jq variables
comment_excerpts() {
  timeout 30 gh api graphql -f owner="${1%%/*}" -f name="${1#*/}" -F number="$2" -f query='
    query($owner: String!, $name: String!, $number: Int!) {
      repository(owner: $owner, name: $name) { pullRequest(number: $number) { '"$github_comments_query"' } }
    }' 2>/dev/null | jq -r "$github_comments_jq"'
    .data.repository.pullRequest | open_comment_nodes[]
    | {author: ((.author.login // "ghost") | sub("\\[bot\\]$"; "")), bot: (.author.__typename == "Bot"),
       state: (.state // null), body, at: .createdAt} | tojson' 2>/dev/null
  return 0
}

# Acknowledge a pull request's open comments (see github_comments_jq) and
# unresolved threads (see github_threads_jq: by their latest comment, a reply
# counting the thread again): kept in github_acked_file, they're still shown
# (in deck, marked), no longer counted. None open, but some acknowledged:
# those forgotten, open again. Prints acknowledged <comments> <threads>,
# unacknowledged <n>, or nothing (none to tell)
# Usage: github_acknowledge <owner/repo> <number>
# shellcheck disable=SC2016 # GraphQL and jq variables
github_acknowledge() {
  local pr="$1#$2" answer ids threads all kept tmp
  # (gh's failure, not jq's success on nothing: else every one forgotten)
  answer=$(timeout 30 gh api graphql -f owner="${1%%/*}" -f name="${1#*/}" -F number="$2" -f query='
    query($owner: String!, $name: String!, $number: Int!) {
      repository(owner: $owner, name: $name) { pullRequest(number: $number) { '"$github_comments_query $github_threads_query"' } }
    }') || return
  jq -e '.data.repository.pullRequest' <<<"$answer" >/dev/null || return # (an error, no pull request)
  ids=$(jq -r "$github_comments_jq"'.data.repository.pullRequest | open_comment_nodes[].id' <<<"$answer") || return
  threads=$(jq -r "$github_threads_jq"'.data.repository.pullRequest | unresolved_thread_nodes[] | .latest.nodes[0].id // empty
    | select(IN('"$github_acked_ids"'[]) | not)' <<<"$answer") || return
  mkdir -p "${github_acked_file%/*}"
  # Under its lock: deck rewrites it too (forgetting those no longer listed)
  (
    flock 9 || exit 1
    all=$(printf '%s\n' "$ids" "$threads" | sed '/^$/d')
    if [ -n "$all" ]; then
      sed "s|^|$pr\t|" <<<"$all" >>"$github_acked_file"
      echo "acknowledged $(sed '/^$/d' <<<"$ids" | wc -l) $(sed '/^$/d' <<<"$threads" | wc -l)"
      exit 0
    fi
    kept=$(grep -c -F "$pr"$'\t' "$github_acked_file" 2>/dev/null) || kept=0
    [ "$kept" -gt 0 ] || exit 0
    tmp=$(mktemp "$github_acked_file.XXXXXX") || exit 1
    grep -v -F "$pr"$'\t' "$github_acked_file" >"$tmp"
    mv "$tmp" "$github_acked_file"
    echo "unacknowledged $kept"
  ) 9>>"$github_acked_file.lock"
}

# What to check before queueing one of my pull requests, one per line
# (nothing: go ahead). Running checks are fine: the queue waits for them
# Usage: queue_concerns <CI> <review> <state> <unresolved threads> <open comments> <owner/repo> <number> <teams>
queue_concerns() {
  [ "$1" = FAILURE ] && echo "Its CI fails"
  case $2 in
    CONFLICT) echo "It conflicts with its base branch" ;;
    DRAFT) echo "It's a draft" ;;
    CHANGES_REQUESTED) echo "Changes were requested" ;;
    BOT_REVIEWING) echo "A bot is still reviewing it" ;;
    BOT_REVIEW_FAILED) echo "A bot's review failed" ;;
    REVIEW_REQUIRED) echo "It isn't approved yet" ;;
    NO_REVIEWER) echo "Only bots review it" ;;
  esac
  [ "$8" = no ] && echo "None of my teams was asked to review it"
  [ "$3" = UNKNOWN ] && echo "GitHub can't tell whether it's mergeable"
  [ "${4:-0}" -gt 0 ] 2>/dev/null && echo "$4 review thread$([ "$4" -gt 1 ] && echo s) unresolved"
  if [ "${5:-0}" -gt 0 ] 2>/dev/null; then
    # The comments themselves (deck draws each in a card), else how many
    local excerpts
    excerpts=$(comment_excerpts "$6" "$7")
    if [ -n "$excerpts" ]; then
      echo "$excerpts"
    else
      echo "$5 comment$([ "$5" -gt 1 ] && echo s) not hidden"
    fi
  fi
  return 0
}

# A comment of mine on a pull request (its node id: on its conversation,
# in a review thread, a review's summary) written anew: <body> (markdown)
# Usage: github_edit_comment <comment id> <body>
# shellcheck disable=SC2016 # GraphQL variables
github_edit_comment() {
  local kind mutation
  kind=$(timeout 30 gh api graphql -f id="$1" -f query='
    query($id: ID!) { node(id: $id) { __typename } }' --jq '.data.node.__typename') || return
  case "$kind" in
    IssueComment) mutation='updateIssueComment(input: {id: $id, body: $body}) { clientMutationId }' ;;
    PullRequestReviewComment) mutation='updatePullRequestReviewComment(input: {pullRequestReviewCommentId: $id, body: $body}) { clientMutationId }' ;;
    PullRequestReview) mutation='updatePullRequestReview(input: {pullRequestReviewId: $id, body: $body}) { clientMutationId }' ;;
    *)
      echo "Not a comment I can edit (${kind:-not found})"
      return 1
      ;;
  esac
  timeout 30 gh api graphql -f id="$1" -f body="$2" -f query='
    mutation($id: ID!, $body: String!) { '"$mutation"' }' >/dev/null
}

# A GitHub Actions job's log (its steps' output, each line after a
# timestamp), for deck to tell why it failed
# Usage: github_job_log <owner/repo> <job id>
# Comments on a pull request: <body> (markdown), as a reply in its review
# thread <thread> (its node id) when given, else on its conversation
# Usage: github_comment <owner/repo> <number> <body> [<thread id>]
# shellcheck disable=SC2016 # GraphQL variables
github_comment() {
  if [ -n "${4:-}" ]; then
    timeout 30 gh api graphql -f thread="$4" -f body="$3" -f query='
      mutation($thread: ID!, $body: String!) {
        addPullRequestReviewThreadReply(input: {pullRequestReviewThreadId: $thread, body: $body}) { comment { id } }
      }' --jq '.data.addPullRequestReviewThreadReply.comment.id'
  else
    timeout 30 gh pr comment "$2" -R "$1" --body-file - <<<"$3"
  fi
}

github_job_log() { timeout 30 gh api "repos/$1/actions/jobs/$2/logs"; }

# My pending review on pull request <owner/repo>#<number> (only I see it, until
# I submit it), as JSON: {pr, head, review, commit, count, drafts}. pr: its
# node id, head: its head commit; review, commit: my pending review's node id
# and the commit it's on (null: none started); count: the comments it holds
# (threads it starts, replies to others', 0 without one); drafts: the threads
# I started in it
# ({id, body, path, line, start, side, file}: id and body its comment's, start
# null on a single line, side LEFT on the old code, RIGHT on the new; file:
# on the whole file, line null then)
# Usage: github_pending_review <owner/repo> <number>
# shellcheck disable=SC2016 # GraphQL variables
github_pending_review() {
  timeout 30 gh api graphql -F owner="${1%/*}" -F name="${1#*/}" -F number="$2" -f query='
    query($owner: String!, $name: String!, $number: Int!) {
      viewer { login }
      repository(owner: $owner, name: $name) { pullRequest(number: $number) {
        id headRefOid
        reviews(states: PENDING, first: 10) { nodes { id author { login } commit { oid } comments { totalCount } } }
        reviewThreads(first: 100) { nodes { path line startLine diffSide subjectType
          comments(first: 1) { nodes { id body state pullRequestReview { id } } } } }
      } }
    }' --jq '.data.viewer.login as $me | .data.repository.pullRequest
      | ([.reviews.nodes[] | select(.author.login == $me)] | first) as $mine
      | {pr: .id, head: .headRefOid, review: $mine.id, commit: $mine.commit.oid, count: ($mine.comments.totalCount // 0),
         drafts: [.reviewThreads.nodes[] | select((.subjectType == "FILE" or .line != null)
             and .comments.nodes[0].state == "PENDING" and .comments.nodes[0].pullRequestReview.id == $mine.id)
           | {id: .comments.nodes[0].id, body: .comments.nodes[0].body, path, line, start: .startLine, side: .diffSide,
              file: (.subjectType == "FILE")}]}'
}

# A comment on pull request <owner/repo>#<number>'s code, in my pending
# review (started on <commit> when there's none yet), not posted until I
# submit it: on <path>'s lines <start> to <line> (<start> empty: <line>
# alone), on its old code (<side> LEFT) or its new (RIGHT); <line> empty, on
# the whole file (<side>, <start> unused). Refused when
# <commit>, the diff it was written on, isn't the head of the pull request
# (pushed since) or of my pending review (one started on an older one):
# its lines may be others. Prints the new comment's id
# Usage: github_draft_comment <owner/repo> <number> <commit> <path> <side> <start> <line> <body>
# shellcheck disable=SC2016 # GraphQL variables
github_draft_comment() {
  local state pr head review commit created='' thread failed=''
  state=$(github_pending_review "$1" "$2") || return
  { read -r pr; read -r head; read -r review; read -r commit; } < <(jq -r '.pr, .head, .review // "", .commit // ""' <<<"$state")
  if [ "$head" != "$3" ]; then
    echo "Pushed to since (now on ${head:0:7}, the diff is of ${3:0:7}): reopen it to comment"
    return 1
  fi
  if [ -n "$review" ] && [ "$commit" != "$3" ]; then
    echo "My pending review is on an older commit (${commit:0:7}): submit it, or discard it, first"
    return 1
  fi
  if [ -z "$review" ]; then
    review=$(timeout 30 gh api graphql -f pr="$pr" -f commit="$3" -f query='
      mutation($pr: ID!, $commit: GitObjectID!) {
        addPullRequestReview(input: {pullRequestId: $pr, commitOID: $commit}) { pullRequestReview { id } }
      }' --jq '.data.addPullRequestReview.pullRequestReview.id') || return
    created=$review
  fi
  # GitHub answers no thread, no error, for lines out of the diff. A thread
  # failing, the review started for it is discarded
  local -a where
  if [ -z "$7" ]; then
    where=(-f subject=FILE -F line=null -F side=null -F start=null -F start_side=null)
  elif [ -n "$6" ]; then
    where=(-f subject=LINE -F line="$7" -f side="$5" -F start="$6" -f start_side="$5")
  else
    where=(-f subject=LINE -F line="$7" -f side="$5" -F start=null -F start_side=null)
  fi
  thread=$(timeout 30 gh api graphql -f review="$review" -f path="$4" "${where[@]}" -f body="$8" -f query='
      mutation($review: ID!, $path: String!, $subject: PullRequestReviewThreadSubjectType!, $line: Int, $side: DiffSide,
               $start: Int, $start_side: DiffSide, $body: String!) {
        addPullRequestReviewThread(input: {pullRequestReviewId: $review, path: $path, body: $body, subjectType: $subject,
          line: $line, side: $side, startLine: $start, startSide: $start_side}) {
          thread { comments(first: 1) { nodes { id } } } }
      }' --jq '.data.addPullRequestReviewThread.thread.comments.nodes[0].id // empty' 2>&1) || failed=$thread
  if [ -n "$failed" ] || [ -z "$thread" ]; then
    [ -n "$created" ] && timeout 30 gh api graphql -f review="$created" -f query='
      mutation($review: ID!) { deletePullRequestReview(input: {pullRequestReviewId: $review}) { clientMutationId } }' >/dev/null
    echo "${failed:+${failed#gh: }}${failed:-GitHub took no comment there: lines in the diff alone, or near its changes}"
    return 1
  fi
  echo "$thread"
}

# A comment of my pending review (its node id, see github_pending_review)
# written anew: <body>; <body> empty, deleted. Refused once it's no longer a
# draft (the review submitted since)
# Usage: github_edit_draft <comment id> <body>
# shellcheck disable=SC2016 # GraphQL variables
github_edit_draft() {
  local state
  state=$(timeout 30 gh api graphql -f id="$1" -f query='
    query($id: ID!) { node(id: $id) { ... on PullRequestReviewComment { state } } }' --jq '.data.node.state') || return
  if [ "$state" != PENDING ]; then
    echo "No longer a draft (my review submitted since): left as it is"
    return 1
  fi
  if [ -z "$2" ]; then
    timeout 30 gh api graphql -f id="$1" -f query='
      mutation($id: ID!) { deletePullRequestReviewComment(input: {id: $id}) { clientMutationId } }' >/dev/null
  else
    timeout 30 gh api graphql -f id="$1" -f body="$2" -f query='
      mutation($id: ID!, $body: String!) {
        updatePullRequestReviewComment(input: {pullRequestReviewCommentId: $id, body: $body}) { pullRequestReviewComment { id } }
      }' >/dev/null
  fi
}

# My review of pull request <owner/repo>#<number> submitted: <event>
# (APPROVE, REQUEST_CHANGES or COMMENT), <body> its summary (empty: none,
# GitHub refusing a review left with nothing in it). My pending review's
# drafts go with it; none pending, a review of its own, on the head. Prints
# its page
# Usage: github_submit_review <owner/repo> <number> <event> <body>
# shellcheck disable=SC2016 # GraphQL variables
github_submit_review() {
  local state pr review out
  state=$(github_pending_review "$1" "$2") || return
  { read -r pr; read -r review; } < <(jq -r '.pr, .review // ""' <<<"$state")
  if [ -n "$review" ]; then
    out=$(timeout 30 gh api graphql -f review="$review" -f event="$3" -f body="$4" -f query='
      mutation($review: ID!, $event: PullRequestReviewEvent!, $body: String) {
        submitPullRequestReview(input: {pullRequestReviewId: $review, event: $event, body: $body}) {
          pullRequestReview { url } }
      }' --jq '.data.submitPullRequestReview.pullRequestReview.url' 2>&1)
  else
    out=$(timeout 30 gh api graphql -f pr="$pr" -f event="$3" -f body="$4" -f query='
      mutation($pr: ID!, $event: PullRequestReviewEvent!, $body: String) {
        addPullRequestReview(input: {pullRequestId: $pr, event: $event, body: $body}) { pullRequestReview { url } }
      }' --jq '.data.addPullRequestReview.pullRequestReview.url' 2>&1)
  fi
  local status=$?
  if [ "$status" -ne 0 ] || [ -z "$out" ]; then
    echo "${out#gh: }"
    return 1
  fi
  echo "$out"
}

# My pending review of pull request <owner/repo>#<number> discarded, its
# drafts all with it
# Usage: github_discard_review <owner/repo> <number>
# shellcheck disable=SC2016 # GraphQL variables
github_discard_review() {
  local state review
  state=$(github_pending_review "$1" "$2") || return
  review=$(jq -r '.review // ""' <<<"$state")
  if [ -z "$review" ]; then
    echo "no pending review of mine there"
    return 1
  fi
  timeout 30 gh api graphql -f review="$review" -f query='
    mutation($review: ID!) { deletePullRequestReview(input: {pullRequestReviewId: $review}) { clientMutationId } }' >/dev/null
}

# Pull request <owner/repo>#<number>'s diff, as GitHub has it (unified, no
# color): deck's Diff tab
# Usage: github_pr_diff <owner/repo> <number>
github_pr_diff() { timeout 30 gh pr diff "$2" -R "$1" --color never; }

# The work in <dir>: its branch against its base (where it forked off the
# default branch, origin's: its commits not there, pushed or not) and what's
# uncommitted, as one unified diff (untracked files aside): deck's Diff tab,
# for local work no pull request holds. No default branch known: what's
# uncommitted alone
# Usage: work_diff <dir>
work_diff() {
  local base
  base=$(git -C "$1" merge-base HEAD origin/HEAD 2>/dev/null) || base=HEAD
  git -C "$1" --no-optional-locks diff --no-color --no-ext-diff "$base"
}

# The work in <dir> not on origin yet: its commits no remote branch has
# (from the first of them on), what's uncommitted, files untracked (as
# added), as one unified diff: deck's Pending tab. Its first line tells
# whether its branch was pushed ever ("# base pushed": an upstream, or
# origin's branch of its name; else "# base unpushed": all of its work)
# Usage: work_pending <dir>
work_pending() {
  local dir=$1 kind=unpushed base first branch
  branch=$(git -C "$dir" symbolic-ref -q --short HEAD)
  if git -C "$dir" rev-parse -q --verify '@{upstream}' >/dev/null 2>&1 ||
    { [ -n "$branch" ] && git -C "$dir" rev-parse -q --verify "refs/remotes/origin/$branch" >/dev/null; }; then
    kind=pushed
  fi
  base=HEAD
  first=$(git -C "$dir" rev-list --reverse HEAD --not --remotes | head -n 1)
  if [ -n "$first" ]; then
    base=$(git -C "$dir" rev-parse -q --verify "$first^") || base=$(git -C "$dir" hash-object -t tree /dev/null)
  fi
  echo "# base $kind"
  git -C "$dir" --no-optional-locks diff --no-color --no-ext-diff "$base" || return
  git -C "$dir" ls-files --others --exclude-standard -z | while IFS= read -r -d '' f; do
    git -C "$dir" --no-optional-locks diff --no-color --no-ext-diff --no-index -- /dev/null "$f"
  done
  return 0
}

# A pull request, as deck heads it, one not listed (a link to it, peeked
# at: see deck's peek.go): its title, author, state, draft or not, size
# Usage: github_pr_head <owner/repo> <number>
github_pr_head() {
  timeout 30 gh pr view "$2" -R "$1" --json title,author,state,isDraft,additions,deletions,url
}

# The answers about team memberships github_pr_details asked, a day each
# shellcheck disable=SC2034 # used by github_pr_details
github_memberships_dir=${XDG_STATE_HOME:-$HOME/.local/state}/github/memberships

# A pull request's details, for deck's tabs, as JSON: {checks, threads,
# reviews…}. Checks as github_ci_jq counts them (each workflow's latest run;
# StatusContexts too), each with its state (SUCCESS, FAILURE, PENDING or
# SKIPPED; CANCELLED, shown as such, counted failing in the CI as GitHub
# does), whether the CI leaves it out (ignored: see github_ignored_checks;
# a review workflow's), when it ran and its page. Review threads with their
# first comment and how many replies (100 at most), mine in my pending
# review marked (draft: only I see them, until I submit it). Given its merge group's commit (in the merge
# queue), queue_checks too: that commit's, the same way
# Usage: github_pr_details <owner/repo> <number> [<merge group commit>]
github_pr_details() {
  local checks='nodes {
            ... on CheckRun { id name status conclusion startedAt completedAt detailsUrl
                              checkSuite { workflowRun { createdAt workflow { databaseId name } } } }
            ... on StatusContext { id context state createdAt targetUrl }
          }'
  local rollup='statusCheckRollup {
          head: contexts(first: 100) { '"$checks"' }
          tail: contexts(last: 100) { '"$checks"' }
        }'
  local queue='' args=()
  if [ -n "$3" ]; then
    # shellcheck disable=SC2016 # a GraphQL variable
    queue='queue: object(oid: $commit) { ... on Commit { '"$rollup"' } }'
    args=(-f commit="$3")
  fi
  local out query members checks_file
  # Its checks (the slowest part to answer) asked aside, at the same time
  # as the rest; both answers merged
  checks_file=$(mktemp) || return
  # shellcheck disable=SC2016 # GraphQL variables
  timeout 30 gh api graphql -F owner="${1%/*}" -F name="${1#*/}" -F number="$2" "${args[@]}" -f query='
    query($owner: String!, $name: String!, $number: Int!'"${3:+, \$commit: GitObjectID!}"') {
      repository(owner: $owner, name: $name) { '"$queue"' pullRequest(number: $number) {
        commits(last: 1) { nodes { commit { '"$rollup"' } } } } }
    }' >"$checks_file" &
  local checks_pid=$!
  # shellcheck disable=SC2016 # GraphQL variables
  out=$(timeout 30 gh api graphql -F owner="${1%/*}" -F name="${1#*/}" -F number="$2" -f query='
    query($owner: String!, $name: String!, $number: Int!) {
      repository(owner: $owner, name: $name) { pullRequest(number: $number) {
        reviewThreads(first: 100) { nodes { id isResolved isOutdated path line originalLine startLine originalStartLine diffSide
          comments(first: 50) { totalCount nodes { id author { __typename login } viewerDidAuthor body isMinimized createdAt url diffHunk state
            pullRequestReview { id } } } } }
        allReviews: reviews(first: 100) { nodes { id author { __typename login } viewerDidAuthor state body isMinimized minimizedReason submittedAt url } }
        comments(first: 100) { nodes { id author { __typename login } viewerDidAuthor body isMinimized minimizedReason createdAt url } }
        headRefOid body
        reviewRequests(first: 50) { nodes { asCodeOwner
          requestedReviewer { __typename ... on User { login } ... on Bot { login } ... on Team { slug name } } } }
        baseRef { rules(first: 50) { nodes { type parameters {
          ... on PullRequestParameters { requiredApprovingReviewCount dismissStaleReviewsOnPush requireCodeOwnerReview } } } } }
        latestOpinionatedReviews(first: 50) { nodes { state commit { oid } } }
        latestReviews(first: 50) { nodes { state author { __typename login } commit { oid }
          onBehalfOf(first: 10) { nodes { slug name } } } }
        requested: timelineItems(last: 100, itemTypes: [REVIEW_REQUESTED_EVENT]) { nodes {
          ... on ReviewRequestedEvent { createdAt
            requestedReviewer { ... on User { login } ... on Bot { login } ... on Team { slug } } } } }
      } }
    }') || { wait "$checks_pid"; rm -f "$checks_file"; return 1; }
  if ! wait "$checks_pid"; then
    rm -f "$checks_file"
    return 1
  fi
  out=$(jq -c -s '.[0] * .[1]' <(printf '%s' "$out") "$checks_file" | jq -c "$github_ci_jq$github_heard_jq"'
    '"$github_ignored_checks"' as $ignored
    | failing_conclusions as $failing
    # A pull request (or as one: a commit under commits) its checks, as deck shows them
    | def shown_checks:
        latest_checks as $latest
        | [$latest.checks[] | {
            name, url: .detailsUrl, started: .startedAt, completed: .completedAt,
            ignored: (.review or (.name | IN($ignored[]))),
            state: (if .status != "COMPLETED" then "PENDING"
                    elif .conclusion == "CANCELLED" then "CANCELLED"
                    elif .conclusion | IN($failing[]) then "FAILURE"
                    elif .conclusion == "SUCCESS" then "SUCCESS" else "SKIPPED" end)}]
          + [$latest.statuses[] | {
            name: .context, url: .targetUrl, started: .createdAt, completed: null, ignored: false,
            state: (if .state | IN("FAILURE", "ERROR") then "FAILURE"
                    elif .state | IN("PENDING", "EXPECTED") then "PENDING" else "SUCCESS" end)}];
      # The code a thread is on: the last lines of its diff (n at most, its
      # header left out), the numbers of the first of them in the old file
      # and the new
      def hunk($n):
        (. // "" | split("\n")) as $l
        | ([$l[0] // "" | capture("^@@ -(?<o>[0-9]+)(,[0-9]+)? \\+(?<n>[0-9]+)")] | first) as $h
        | (if $h then $l[1:] else $l end) as $b
        | ([($b | length) - $n, 0] | max) as $k
        | def count($sign): [$b[:$k][] | select((startswith($sign) or startswith("\\")) | not)] | length;
          {hunk: $b[$k:],
           hunk_old: (if $h then ($h.o | tonumber) + count("+") else 0 end),
           hunk_new: (if $h then ($h.n | tonumber) + count("-") else 0 end)};
      .data.repository.queue as $queue
    | .data.repository.pullRequest
    | {checks: shown_checks, description: .body,
       queue_checks: (if $queue then {commits: {nodes: [{commit: $queue}]}} | shown_checks else [] end),
       # The discussion (see the Discussion tab in deck, view.go): threads,
       # with the code they are on (their hunk, its last lines) and every
       # comment; the reviews they come in; the comments on the pull request
       # (as rows count them, see github_heard_jq: those muted left out; the
       # hidden reviews and comments kept, why in hidden, hidden threads not;
       # those acknowledged, see github_acknowledge: acked, a thread by its
       # latest comment); mine: written by me
       # (deck lands on what waits on me, see tabOrder)
       threads: [.reviewThreads.nodes[] | select(.comments.nodes[0] | heard) | .comments.nodes[0] as $first | {
          id, path, line: (.line // .originalLine), resolved: .isResolved, outdated: .isOutdated,
          start: (if .line then .startLine else .originalStartLine end), side: .diffSide,
          author: $first.author.login, body: $first.body, at: $first.createdAt, url: $first.url, comment_id: $first.id,
          review: $first.pullRequestReview.id,
          draft: ($first.state == "PENDING"), mine: $first.viewerDidAuthor,
          acked: ((.comments.nodes | last | .id) // "" | IN('"$github_acked_ids"'[])),
          replies: (.comments.totalCount - 1 - ([.comments.nodes[1:][] | select(heard | not)] | length)),
          comments: [.comments.nodes[1:][] | select(heard) | {id, author: .author.login, bot: (.author.__typename == "Bot"), body, at: .createdAt,
            draft: (.state == "PENDING"), mine: .viewerDidAuthor}]} + ($first.diffHunk | hunk(40))],
       discussion_reviews: [.allReviews.nodes[] | select(.state != "PENDING" and kept) | {id, author: .author.login,
          bot: (.author.__typename == "Bot"), state, body, at: .submittedAt, url, mine: .viewerDidAuthor, acked: (.id | IN('"$github_acked_ids"'[])),
          hidden: hidden}],
       conversation: [.comments.nodes[] | select(kept) | {id, author: .author.login, bot: (.author.__typename == "Bot"), body,
          at: .createdAt, url, acked: (.id | IN('"$github_acked_ids"'[])), mine: .viewerDidAuthor, hidden: hidden}],
       # Its reviewers (see reviewers in deck, details.go): those asked, when
       # last; when each team was (those asked no more too: reviewed); the
       # reviews, on its head commit or an older one
       team_requests: [.requested.nodes[] | select(.requestedReviewer.slug != null)
         | {slug: .requestedReviewer.slug, at: .createdAt}],
       requests: ((reduce .requested.nodes[] as $e ({};
           .[$e.requestedReviewer.slug // $e.requestedReviewer.login // ""] = $e.createdAt)) as $asked
         | [.reviewRequests.nodes[] | .requestedReviewer as $r | select($r.__typename != null) | {
             team: $r.slug, name: ($r.name // $r.login), login: $r.login, bot: ($r.__typename == "Bot"),
             code_owner: .asCodeOwner, at: $asked[$r.slug // $r.login]}]),
       reviews: (.headRefOid as $head | [.latestReviews.nodes[] | select(.author != null and (.author.login | IN('"$github_muted_users"'[]) | not)) | {
         login: .author.login, bot: (.author.__typename == "Bot"), state,
         stale: (.commit.oid != $head), teams: [.onBehalfOf.nodes[] | {slug, name}]}])}
     # The approvals its base branch requires (its strictest rule), and
     # those given (those on an older commit too, unless pushes dismiss them);
     # code owner reviews required too (a rule says so): the teams still asked as
     # such, each an approval missing, as the merge box of GitHub counts them
     + (.headRefOid as $head | [.baseRef.rules.nodes[]? | select(.type == "PULL_REQUEST") | .parameters] as $rules
         | {approvals_required: ([$rules[].requiredApprovingReviewCount] | max // 0),
            owners_missing: (if any($rules[]; .requireCodeOwnerReview) then [.reviewRequests.nodes[] | select(.asCodeOwner)] | length else 0 end),
            approvals: (any($rules[]; .dismissStaleReviewsOnPush) as $dismiss
              | [.latestOpinionatedReviews.nodes[] | select(.state == "APPROVED" and (($dismiss | not) or .commit.oid == $head))]
              | length)})')
  local failed=$?
  rm -f "$checks_file"
  [ "$failed" = 0 ] || return "$failed"
  # Whether each person asked is a member of the teams asked up to 15
  # seconds before them (a team's auto-assignment, as GitHub's sidebar shows
  # it, see reviewers in deck): asked of GitHub at once, any to ask
  query=$(jq -r '[.team_requests as $teams | .requests[] | select(.login != null and .at != null)
      | .login as $login | (.at | fromdateiso8601) as $at
      | $teams[] | select(($at - (.at | fromdateiso8601)) as $d | $d >= 0 and $d <= 15) | {login: $login, slug}]
    | unique | to_entries
    | if length == 0 then empty else
        map("p\(.key): team(slug: \(.value.slug | @json)) { slug members(query: \(.value.login | @json), first: 10) { nodes { login } } }")
        | "query($org: String!) { organization(login: $org) { " + join(" ") + " } }" end' <<<"$out")
  if [ -z "$query" ]; then
    jq -c '. + {memberships: {}}' <<<"$out"
    return
  fi
  # Teams change little: each answer kept a day (by what was asked), not
  # asked again meanwhile
  local kept
  kept="$github_memberships_dir/$(printf '%s' "${1%/*} $query" | md5sum | cut -c1-32).json"
  if [ -n "$(find "$kept" -mmin -1440 2>/dev/null)" ] && members=$(jq -c 'objects' "$kept" 2>/dev/null) && [ -n "$members" ]; then
    jq -c --argjson m "$members" '. + {memberships: $m}' <<<"$out"
    return
  fi
  # shellcheck disable=SC2016 # jq variables
  if members=$(timeout 30 gh api graphql -F org="${1%/*}" -f query="$query" --jq '
    reduce (.data.organization[] | select(. != null) | .slug as $slug | .members.nodes[].login | {login: ., slug: $slug}) as $m
      ({}; .[$m.login] += [$m.slug])'); then
    mkdir -p "$github_memberships_dir" && printf '%s\n' "$members" >"$kept.$$" && mv "$kept.$$" "$kept"
    find "$github_memberships_dir" -name '*.json' -mmin +1440 -delete 2>/dev/null
  else
    members='{}' # (unknown: none nested)
  fi
  jq -c --argjson m "$members" '. + {memberships: $m}' <<<"$out"
}

# Who can review in organization <org>, for deck's ga on a pull request:
# its teams, then its people, each line their kind (team, user), their id (a
# team's slug, a login), their name (else the id), whose (mine: a team of
# mine, me, teammate: a member of a team of mine, but company-wide ones,
# over 50 members; -: none of those), bot when it's one (deck's github.bots
# setting; else -), tab separated. All of them asked 100
# at a time: some 20 seconds for a thousand people (deck keeps it, see
# listsFresh). mine: my teams and teammates alone (and me), at once
# Usage: github_people <org> [mine]
github_people() {
  local me login teams all mine
  me=$(timeout 30 gh api user --jq '{login, name}') || return
  login=$(jq -r .login <<<"$me")
  # shellcheck disable=SC2016 # GraphQL variables
  mine=$(timeout 30 gh api graphql -F org="$1" -F me="$login" -f query='
    query($org: String!, $me: String!) { organization(login: $org) {
      teams(first: 100, userLogins: [$me]) { nodes { slug name members(first: 51) { totalCount nodes { login name } } } } } }' \
    --jq '.data.organization.teams.nodes') || return
  if [ "$2" = mine ]; then
    teams=$(jq -c '[.[] | {slug, name}]' <<<"$mine")
    all=$(jq -c --argjson me "$me" '[$me] + [.[] | select(.members.totalCount <= 50) | .members.nodes[]]' <<<"$mine")
  else
    # Each read whole first: through a pipe, gh's failure would be jq's
    # success on nothing ([], kept a day)
    # shellcheck disable=SC2016 # GraphQL variables
    teams=$(timeout 60 gh api graphql --paginate -F org="$1" -f query='
      query($org: String!, $endCursor: String) { organization(login: $org) {
        teams(first: 100, after: $endCursor) { nodes { slug name } pageInfo { hasNextPage endCursor } } } }' \
      --jq '.data.organization.teams.nodes[]') || return
    teams=$(jq -s . <<<"$teams") || return
    # shellcheck disable=SC2016 # GraphQL variables
    all=$(timeout 120 gh api graphql --paginate -F org="$1" -f query='
      query($org: String!, $endCursor: String) { organization(login: $org) {
        membersWithRole(first: 100, after: $endCursor) { nodes { login name } pageInfo { hasNextPage endCursor } } } }' \
      --jq '.data.organization.membersWithRole.nodes[]') || return
    all=$(jq -s . <<<"$all") || return
  fi
  jq -rn --arg me "$login" --argjson mine "$mine" --argjson teams "$teams" --argjson all "$all" --argjson bots "$github_bot_users" '
    ([$mine[].slug]) as $myTeams
    | ([$mine[] | select(.members.totalCount <= 50) | .members.nodes[].login] | unique) as $mates
    | def named(id): if (.name // "") == "" then id else .name end;
    ([$teams[] | {kind: "team", id: .slug, name: named(.slug), whose: (if IN(.slug; $myTeams[]) then "mine" else "-" end)}]
     | sort_by(.whose != "mine")[]),
    ([$all[] | {kind: "user", id: .login, name: named(.login),
       whose: (if .login == $me then "me" elif IN(.login; $mates[]) then "teammate" else "-" end)}]
     | unique_by(.id) | sort_by({me: 0, teammate: 1}[.whose] // 2)[])
    | [.kind, .id, .name, .whose, (if .kind == "user" and IN(.id; $bots[]) then "bot" else "-" end)] | @tsv'
}

# Pull request <owner/repo>#<number>'s review requests (those not reviewed
# yet), one a line: user:<login>, team:<slug>
# Usage: github_review_requests <owner/repo> <number>
github_review_requests() {
  timeout 30 gh api "repos/$1/pulls/$2/requested_reviewers" --jq '(.users[] | "user:" + .login), (.teams[] | "team:" + .slug)'
}

# Pull request <owner/repo>#<number>'s review requests changed: those added,
# those removed (user:<login>, team:<slug>, comma separated, "": none)
# Usage: github_request_reviews <owner/repo> <number> <added> <removed>
github_request_reviews() {
  local method list id
  local -a args
  for method in POST DELETE; do
    list=$3
    [ "$method" = DELETE ] && list=$4
    [ -n "$list" ] || continue
    args=()
    for id in ${list//,/ }; do
      case $id in
      user:*) args+=(-f "reviewers[]=${id#user:}") ;;
      team:*) args+=(-f "team_reviewers[]=${id#team:}") ;;
      esac
    done
    timeout 30 gh api -X "$method" "repos/$1/pulls/$2/requested_reviewers" "${args[@]}" >/dev/null || return
  done
}

# Pull request <owner/repo>#<number> marked ready for review, or (undo) back
# to a draft
# Usage: github_ready <owner/repo> <number> [undo]
github_ready() {
  local -a undo=()
  [ "$3" = undo ] && undo=(--undo)
  timeout 30 gh pr ready "$2" -R "$1" "${undo[@]}" >/dev/null
}
