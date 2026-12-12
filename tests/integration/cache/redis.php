<?php
// Redis commands for check.sh: one SET, a GET per product in a loop (the N+1 of a cache), an HSET and a DEL.
namespace App;

final class Catalog
{
    public function __construct(private readonly \Redis $redis)
    {
    }

    /** @return array<int, string|false> */
    public function prices(): array
    {
        $prices = [];
        foreach ([3, 17, 42, 8, 25, 51] as $id) {
            $prices[$id] = $this->redis->get("product:$id");
        }
        return $prices;
    }
}

$redis = new \Redis();
$redis->connect((string) getenv('REDIS_HOST'));
$redis->set('session:7', 'open');
(new Catalog($redis))->prices();
$redis->hSet('cart:7', 'sku-3', '2');
$redis->del('session:7');
