#!/bin/bash
# Profiles the URLs and the scenario, writes the Markdown report, and tells whether every budget held. Status 1
# of nebula is an exceeded budget; any other failure (the application or the agent unreachable) stops the step.
set -uo pipefail
report=$RUNNER_TEMP/nebula-action/report.md
measures=$RUNNER_TEMP/nebula-action/measures.json
rm -f "$measures"
{
	echo "<!-- nebula-budgets -->"
	echo "## Performance budgets"
	echo
} >"$report"

args=(--markdown "$report" --save "$measures" -n "$RUNS")
if [ -n "$BASELINE" ]; then
	args+=(--baseline "$BASELINE")
fi
if [ -f "$BUDGETS" ]; then
	args+=(--assert "$BUDGETS")
else
	echo "::warning::no budget file $BUDGETS: the requests are measured, not checked"
fi

passed=true
measured=0
measure() {
	measured=$((measured + 1))
	"$NEBULA" "$@"
	case $? in
	0) ;;
	1) passed=false ;;
	*) echo "::error::nebula $1 failed"; exit 1 ;;
	esac
}
while read -r url; do # read trims the spaces of the YAML block
	if [ -n "$url" ]; then measure curl "${args[@]}" "$url"; fi
done <<<"$URLS"
if [ -n "$SCENARIO" ]; then measure run "${args[@]}" "$SCENARIO"; fi
if [ $measured = 0 ]; then
	echo "::error::give urls or a scenario to profile"
	exit 1
fi

cat "$report" >>"$GITHUB_STEP_SUMMARY"
{
	echo "passed=$passed"
	echo "report=$report"
	echo "measures=$measures"
} >>"$GITHUB_OUTPUT"
