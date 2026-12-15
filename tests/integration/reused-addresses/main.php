<?php
// Closures and included files that end before the next one begins, for io-check.sh: PHP gives the next one the
// memory of the previous, and each query must still be charged to its own code.
namespace App;

final class First
{
    public static function load(\PDO $db): void
    {
        (static function () use ($db): void { $db->query("SELECT 'first closure'"); })();
    }
}

final class Second
{
    public static function load(\PDO $db): void
    {
        (static function () use ($db): void { $db->query("SELECT 'second closure'"); })();
    }
}

$db = new \PDO('sqlite::memory:');
First::load($db);
Second::load($db);
require __DIR__ . '/first.php';
require __DIR__ . '/second.php';
