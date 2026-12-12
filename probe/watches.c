#include "watches.h"

#include <ctype.h>
#include <string.h>

/* Unsized: a count that does not match NEBULA_WATCH_COUNT conflicts with the declaration in watches.h. */
const watch nebula_watches[] = {
    {"pdo",          "exec",                     "PDO::exec",                   IO_SQL,  ROLE_CALL, LABEL_ARG, 0},
    {"pdo",          "query",                    "PDO::query",                  IO_SQL,  ROLE_CALL, LABEL_ARG, 0},
    {"pdostatement", "execute",                  "PDOStatement::execute",       IO_SQL,  ROLE_CALL, LABEL_QUERY_STRING, 0},
    {"mysqli",       "query",                    "mysqli::query",               IO_SQL,  ROLE_CALL, LABEL_ARG, 0},
    {"mysqli",       "real_query",               "mysqli::real_query",          IO_SQL,  ROLE_CALL, LABEL_ARG, 0},
    {"mysqli",       "multi_query",              "mysqli::multi_query",         IO_SQL,  ROLE_CALL, LABEL_ARG, 0},
    {"mysqli",       "execute_query",            "mysqli::execute_query",       IO_SQL,  ROLE_CALL, LABEL_ARG, 0},
    {"mysqli_stmt",  "execute",                  "mysqli_stmt::execute",        IO_SQL,  ROLE_CALL, LABEL_STATEMENT, 0},
    {"mysqli",       "prepare",                  "mysqli::prepare",             IO_SQL,  ROLE_PREPARE, LABEL_ARG, 0},
    {"mysqli_stmt",  "prepare",                  "mysqli_stmt::prepare",        IO_SQL,  ROLE_PREPARE, LABEL_ARG, 0},
    {NULL,           "mysqli_query",             "mysqli_query",                IO_SQL,  ROLE_CALL, LABEL_ARG, 1},
    {NULL,           "mysqli_real_query",        "mysqli_real_query",           IO_SQL,  ROLE_CALL, LABEL_ARG, 1},
    {NULL,           "mysqli_execute_query",     "mysqli_execute_query",        IO_SQL,  ROLE_CALL, LABEL_ARG, 1},
    {NULL,           "mysqli_stmt_execute",      "mysqli_stmt_execute",         IO_SQL,  ROLE_CALL, LABEL_STATEMENT, 0},
    {NULL,           "mysqli_prepare",           "mysqli_prepare",              IO_SQL,  ROLE_PREPARE, LABEL_ARG, 1},
    {NULL,           "mysqli_stmt_prepare",      "mysqli_stmt_prepare",         IO_SQL,  ROLE_PREPARE, LABEL_ARG, 1},
    {NULL,           "pg_query",                 "pg_query",                    IO_SQL,  ROLE_CALL, LABEL_ARG_FROM_END, 0},
    {NULL,           "pg_query_params",          "pg_query_params",             IO_SQL,  ROLE_CALL, LABEL_ARG_FROM_END, 1},
    {NULL,           "pg_execute",               "pg_execute",                  IO_SQL,  ROLE_CALL, LABEL_ARG_FROM_END, 1},
    {NULL,           "curl_exec",                "curl_exec",                   IO_HTTP, ROLE_CALL, LABEL_CURL_HANDLE, 0},
    {NULL,           "curl_multi_add_handle",    "curl_multi_add_handle",       IO_HTTP, ROLE_TRANSFER_START, LABEL_NONE, 0},
    {NULL,           "curl_multi_remove_handle", "curl_multi_remove_handle",    IO_HTTP, ROLE_TRANSFER_END, LABEL_CURL_HANDLE, 1},
    {NULL,           "file_get_contents",        "file_get_contents",           IO_FILE, ROLE_CALL, LABEL_ARG, 0},
    {NULL,           "file_put_contents",        "file_put_contents",           IO_FILE, ROLE_CALL, LABEL_ARG, 0},
    /* phpredis and the memcached extension; Predis and other clients in PHP show as their socket calls. */
    {"redis",        "get", "Redis::get", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "set", "Redis::set", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "setex", "Redis::setex", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "psetex", "Redis::psetex", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "setnx", "Redis::setnx", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "getset", "Redis::getset", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "del", "Redis::del", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "unlink", "Redis::unlink", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "exists", "Redis::exists", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "expire", "Redis::expire", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "pexpire", "Redis::pexpire", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "expireat", "Redis::expireat", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "ttl", "Redis::ttl", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "pttl", "Redis::pttl", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "persist", "Redis::persist", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "incr", "Redis::incr", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "incrby", "Redis::incrby", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "incrbyfloat", "Redis::incrbyfloat", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "decr", "Redis::decr", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "decrby", "Redis::decrby", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "append", "Redis::append", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "strlen", "Redis::strlen", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "mget", "Redis::mget", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "mset", "Redis::mset", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "msetnx", "Redis::msetnx", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hget", "Redis::hget", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hset", "Redis::hset", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hsetnx", "Redis::hsetnx", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hmget", "Redis::hmget", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hmset", "Redis::hmset", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hgetall", "Redis::hgetall", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hdel", "Redis::hdel", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hexists", "Redis::hexists", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hincrby", "Redis::hincrby", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hkeys", "Redis::hkeys", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hvals", "Redis::hvals", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hlen", "Redis::hlen", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "lpush", "Redis::lpush", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "rpush", "Redis::rpush", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "lpop", "Redis::lpop", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "rpop", "Redis::rpop", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "blpop", "Redis::blpop", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "brpop", "Redis::brpop", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "llen", "Redis::llen", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "lrange", "Redis::lrange", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "lindex", "Redis::lindex", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "lrem", "Redis::lrem", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "ltrim", "Redis::ltrim", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "sadd", "Redis::sadd", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "srem", "Redis::srem", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "smembers", "Redis::smembers", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "sismember", "Redis::sismember", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "scard", "Redis::scard", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "spop", "Redis::spop", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "srandmember", "Redis::srandmember", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "sunion", "Redis::sunion", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "sinter", "Redis::sinter", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "sdiff", "Redis::sdiff", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zadd", "Redis::zadd", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zrem", "Redis::zrem", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zrange", "Redis::zrange", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zrevrange", "Redis::zrevrange", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zrangebyscore", "Redis::zrangebyscore", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zrevrangebyscore", "Redis::zrevrangebyscore", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zscore", "Redis::zscore", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zincrby", "Redis::zincrby", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zcard", "Redis::zcard", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zcount", "Redis::zcount", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zrank", "Redis::zrank", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "xadd", "Redis::xadd", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "xread", "Redis::xread", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "xreadgroup", "Redis::xreadgroup", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "xack", "Redis::xack", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "eval", "Redis::eval", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "evalsha", "Redis::evalsha", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "publish", "Redis::publish", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "keys", "Redis::keys", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "scan", "Redis::scan", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hscan", "Redis::hscan", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "sscan", "Redis::sscan", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zscan", "Redis::zscan", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "exec", "Redis::exec", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "flushdb", "Redis::flushdb", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "flushall", "Redis::flushall", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "info", "Redis::info", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "ping", "Redis::ping", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    /* phpredis's client for Redis Cluster: the same commands, sent to the node that holds the key. */
    {"rediscluster", "get", "RedisCluster::get", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "set", "RedisCluster::set", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "setex", "RedisCluster::setex", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "psetex", "RedisCluster::psetex", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "setnx", "RedisCluster::setnx", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "getset", "RedisCluster::getset", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "del", "RedisCluster::del", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "unlink", "RedisCluster::unlink", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "exists", "RedisCluster::exists", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "expire", "RedisCluster::expire", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "pexpire", "RedisCluster::pexpire", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "expireat", "RedisCluster::expireat", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "ttl", "RedisCluster::ttl", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "pttl", "RedisCluster::pttl", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "persist", "RedisCluster::persist", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "incr", "RedisCluster::incr", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "incrby", "RedisCluster::incrby", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "incrbyfloat", "RedisCluster::incrbyfloat", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "decr", "RedisCluster::decr", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "decrby", "RedisCluster::decrby", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "append", "RedisCluster::append", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "strlen", "RedisCluster::strlen", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "mget", "RedisCluster::mget", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "mset", "RedisCluster::mset", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "msetnx", "RedisCluster::msetnx", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "hget", "RedisCluster::hget", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "hset", "RedisCluster::hset", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "hsetnx", "RedisCluster::hsetnx", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "hmget", "RedisCluster::hmget", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "hmset", "RedisCluster::hmset", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "hgetall", "RedisCluster::hgetall", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "hdel", "RedisCluster::hdel", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "hexists", "RedisCluster::hexists", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "hincrby", "RedisCluster::hincrby", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "hkeys", "RedisCluster::hkeys", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "hvals", "RedisCluster::hvals", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "hlen", "RedisCluster::hlen", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "lpush", "RedisCluster::lpush", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "rpush", "RedisCluster::rpush", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "lpop", "RedisCluster::lpop", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "rpop", "RedisCluster::rpop", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "blpop", "RedisCluster::blpop", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "brpop", "RedisCluster::brpop", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "llen", "RedisCluster::llen", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "lrange", "RedisCluster::lrange", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "lindex", "RedisCluster::lindex", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "lrem", "RedisCluster::lrem", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "ltrim", "RedisCluster::ltrim", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "sadd", "RedisCluster::sadd", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "srem", "RedisCluster::srem", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "smembers", "RedisCluster::smembers", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "sismember", "RedisCluster::sismember", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "scard", "RedisCluster::scard", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "spop", "RedisCluster::spop", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "srandmember", "RedisCluster::srandmember", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "sunion", "RedisCluster::sunion", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "sinter", "RedisCluster::sinter", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "sdiff", "RedisCluster::sdiff", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "zadd", "RedisCluster::zadd", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "zrem", "RedisCluster::zrem", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "zrange", "RedisCluster::zrange", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "zrevrange", "RedisCluster::zrevrange", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "zrangebyscore", "RedisCluster::zrangebyscore", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "zrevrangebyscore", "RedisCluster::zrevrangebyscore", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "zscore", "RedisCluster::zscore", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "zincrby", "RedisCluster::zincrby", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "zcard", "RedisCluster::zcard", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "zcount", "RedisCluster::zcount", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "zrank", "RedisCluster::zrank", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "xadd", "RedisCluster::xadd", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "xread", "RedisCluster::xread", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "xreadgroup", "RedisCluster::xreadgroup", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "xack", "RedisCluster::xack", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "eval", "RedisCluster::eval", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "evalsha", "RedisCluster::evalsha", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "publish", "RedisCluster::publish", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "keys", "RedisCluster::keys", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "scan", "RedisCluster::scan", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "hscan", "RedisCluster::hscan", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "sscan", "RedisCluster::sscan", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "zscan", "RedisCluster::zscan", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "exec", "RedisCluster::exec", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "flushdb", "RedisCluster::flushdb", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "flushall", "RedisCluster::flushall", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "info", "RedisCluster::info", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"rediscluster", "ping", "RedisCluster::ping", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "get", "Memcached::get", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "getmulti", "Memcached::getmulti", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "getbykey", "Memcached::getbykey", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "set", "Memcached::set", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "setmulti", "Memcached::setmulti", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "setbykey", "Memcached::setbykey", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "add", "Memcached::add", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "replace", "Memcached::replace", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "delete", "Memcached::delete", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "deletemulti", "Memcached::deletemulti", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "increment", "Memcached::increment", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "decrement", "Memcached::decrement", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "touch", "Memcached::touch", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "append", "Memcached::append", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "prepend", "Memcached::prepend", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "cas", "Memcached::cas", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "getdelayed", "Memcached::getdelayed", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "fetch", "Memcached::fetch", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "fetchall", "Memcached::fetchall", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "flush", "Memcached::flush", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"amqpexchange", "publish", "AMQPExchange::publish", IO_QUEUE, ROLE_CALL, LABEL_COMMAND, 1},
    {"amqpqueue",    "get", "AMQPQueue::get", IO_QUEUE, ROLE_CALL, LABEL_COMMAND, 9},
    {"amqpqueue",    "consume", "AMQPQueue::consume", IO_QUEUE, ROLE_CALL, LABEL_COMMAND, 9},
    {"amqpqueue",    "ack", "AMQPQueue::ack", IO_QUEUE, ROLE_CALL, LABEL_COMMAND, 9},
    {"amqpqueue",    "nack", "AMQPQueue::nack", IO_QUEUE, ROLE_CALL, LABEL_COMMAND, 9},
    {NULL,           "proc_open", "proc_open", IO_EXEC, ROLE_CALL, LABEL_ARG, 0},
    {NULL,           "shell_exec", "shell_exec", IO_EXEC, ROLE_CALL, LABEL_ARG, 0},
    {NULL,           "exec", "exec", IO_EXEC, ROLE_CALL, LABEL_ARG, 0},
    {NULL,           "system", "system", IO_EXEC, ROLE_CALL, LABEL_ARG, 0},
    {NULL,           "passthru", "passthru", IO_EXEC, ROLE_CALL, LABEL_ARG, 0},
    {NULL,           "popen", "popen", IO_EXEC, ROLE_CALL, LABEL_ARG, 0},
    {NULL,           "sleep", "sleep", IO_SLEEP, ROLE_CALL, LABEL_CALL, 0},
    {NULL,           "usleep", "usleep", IO_SLEEP, ROLE_CALL, LABEL_CALL, 0},
    {NULL,           "time_nanosleep", "time_nanosleep", IO_SLEEP, ROLE_CALL, LABEL_CALL, 0},
    {NULL,           "time_sleep_until", "time_sleep_until", IO_SLEEP, ROLE_CALL, LABEL_CALL, 0},
};

static bool name_is(const zend_string *s, const char *lowercase)
{
    size_t len = strlen(lowercase);
    return ZSTR_LEN(s) == len && zend_binary_strcasecmp(ZSTR_VAL(s), len, lowercase, len) == 0;
}

const watch *nebula_watch_of(const zend_function *func)
{
    if (!func || func->type != ZEND_INTERNAL_FUNCTION || !func->common.function_name) {
        return NULL;
    }
    const zend_class_entry *scope = func->common.scope;
    for (size_t i = 0; i < NEBULA_WATCH_COUNT; i++) {
        const watch *w = &nebula_watches[i];
        if ((w->scope == NULL) != (scope == NULL)) {
            continue;
        }
        if (scope && !name_is(scope->name, w->scope)) {
            continue;
        }
        if (name_is(func->common.function_name, w->name)) {
            return w;
        }
    }
    return NULL;
}

static zend_string *string_arg(zend_execute_data *ex, uint32_t index)
{
    if (index >= ZEND_CALL_NUM_ARGS(ex)) {
        return NULL;
    }
    zval *arg = ZEND_CALL_ARG(ex, index + 1);
    ZVAL_DEREF(arg);
    if (Z_TYPE_P(arg) != IS_STRING) {
        return NULL;
    }
    size_t len = Z_STRLEN_P(arg) > NEBULA_MAX_LABEL ? NEBULA_MAX_LABEL : Z_STRLEN_P(arg);
    return zend_string_init(Z_STRVAL_P(arg), len, 0);
}

zend_string *nebula_watch_label(zend_execute_data *ex, const watch *w)
{
    switch (w->label) {
    case LABEL_ARG:
        return string_arg(ex, w->arg);
    case LABEL_ARG_FROM_END: {
        uint32_t count = ZEND_CALL_NUM_ARGS(ex);
        return count > w->arg ? string_arg(ex, count - 1 - w->arg) : NULL;
    }
    case LABEL_QUERY_STRING: {
        if (Z_TYPE(ex->This) != IS_OBJECT) {
            return NULL;
        }
        zval rv;
        zval *query = zend_read_property(Z_OBJCE(ex->This), Z_OBJ(ex->This), "queryString", sizeof("queryString") - 1, 1, &rv);
        if (!query || Z_TYPE_P(query) != IS_STRING) {
            return NULL;
        }
        size_t len = Z_STRLEN_P(query) > NEBULA_MAX_LABEL ? NEBULA_MAX_LABEL : Z_STRLEN_P(query);
        return zend_string_init(Z_STRVAL_P(query), len, 0);
    }
    case LABEL_COMMAND: {
        char command[64];
        size_t len = 0;
        for (const char *c = w->name; *c && len < sizeof(command) - 1; c++) {
            command[len++] = (char)toupper((unsigned char)*c);
        }
        zend_string *key = string_arg(ex, w->arg);
        zend_string *label = zend_string_alloc(len + (key ? 1 + ZSTR_LEN(key) : 0), 0);
        memcpy(ZSTR_VAL(label), command, len);
        if (key) {
            ZSTR_VAL(label)[len] = ' ';
            memcpy(ZSTR_VAL(label) + len + 1, ZSTR_VAL(key), ZSTR_LEN(key));
            zend_string_release(key);
        }
        ZSTR_VAL(label)[ZSTR_LEN(label)] = '\0';
        return label;
    }
    case LABEL_CALL: {
        zval *arg = ZEND_CALL_NUM_ARGS(ex) > 0 ? ZEND_CALL_ARG(ex, 1) : NULL;
        if (arg && (Z_TYPE_P(arg) == IS_LONG || Z_TYPE_P(arg) == IS_DOUBLE)) {
            return Z_TYPE_P(arg) == IS_LONG ? zend_strpprintf(0, "%s(" ZEND_LONG_FMT ")", w->name, Z_LVAL_P(arg))
                                            : zend_strpprintf(0, "%s(%.3F)", w->name, Z_DVAL_P(arg));
        }
        return zend_string_init(w->name, strlen(w->name), 0);
    }
    default:
        return NULL;
    }
}

zend_string *nebula_curl_url(zval *handle, uint16_t *status)
{
    *status = 0;
    if (Z_TYPE_P(handle) != IS_OBJECT || EG(exception)) {
        return NULL;
    }
    zval function, info;
    ZVAL_STRINGL(&function, "curl_getinfo", sizeof("curl_getinfo") - 1);
    zend_string *url = NULL;
    if (call_user_function(NULL, NULL, &function, &info, 1, handle) == SUCCESS && Z_TYPE(info) == IS_ARRAY) {
        zval *value = zend_hash_str_find(Z_ARRVAL(info), "url", sizeof("url") - 1);
        if (value && Z_TYPE_P(value) == IS_STRING) {
            url = zend_string_copy(Z_STR_P(value));
        }
        value = zend_hash_str_find(Z_ARRVAL(info), "http_code", sizeof("http_code") - 1);
        if (value && Z_TYPE_P(value) == IS_LONG) {
            /* 0: no response at all (refused, timed out), reported like any failed call. */
            *status = Z_LVAL_P(value) > 0 ? (uint16_t)Z_LVAL_P(value) : 1;
        }
    }
    zval_ptr_dtor(&info);
    zval_ptr_dtor(&function);
    return url;
}

bool nebula_is_http_url(const zend_string *s)
{
    return (ZSTR_LEN(s) >= 7 && zend_binary_strncasecmp(ZSTR_VAL(s), ZSTR_LEN(s), "http://", 7, 7) == 0) ||
           (ZSTR_LEN(s) >= 8 && zend_binary_strncasecmp(ZSTR_VAL(s), ZSTR_LEN(s), "https://", 8, 8) == 0);
}

nebula_watch_slot nebula_watch_index[NEBULA_WATCH_INDEX_SIZE];
_Static_assert(NEBULA_WATCH_COUNT * 2 <= NEBULA_WATCH_INDEX_SIZE, "the index must stay at most half full");

void nebula_watch_index_add(const zend_internal_function *fn, size_t watch)
{
    size_t i = nebula_watch_hash(fn->function_name, fn->scope);
    while (nebula_watch_index[i].watch != 0) {
        i = (i + 1) & (NEBULA_WATCH_INDEX_SIZE - 1);
    }
    nebula_watch_index[i] = (nebula_watch_slot){fn->function_name, fn->scope, (uint16_t)(watch + 1)};
}

zend_internal_function *nebula_watch_find(const watch *w)
{
    const HashTable *table = CG(function_table);
    if (w->scope) {
        zend_class_entry *ce = zend_hash_str_find_ptr(CG(class_table), w->scope, strlen(w->scope));
        if (!ce || ce->type != ZEND_INTERNAL_CLASS) {
            return NULL;
        }
        table = &ce->function_table;
    }
    zend_function *fn = zend_hash_str_find_ptr(table, w->name, strlen(w->name));
    return fn && fn->type == ZEND_INTERNAL_FUNCTION ? &fn->internal_function : NULL;
}
