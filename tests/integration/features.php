<?php
// Wait sources beyond SQL and HTTP, and memory, for features-check.sh: an external command, sleeps, an allocation.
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
