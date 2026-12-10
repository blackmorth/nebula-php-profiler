<?php
// Profiled under Valgrind by memcheck.sh: deep calls, file I/O events, a sleep, many calls, a generator, an exception,
// counters.
function fib($n) { return $n < 2 ? $n : fib($n - 1) + fib($n - 2); }
class Repo { function find($i) { return file_get_contents(__FILE__) !== false ? $i : null; } }
$r = new Repo();
for ($i = 0; $i < 300; $i++) { $r->find($i); }
fib(20);
usleep(20000);
$gen = (function () { for ($i = 0; $i < 100; $i++) { yield $i; } })();
foreach ($gen as $v) { strlen((string) $v); }
try { (function () { throw new RuntimeException('x'); })(); } catch (RuntimeException $e) {}
@file_get_contents('/nonexistent');
for ($i = 0; $i < 70; $i++) { nebula_count('counter.' . $i, $i); } // past the 64 names: refused
try { nebula_count(''); } catch (ValueError $e) {}
echo "done\n";
