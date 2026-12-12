<?php
// Memcached commands for check.sh: a SET, then a GET per price in a loop.
$memcached = new Memcached();
$memcached->addServer((string) getenv('MEMCACHED_HOST'), 11211);
$memcached->set('basket:7', 'open');
foreach ([3, 17, 42, 8, 25] as $id) {
    $memcached->get("price:$id");
}
