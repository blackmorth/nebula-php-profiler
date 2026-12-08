<?php
// Asserts what the agent recorded for workload.php. Exit code 1 on the first failure.

$api = getenv('NEBULA_API') ?: 'http://127.0.0.1:8082';
$failures = 0;

function api(string $path): array
{
    global $api;
    $json = file_get_contents($api . $path);
    if ($json === false) {
        fwrite(STDERR, "cannot reach $api$path\n");
        exit(1);
    }
    return json_decode($json, true, 512, JSON_THROW_ON_ERROR);
}

function check(bool $ok, string $what): void
{
    global $failures;
    echo ($ok ? '  ok   ' : '  FAIL ') . $what . "\n";
    $failures += $ok ? 0 : 1;
}

$ms = fn (int|float $ns): string => number_format($ns / 1e6, 1) . ' ms';

$requests = api('/api/requests');
check(count($requests) === 1, 'one profiled request (got ' . count($requests) . ')');
$request = $requests[0] ?? [];
check(($request['done'] ?? false) === true, 'the request is finished');
check(is_string($request['id'] ?? null), 'the request id is a string');
$wall = $request['wall_ns'] ?? 0;
$sampled = $request['sampled_wall_ns'] ?? 0;
check($wall > 350e6, 'wall time covers the sleeps: ' . $ms($wall));
check($sampled > 0.8 * $wall && $sampled <= 1.05 * $wall, 'samples cover the wall time: ' . $ms($sampled) . ' of ' . $ms($wall));
check(($request['dropped'] ?? -1) === 0, 'no sample lost');

$functions = [];
foreach (api('/api/functions') as $f) {
    $functions[$f['name']] = $f;
}
$f = fn (string $name, string $field) => $functions[$name][$field] ?? 0;

check($f('waitForIo', 'inclusive_ns') > 250e6, 'time in usleep is charged to waitForIo: ' . $ms($f('waitForIo', 'inclusive_ns')));
check($f('longLoop', 'self_ns') > 0, 'a loop without calls is sampled: longLoop self ' . $ms($f('longLoop', 'self_ns')));
check($f('fib', 'self_ns') > 0, 'fib is sampled: ' . $ms($f('fib', 'self_ns')));
check($f('fib', 'calls') === 242785, 'fib(25) is called 242785 times (got ' . $f('fib', 'calls') . ')');
check($f('ProductRepository::find', 'calls') === 500, 'ProductRepository::find is called 500 times (got ' . $f('ProductRepository::find', 'calls') . ')');
check($f('deep', 'inclusive_ns') > 40e6, 'a 200-frame recursion keeps its leaf time: ' . $ms($f('deep', 'inclusive_ns')));
check($f('fib', 'inclusive_ns') <= $f('cpuWork', 'inclusive_ns') + 1, 'recursion is not counted several times');

$profile = api('/api/profile');
$root = $profile['tree']['children'][0]['name'] ?? '';
check($root === '{main}', 'the tree starts at {main} (got ' . $root . ')');

$collapsed = file_get_contents($api . '/api/collapsed');
// Depending on the PHP version, the interrupt lands inside the internal function or back in its caller.
check(preg_match('/^\{main\};waitForIo(;usleep)? \d+$/m', $collapsed) === 1, 'the folded export contains {main};waitForIo');

echo $failures === 0 ? "all checks passed\n" : "$failures check(s) failed\n";
exit($failures === 0 ? 0 : 1);
