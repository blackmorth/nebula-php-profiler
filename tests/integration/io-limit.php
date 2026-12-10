<?php
// More queries than a profile keeps events (10000): the rest are dropped but counted.
$pdo = new PDO('sqlite::memory:');
$pdo->exec('CREATE TABLE t (id INTEGER PRIMARY KEY)');
$statement = $pdo->prepare('SELECT id FROM t WHERE id = ?');
for ($i = 0; $i < 12000; $i++) {
    $statement->execute([$i]);
}
