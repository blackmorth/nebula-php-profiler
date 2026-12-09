<?php
// A queue worker: each job is profiled on its own with nebula_start(), then the worker forks a child, as
// some process managers do, and the child must neither hang nor carry on the parent's profile.

function sendInvoice(int $id): void
{
    $total = 0.0;
    for ($i = 0; $i < 300000; $i++) {
        $total += sqrt($i + $id);
    }
}

function resizeImage(): void
{
    usleep(30000);
}

foreach (['job SendInvoice' => fn () => sendInvoice(1), 'job ResizeImage' => fn () => resizeImage(),
          'job SendInvoice ' => fn () => sendInvoice(2)] as $label => $job) {
    nebula_start(trim($label));
    $job();
}
nebula_stop();

// Work between jobs is not profiled.
for ($i = 0; $i < 300000; $i++) {
}

if (function_exists('pcntl_fork')) {
    nebula_start('job BeforeFork');
    $pid = pcntl_fork();
    if ($pid === 0) {
        sendInvoice(3);
        exit(0);
    }
    pcntl_waitpid($pid, $status);
    echo pcntl_wifexited($status) ? "child exited\n" : "child did not exit\n";
}
