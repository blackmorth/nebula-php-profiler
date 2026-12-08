<?php
// Call-heavy work (about 2.7 million user function calls): the worst case for per-call overhead.
function fib(int $n): int { return $n < 2 ? $n : fib($n - 1) + fib($n - 2); }
$start = hrtime(true);
fib(30);
echo intdiv(hrtime(true) - $start, 1000), "\n";
