#!/bin/bash
# Checks that comment.sh posts one report comment on a pull request and then
# updates it in place, leaving the other comments alone, through a fake gh.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

export PATH="$here/fake-gh:$PATH" FAKE_GH_STATE="$work/comments.json"
export GITHUB_REPOSITORY=owner/repo PULL_REQUEST=7 REPORT="$work/report.md"
echo '[{"id": 1, "body": "Looks good to me"}]' >"$FAKE_GH_STATE"
comment="$here/../../integrations/github-action/comment.sh"

check() {
	if python3 -c "import json, sys; c = json.load(open(sys.argv[1])); sys.exit(0 if $2 else 1)" "$FAKE_GH_STATE"; then
		echo "ok   $1"
	else
		echo "FAIL $1: $(cat "$FAKE_GH_STATE")"
		exit 1
	fi
}

printf '<!-- nebula-budgets -->\nfirst push\n' >"$REPORT"
bash "$comment"
check "the first push adds the report as a comment" \
	'len(c) == 2 and c[1]["body"].endswith("first push\n")'

printf '<!-- nebula-budgets -->\nsecond push\n' >"$REPORT"
bash "$comment"
check "the next push updates that comment instead of adding one" \
	'len(c) == 2 and c[1]["body"].endswith("second push\n") and c[0]["body"] == "Looks good to me"'
