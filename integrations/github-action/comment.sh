#!/bin/bash
# Posts the report on the pull request, or updates the comment of an earlier run, so that a pull request keeps
# one report however many times it is pushed.
set -euo pipefail
existing=$(gh api --paginate "repos/$GITHUB_REPOSITORY/issues/$PULL_REQUEST/comments" \
	--jq '.[] | select(.body | startswith("<!-- nebula-budgets -->")) | .id' | head -n 1)
if [ -n "$existing" ]; then
	gh api -X PATCH "repos/$GITHUB_REPOSITORY/issues/comments/$existing" -F "body=@$REPORT" >/dev/null
else
	gh api -X POST "repos/$GITHUB_REPOSITORY/issues/$PULL_REQUEST/comments" -F "body=@$REPORT" >/dev/null
fi
