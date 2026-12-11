#!/bin/bash
# Fetches the measures of the last build of the base branch, kept as an artifact by this action, and gives their
# path as the "measures" output; without one (the first build, or expired), the report has no comparison.
set -euo pipefail
dir=$RUNNER_TEMP/nebula-action/base
mkdir -p "$dir"
# Without actions read permission the report goes out without the comparison rather than not at all.
if ! id=$(gh api "repos/$GITHUB_REPOSITORY/actions/artifacts?name=$ARTIFACT&per_page=100" \
	--jq '[.artifacts[] | select(.expired | not) | select(.workflow_run.head_branch == env.BASE_REF)][0].id // empty'); then
	echo "::warning::cannot list the artifacts of the repository (actions read permission): no comparison with $BASE_REF"
	exit 0
fi
if [ -z "$id" ]; then
	echo "::notice::no measures of $BASE_REF to compare with yet: they are kept by a run of this action on $BASE_REF"
	exit 0
fi
gh api "repos/$GITHUB_REPOSITORY/actions/artifacts/$id/zip" >"$dir/measures.zip"
unzip -o -q "$dir/measures.zip" -d "$dir"
echo "measures=$dir/measures.json" >>"$GITHUB_OUTPUT"
