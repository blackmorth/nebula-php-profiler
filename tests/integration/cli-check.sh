#!/bin/sh
# Command-line scripts: jobs of a worker profiled one by one, a forked child, a killed process.
set -eu
php_nebula="php -d extension=/tmp/probe/modules/nebula.so -d nebula.socket_path=/tmp/nebula.sock"
api() { php -r 'echo json_encode(json_decode(file_get_contents("http://127.0.0.1:8082" . $argv[1]), true));' "$1"; }
reset() { php -r 'file_get_contents("http://127.0.0.1:8082/api/reset", false, stream_context_create(["http" => ["method" => "POST", "header" => "X-Nebula-Action: reset"]]));'; }
fail=0
expect() { if [ "$2" = "$3" ]; then echo "  ok   $1"; else echo "  FAIL $1 (got $2, want $3)"; fail=1; fi; }

reset
out=$(NEBULA_PROFILE=1 timeout 20 $php_nebula /src/tests/integration/worker.php) || { echo "  FAIL worker.php exited with $?"; fail=1; }
expect "a forked child exits without waiting for the parent's sampler" "$out" "child exited"
sleep 0.3
jobs=$(api /api/endpoints | php -r '$e = json_decode(stream_get_contents(STDIN), true); $n = array_column($e, "requests", "endpoint"); ksort($n); echo json_encode($n);')
# The script's own profile, started by NEBULA_PROFILE, ends at the first nebula_start().
expect "each job is a profile of its own, grouped by name" "$jobs" '{"\/src\/tests\/integration\/worker.php":1,"job BeforeFork":1,"job ResizeImage":1,"job SendInvoice":2}'
inv=$(api "/api/functions?endpoint=job%20ResizeImage" | php -r '$f = json_decode(stream_get_contents(STDIN), true); echo json_encode(in_array("sendInvoice", array_column($f["functions"] ?? $f, "name")));')
expect "a job's profile holds only its own work" "$inv" false

signal=$(NEBULA_PROFILE=1 $php_nebula -r '
pcntl_async_signals(true);
pcntl_signal(SIGUSR1, function () { echo "handler ran, "; });
pcntl_sigprocmask(SIG_BLOCK, [SIGUSR1]);
posix_kill(getmypid(), SIGUSR1);
usleep(20000);
echo pcntl_sigtimedwait([SIGUSR1], $info, 1) === SIGUSR1 ? "received" : "lost";')
expect "a signal the script blocks waits for the script" "$signal" received

reset
NEBULA_PROFILE=1 $php_nebula -r 'nebula_start("job Killed"); while (true) { usleep(1000); }' &
victim=$!
sleep 1.5
state=$(api /api/requests | php -r 'echo json_decode(stream_get_contents(STDIN), true)[0]["state"];')
expect "a long job is listed as running" "$state" running
kill -9 $victim
wait $victim 2>/dev/null || true
sleep 3.5
state=$(api /api/requests | php -r 'echo json_decode(stream_get_contents(STDIN), true)[0]["state"];')
expect "a killed process is reported as interrupted" "$state" interrupted

reset
NEBULA_PROFILE=1 $php_nebula -r 'function inEval() { for ($i = 0; $i < 3000000; $i++) {} } eval("inEval();");'
sleep 0.3
roots=$(api /api/profile | php -r '$t = json_decode(stream_get_contents(STDIN), true)["tree"]; $main = $t["children"][0]; echo $main["name"], " > ", $main["children"][0]["name"];')
expect "code of php -r is {main}, code of eval() is eval()" "$roots" "{main} > eval()"

reset
NEBULA_PROFILE=1 $php_nebula -r '
class __TwigTemplate_0f3a9c { public function getTemplateName(): string { return "shop/list.html.twig"; }
    public function doDisplay(): void { for ($i = 0; $i < 3000000; $i++) {} } }
(new __TwigTemplate_0f3a9c())->doDisplay();'
sleep 0.3
twig=$(api /api/functions | php -r 'echo json_encode(in_array("shop/list.html.twig::doDisplay", array_column(json_decode(stream_get_contents(STDIN), true), "name")));')
expect "a compiled Twig template is named after its template" "$twig" true

reset
started=$($php_nebula -r 'var_dump(nebula_start("job NotWanted"));')
expect "without a trigger, nebula_start() does not profile" "$started" "bool(false)"

exit $fail
