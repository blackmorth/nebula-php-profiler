<?php
// RedisCluster commands for check.sh: phpredis's client for Redis Cluster has its own class.
$cluster = new RedisCluster(null, [(string) getenv('REDIS_CLUSTER')]);
$cluster->set('order:9', 'paid');
$cluster->get('order:9');
