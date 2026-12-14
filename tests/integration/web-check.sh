#!/bin/sh
# Web requests through the built-in server: the header trigger, the trigger key and the HTTP status.
set -eu
ext="-d extension=/tmp/probe/modules/nebula.so -d nebula.socket_path=/tmp/nebula.sock"
fetch() { php -r '$c = stream_context_create(["http" => ["header" => $argv[2], "ignore_errors" => true]]); echo file_get_contents($argv[1], false, $c);' "$1" "$2"; }
count() { php -r 'echo count(json_decode(file_get_contents("http://127.0.0.1:8082/api/requests"), true));'; }
reset() { php -r 'file_get_contents("http://127.0.0.1:8082/api/reset", false, stream_context_create(["http" => ["method" => "POST", "header" => "X-Nebula-Action: reset"]]));'; }
fail=0
expect() { if [ "$2" = "$3" ]; then echo "  ok   $1"; else echo "  FAIL $1 (got $2, want $3)"; fail=1; fi; }

reset
php $ext -S 127.0.0.1:8090 -t /src/tests/integration >/dev/null 2>&1 &
web=$!
sleep 0.5
fetch http://127.0.0.1:8090/web.php "X-Other: 1" >/dev/null
fetch http://127.0.0.1:8090/web.php "X-Nebula-Profile: 1" >/dev/null
sleep 0.3
expect "the header turns profiling on, and only for that request" "$(count)" 1
status=$(php -r 'echo json_decode(file_get_contents("http://127.0.0.1:8082/api/requests"), true)[0]["status"] . " " . json_decode(file_get_contents("http://127.0.0.1:8082/api/requests"), true)[0]["endpoint"];')
site=$(php -r 'echo json_decode(file_get_contents("http://127.0.0.1:8082/api/requests"), true)[0]["site"] ?? "none";')
expect "the site is the Host of the request" "$site" 127.0.0.1:8090
expect "the HTTP status and endpoint are recorded" "$status" "201 GET /web.php"
kill $web; wait $web 2>/dev/null || true

reset
php $ext -d nebula.trigger_key=s3cret -d nebula.site=shop -S 127.0.0.1:8091 -t /src/tests/integration >/dev/null 2>&1 &
web=$!
sleep 0.5
fetch http://127.0.0.1:8091/web.php "X-Nebula-Profile: 1" >/dev/null
fetch http://127.0.0.1:8091/web.php "X-Nebula-Profile: wrong" >/dev/null
sleep 0.3
expect "with a trigger key, a wrong header is ignored" "$(count)" 0
fetch http://127.0.0.1:8091/web.php "X-Nebula-Profile: s3cret" >/dev/null
sleep 0.3
expect "with a trigger key, the right header profiles" "$(count)" 1
expect "nebula.site names the site" "$(php -r 'echo json_decode(file_get_contents("http://127.0.0.1:8082/api/requests?site=shop"), true)[0]["site"] ?? "none";')" shop
kill $web; wait $web 2>/dev/null || true
exit $fail
