<?php
// Wait sources beyond SQL and HTTP, memory and counters, for features-check.sh: an external command, sleeps, an
// allocation, nebula_count().
namespace App;

final class Report
{
    /** @var list<string> */
    public static array $kept = [];

    public function build(): void
    {
        shell_exec('true');
        usleep(60000);
        usleep(60000);
        for ($i = 0; $i < 400; $i++) {
            self::$kept[] = str_repeat('x', 20000); // 8 MB kept: memory charged to this method
            if ($i % 40 === 0) {
                usleep(2000);
            }
        }
    }
}

(new Report())->build();

// The application's own counters, read back by features-check.sh.
nebula_count('emails.sent');
nebula_count('emails.sent', 2);
nebula_count('products', 40);
try {
    nebula_count('products', -1);
} catch (\ValueError) {
    nebula_count('refused');
}
