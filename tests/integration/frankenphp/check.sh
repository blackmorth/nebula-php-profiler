#!/bin/sh
# Runs inside a dunglas/frankenphp image (thread-safe PHP): builds the probe, profiles classic and worker mode.
set -eu
cp -R /src/probe /tmp/probe && cd /tmp/probe
phpize >/dev/null && ./configure --enable-nebula >/dev/null
# GCC's static analyzer: its findings are warnings, and a warning fails the build.
make -j"$(nproc)" CFLAGS="-g -O2 -fanalyzer" >/dev/null 2>make.log || { cat make.log; exit 1; }
if grep -E 'warning:' make.log; then echo "the probe must build without warnings, the static analyzer's included"; exit 1; fi
printf 'extension=/tmp/probe/modules/nebula.so\nnebula.socket_path=/tmp/nebula.sock\n' > "$PHP_INI_DIR/conf.d/90-nebula.ini"

/agent -socket /tmp/nebula.sock -listen 127.0.0.1:8082 >/dev/null 2>&1 &
sleep 0.5
frankenphp version | cut -d' ' -f1-4

api() { php -r 'echo file_get_contents("http://127.0.0.1:8082" . $argv[1]);' "$1"; }
reset() { php -r 'file_get_contents("http://127.0.0.1:8082/api/reset", false, stream_context_create(["http" => ["method" => "POST", "header" => "X-Nebula-Action: reset"]]));'; }
get() { php -r '$c = stream_context_create(["http" => ["header" => $argv[2], "ignore_errors" => true]]); file_get_contents($argv[1], false, $c);' "$1" "$2"; }
summary() { api /api/requests | php -r '$r = json_decode(stream_get_contents(STDIN), true); usort($r, fn ($a, $b) => strcmp($a["endpoint"], $b["endpoint"]));
    echo implode(" ", array_map(fn ($q) => $q["endpoint"] . "=" . $q["status"] . ":" . $q["state"], $r));'; }
fail=0
expect() { if [ "$2" = "$3" ]; then echo "  ok   $1"; else echo "  FAIL $1 (got $2, want $3)"; fail=1; fi; }
wait_up() { for _ in $(seq 50); do php -r 'exit(@file_get_contents($argv[1]) === false ? 1 : 0);' "$1" && return; sleep 0.2; done; }

# Classic mode: a fresh PHP request each time, RINIT and RSHUTDOWN around it.
reset
frankenphp php-server --listen 127.0.0.1:8090 --root /src/tests/integration/frankenphp >/tmp/classic.log 2>&1 &
server=$!
wait_up http://127.0.0.1:8090/
reset
get http://127.0.0.1:8090/alpha "X-Other: 1"
get http://127.0.0.1:8090/alpha "X-Nebula-Profile: 1"
get http://127.0.0.1:8090/beta "X-Nebula-Profile: 1"
sleep 0.5
expect "classic mode: the header profiles the request, with its URI and status" "$(summary)" "GET /alpha=200:done GET /beta=201:done"
kill $server; wait $server 2>/dev/null || true

# Worker mode: one script run serves all requests; the SAPI activate and deactivate hooks frame each one.
frankenphp php-server --listen 127.0.0.1:8091 --root /src/tests/integration/frankenphp \
    --worker /src/tests/integration/frankenphp/worker.php,4 >/tmp/worker.log 2>&1 &
server=$!
wait_up http://127.0.0.1:8091/
reset
get http://127.0.0.1:8091/alpha "X-Other: 1"
for _ in 1 2 3 4 5 6; do
    get http://127.0.0.1:8091/alpha "X-Nebula-Profile: 1" &
    get http://127.0.0.1:8091/beta "X-Nebula-Profile: 1" &
done
# Until the 12 profiled requests are over: the endpoint statistics count finished requests only.
wait_for_clients() { for _ in $(seq 100); do [ "$(api /api/endpoints | php -r 'echo array_sum(array_column(json_decode(stream_get_contents(STDIN), true), "requests"));')" -ge 12 ] && return; sleep 0.1; done; }
wait_for_clients
sleep 0.5
counts=$(api /api/endpoints | php -r '$e = json_decode(stream_get_contents(STDIN), true); $n = array_column($e, "requests", "endpoint"); ksort($n); echo json_encode($n);')
expect "worker mode: each request is a profile of its own, concurrent ones apart" "$counts" '{"GET \/alpha":6,"GET \/beta":6}'
sites=$(api /api/status | php -r 'echo implode(",", json_decode(stream_get_contents(STDIN), true)["sites"]);')
expect "worker mode: the site is the Host of each request" "$sites" 127.0.0.1:8091
threads=$(api /api/requests | php -r 'echo count(array_unique(array_column(json_decode(stream_get_contents(STDIN), true), "pid"))) > 1 ? "several" : "one";')
expect "worker mode: requests ran on several PHP threads" "$threads" several
leak=$(api "/api/functions?endpoint=GET%20/beta" | php -r 'echo json_encode(in_array("pageAlpha", array_column(json_decode(stream_get_contents(STDIN), true), "name")));')
expect "worker mode: a request's profile holds only its own work" "$leak" false
reads=$(for e in alpha beta; do api "/api/io?endpoint=GET%20/$e" | php -r '$t = array_column(json_decode(stream_get_contents(STDIN), true)["totals"], "count", "kind"); echo $t["file"] ?? 0, " ";'; done)
expect "worker mode: each request's file reads are in its own profile" "$reads" "12 0 "
status=$(api "/api/endpoints" | php -r '$r = json_decode(file_get_contents("http://127.0.0.1:8082/api/requests?endpoint=GET%20/beta"), true); echo $r[0]["status"], " ", $r[0]["state"];')
expect "worker mode: the status and end of each request are recorded" "$status" "201 done"
idheader() { php -d error_reporting=0 -r '$c = stream_context_create(["http" => ["header" => $argv[2], "ignore_errors" => true]]); file_get_contents($argv[1], false, $c);
    foreach ($http_response_header as $h) { if (stripos($h, "X-Nebula-Request:") === 0) { echo trim(substr($h, 17)); } }' "$1" "$2"; }
expect "worker mode: a profiled request answers with its id" "$(idheader http://127.0.0.1:8091/alpha "X-Nebula-Profile: 1" | grep -c '^[0-9][0-9]*$')" 1
expect "worker mode: the nebula_profile cookie triggers a profile" "$(idheader http://127.0.0.1:8091/beta "Cookie: nebula_profile=1" | grep -c '^[0-9][0-9]*$')" 1
expect "worker mode: no id without a trigger" "$(idheader http://127.0.0.1:8091/beta "X-Other: 1")" ""
kill $server; wait $server 2>/dev/null || true

exit $fail
