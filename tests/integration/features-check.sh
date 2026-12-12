#!/bin/sh
# Wait sources (commands, sleeps), memory, timeline, settings and recommendations, the X-Nebula-Request header,
# the nebula_profile cookie, counters, PHP errors and exceptions, and nebula curl and nebula run with budgets.
set -eu
ext="-d extension=/tmp/probe/modules/nebula.so -d nebula.socket_path=/tmp/nebula.sock"
api() { php -r 'echo file_get_contents("http://127.0.0.1:8082" . $argv[1]);' "$1"; }
reset() { php -r 'file_get_contents("http://127.0.0.1:8082/api/reset", false, stream_context_create(["http" => ["method" => "POST", "header" => "X-Nebula-Action: reset"]]));'; }
json() { php -r '$d = json_decode(stream_get_contents(STDIN), true); echo eval("return " . $argv[1] . ";");' "$1"; }
fail=0
expect() { if [ "$2" = "$3" ]; then echo "  ok   $1"; else echo "  FAIL $1 (got $2, want $3)"; fail=1; fi; }

reset
NEBULA_PROFILE=1 php $ext /src/tests/integration/features.php
sleep 0.3
id=$(api /api/requests | json '$d[0]["id"]')
expect "commands are recorded" "$(api /api/io | json 'implode(",", array_map(fn($e) => $e["label"], array_filter($d["events"], fn($e) => $e["kind"] === "exec")))')" "true"
expect "sleeps are recorded with their length" "$(api /api/io | json 'implode(",", array_slice(array_map(fn($e) => $e["label"], array_filter($d["events"], fn($e) => $e["kind"] === "sleep")), 0, 2))')" "usleep(60000),usleep(60000)"
expect "memory is charged to the code that allocates" "$(api /api/functions | json 'array_column($d, "inclusive_mem_bytes", "name")["App\\Report::build"] > 4000000 ? "yes" : "no"')" yes
expect "the timeline has the samples in order" "$(api "/api/timeline/$id" | json 'count($d["samples"]) > 10 && $d["samples"][1]["offset_ns"] >= $d["samples"][0]["offset_ns"] ? "yes" : "no"')" yes
expect "the application's counters add up" "$(api "/api/requests/$id" | json 'json_encode($d["metrics"])')" '{"emails.sent":3,"products":40,"refused":1}'
expect "nebula_count() without a profile returns false" "$(php $ext -r 'var_dump(nebula_count("a"));')" "bool(false)"
expect "a bad counter name fails without a profile too" "$(php $ext -r 'try { nebula_count(str_repeat("n", 101)); echo "no error"; } catch (ValueError) { echo "refused"; }')" refused
expect "a fiber's stacks go through Fiber::start and the fiber" "$(api /api/collapsed | grep -c 'Fiber::start;{fiber};App\\inFiber' || true)" 1
expect "the sleeps are recommended away" "$(api /api/recommendations | json 'in_array("sleep", array_column($d, "id")) ? "yes" : "no"')" yes

# Errors are recorded before the application's handler, one row per place; exceptions when thrown, caught or not.
reset
NEBULA_PROFILE=1 php $ext /src/tests/integration/errors.php
sleep 0.3
errors=$(api /api/errors)
expect "a deprecation raised in a loop is one row, counted" "$(echo "$errors" | json 'implode(",", array_map(fn($g) => $g["type"] . "x" . $g["count"] . "@" . $g["origin"], array_values(array_filter($d["groups"], fn($g) => $g["level"] === "deprecated"))))')" "E_DEPRECATEDx300@fill"
expect "a warning swallowed by the error handler is recorded" "$(echo "$errors" | json 'implode(",", array_column(array_filter($d["groups"], fn($g) => $g["level"] === "warning"), "message"))')" 'Undefined array key "qty"'
expect "caught exceptions are counted where thrown" "$(echo "$errors" | json 'implode(",", array_map(fn($g) => $g["type"] . "x" . $g["count"] . "@" . $g["origin"], array_values(array_filter($d["groups"], fn($g) => $g["level"] === "exception"))))')" "DomainExceptionx6@stock"
expect "the request list counts them" "$(api /api/requests | json '$d[0]["errors"] . "/" . $d[0]["exceptions"]')" "301/6"
expect "the exception loop is recommended away" "$(api /api/recommendations | json 'in_array("exception-loop", array_column($d, "id")) ? "yes" : "no"')" yes

# PHP's JIT in function mode breaks under engine interrupts (probe/jit.h): no samples there, right results.
opcache=$(php -m | grep -qi 'zend opcache' || echo "-d zend_extension=opcache")
jit="$opcache -d opcache.enable_cli=1 -d opcache.jit_buffer_size=32M"
loop='function w() { $s = 0; for ($i = 0; $i < 3000000; $i++) { $s += $i % 7; } return $s; } echo w();'
for mode in function tracing; do
    reset
    expect "opcache.jit=$mode: the profiled code computes the right result" "$(NEBULA_PROFILE=1 php $ext $jit -d opcache.jit=$mode -r "$loop" 2>&1 | head -c 200)" 8999994
    sleep 0.3
    samples=$(api /api/requests | json '$d[0]["samples"] > 0 ? "samples" : "none"')
    explained=$(api /api/recommendations | json 'in_array("jit-no-samples", array_column($d, "id")) ? "explained" : "silent"')
    if [ "$mode" = function ]; then
        expect "opcache.jit=function: no samples, and the interface says why" "$samples $explained" "none explained"
    else
        expect "opcache.jit=tracing: samples as usual" "$samples $explained" "samples silent"
    fi
done

php $ext -d nebula.trigger_key=s3cret -S 127.0.0.1:8098 /src/tests/integration/features-web.php >/dev/null 2>&1 &
server=$!
trap 'kill $server' EXIT
sleep 0.5
header() { curl -s -D - -o /dev/null "$@" http://127.0.0.1:8098/page | tr -d '\r' | sed -n 's/^X-Nebula-Request: //Ip'; }
expect "a request without trigger is not profiled" "$(header)" ""
via_header=$(header -H 'X-Nebula-Profile: s3cret')
expect "a profiled request answers with its id" "$([ -n "$via_header" ] && echo yes || echo no)" yes
expect "nebula_request_id() returns the same id" "$(curl -s -H 'X-Nebula-Profile: s3cret' http://127.0.0.1:8098/page | grep -c '^[0-9]*$')" 1
expect "the nebula_profile cookie triggers a profile" "$(header -H 'Cookie: theme=dark; nebula_profile=s3cret' | grep -c .)" 1
expect "a cookie with the wrong key does not" "$(header -H 'Cookie: nebula_profile=1')" ""
expect "an escaped cookie, as the bookmarklet sets it, triggers a profile" "$(header -H 'Cookie: nebula_profile=s3%63ret' | grep -c .)" 1

printf '"GET /page":\n  wall: < 10s\n  sql.count: 0\n  sleep.count: 1\n  loops: 0\n  metrics[pages.rendered]: 1\n' > /tmp/pass.yaml
printf '"*":\n  wall: < 1ms\n' > /tmp/fail.yaml
set +e
/nebula curl --key s3cret --assert /tmp/pass.yaml http://127.0.0.1:8098/page >/tmp/curl.out 2>&1
expect "nebula curl passes a budget that holds" "$?" 0
/nebula curl --key s3cret --assert /tmp/fail.yaml http://127.0.0.1:8098/page >/tmp/curl.out 2>&1
expect "nebula curl fails a budget that is exceeded" "$?" 1
grep -q "FAIL wall < 1ms" /tmp/curl.out || { echo "  FAIL nebula curl report:"; cat /tmp/curl.out; fail=1; }
/nebula curl http://127.0.0.1:8098/page >/tmp/curl.out 2>&1
expect "nebula curl reports a request that was not profiled" "$?" 2
printf '@base = http://127.0.0.1:8098\n\n### first\n# @capture id ^([0-9]+)\nGET {{base}}/page\n\n### second\n# @noprofile\nGET {{base}}/page?after={{id}}\n' > /tmp/visit.http
/nebula run --key s3cret --assert /tmp/pass.yaml /tmp/visit.http >/tmp/run.out 2>&1
expect "nebula run passes a scenario within budget" "$?" 0
grep -q "not profiled" /tmp/run.out || { echo "  FAIL nebula run report:"; cat /tmp/run.out; fail=1; }
set -e

# The history records the ended requests every 5 seconds; a reset of the profiles leaves it.
sleep 6
expect "the trends count the profiled requests of the page" \
	"$(api '/api/trends?days=1' | json 'array_sum(array_map(fn($t) => $t["endpoint"] === "GET /page" ? $t["now"]["requests"] : 0, $d)) >= 3 ? "yes" : "no"')" yes
expect "the course of an endpoint has the hours of the period" \
	"$(api '/api/trends/course?days=1&endpoint=GET+/page' | json 'count($d["points"])')" 24

exit $fail
