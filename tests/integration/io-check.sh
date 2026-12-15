#!/bin/sh
# Queries, HTTP calls and file reads: grouped by statement, the N+1 loop flagged, the calling code named.
set -eu
php_nebula="php -d extension=/tmp/probe/modules/nebula.so -d nebula.socket_path=/tmp/nebula.sock"
api() { php -r 'echo file_get_contents("http://127.0.0.1:8082" . $argv[1]);' "$1"; }
reset() { php -r 'file_get_contents("http://127.0.0.1:8082/api/reset", false, stream_context_create(["http" => ["method" => "POST", "header" => "X-Nebula-Action: reset"]]));'; }
fail=0
expect() { if [ "$2" = "$3" ]; then echo "  ok   $1"; else echo "  FAIL $1 (got $2, want $3)"; fail=1; fi; }

php -S 127.0.0.1:8099 -t /src/tests/integration/www >/dev/null 2>&1 &
server=$!
trap 'kill $server' EXIT
sleep 0.5

reset
NEBULA_PROFILE=1 $php_nebula /src/tests/integration/io.php
sleep 0.3
io=$(api /api/io)
group() { printf '%s' "$io" | php -r '
    $io = json_decode(stream_get_contents(STDIN), true);
    foreach ($io["groups"] as $g) { if ($g["fingerprint"] === $argv[1]) { echo $g[$argv[2]] === true ? "true" : $g[$argv[2]]; } }' "$1" "$2"; }
expect "the query of the loop is one group" "$(group 'SELECT name FROM author WHERE id = ?' count)" 8
expect "the loop is flagged" "$(group 'SELECT name FROM author WHERE id = ?' repeated)" true
expect "the loop is charged to the application code" "$(group 'SELECT name FROM author WHERE id = ?' origin)" 'App\PostController::list'
expect "a query through a PDO driver subclass (PDO::connect) is recorded" "$(group 'SELECT ? AS from_driver_subclass' count)" 1
expect "a failed query is counted as failed" "$(group 'SELECT * FROM missing_table' failed)" 1
expect "file_get_contents and curl_multi transfers are grouped by URL pattern" "$(group 'http://127.0.0.1:8099/*' count)" 4
expect "HTTP errors are counted as failed" "$(group 'http://127.0.0.1:8099/*' failed)" 2
statuses=$(printf '%s' "$io" | php -r '$s = []; foreach (json_decode(stream_get_contents(STDIN), true)["events"] as $e) { if ($e["kind"] === "http") $s[] = $e["status"]; } echo implode(",", $s);')
expect "HTTP calls carry their status (file_get_contents, curl_exec, curl_multi)" "$statuses" "0,404,200,404,404"
calls=$(api /api/functions | php -r '$n = array_column(json_decode(stream_get_contents(STDIN), true), "calls", "name"); echo $n["PDOStatement::execute"] ?? 0, " ", $n["curl_multi_add_handle"] ?? 0;')
expect "the watched functions are counted" "$calls" "8 3"

reset
NEBULA_PROFILE=1 $php_nebula /src/tests/integration/reused-addresses/main.php
sleep 0.3
# The name of a closure depends on the PHP version: its class is enough.
owners=$(api /api/io | php -r '
    foreach (json_decode(stream_get_contents(STDIN), true)["events"] as $e) {
        if ($e["kind"] === "sql") $owners[] = explode("::", $e["stack"][0])[0];
    }
    echo implode(", ", $owners);')
expect "each query is charged to its own closure or file" "$owners" 'App\First, App\Second, include first.php, include second.php'

# Past the 10000 events a profile keeps, the others are dropped, and still counted.
reset
NEBULA_PROFILE=1 $php_nebula /src/tests/integration/io-limit.php
sleep 0.3
limit=$(api /api/io | php -r '$io = json_decode(stream_get_contents(STDIN), true); echo count($io["events"]), " ", $io["dropped"];')
expect "past the event limit, events are dropped and counted" "$limit" "10000 2001"
executes=$(api /api/functions | php -r 'echo array_column(json_decode(stream_get_contents(STDIN), true), "calls", "name")["PDOStatement::execute"] ?? 0;')
expect "past the event limit, every call is counted" "$executes" 12000

exit $fail
