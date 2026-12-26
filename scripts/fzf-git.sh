#!/usr/bin/bash

function heading {
  echo -e "· $1 --------------------------------------------------------------------------------------------------------------------\n"
}

SHA=$(echo "$1" | grep -o '[a-f0-9]\{7,12\}' | head -1)

if [ -z "$SHA" ]; then
  echo "Nothing to preview"
  exit
fi

MAIN=$(git main-branch)
git rev-parse -q --verify "$MAIN" > /dev/null || MAIN=origin/$MAIN

# What the commit's branch adds to main, or main itself up to a commit it already has
SHA=$(git rev-parse -q --verify "$SHA^{commit}")
BASE=$(git merge-base "$MAIN" "$SHA")
RANGE=$SHA
[ -n "$BASE" ] && [ "$BASE" != "$SHA" ] && RANGE=$BASE..$SHA

heading 'git lg'

git lg -n 20 "$RANGE"

echo -e "\n\n"
heading "git show"

git sh --color -p --name-only "$SHA"
