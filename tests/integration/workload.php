<?php
// A request with known costs; check.php verifies how the profile describes it.

function fib(int $n): int
{
    return $n < 2 ? $n : fib($n - 1) + fib($n - 2);
}

function cpuWork(): int
{
    return fib(25);
}

function waitForIo(): void
{
    usleep(300_000);
}

function longLoop(): int
{
    // One function, no calls: only sampling at loop back-edges sees it.
    $sum = 0;
    for ($i = 0; $i < 20_000_000; $i++) {
        $sum += $i % 7;
    }
    return $sum;
}

final class ProductRepository
{
    public function find(int $id): array
    {
        return ['id' => $id];
    }
}

function nPlusOne(): void
{
    $repository = new ProductRepository();
    for ($i = 0; $i < 500; $i++) {
        $repository->find($i);
    }
}

function deep(int $level): void
{
    if ($level > 0) {
        deep($level - 1);
        return;
    }
    usleep(50_000);
}

cpuWork();
waitForIo();
longLoop();
nPlusOne();
deep(200);
