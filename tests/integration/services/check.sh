#!/bin/sh
# Runs inside a php:<version>-cli container next to the servers: builds the extensions and the probe, then checks
# that each client's calls are recorded as events, named and grouped.
set -eu
# Without igbinary, lzf or zstd: no library to install, the extension alone.
# PECL sometimes answers that it has no release: three tries.
pecl_install() {
    for try in 1 2 3; do
        printf '\n\n\n\n\n\n\n\n\n\n\n\n' | pecl install "$1" >/tmp/pecl.log 2>&1 && return
        [ "$try" = 3 ] && { tail -20 /tmp/pecl.log; exit 1; }
        sleep 5
    done
}
pecl_install redis
apt-get update >/dev/null && apt-get install -y --no-install-recommends libmemcached-dev zlib1g-dev librabbitmq-dev libpq-dev >/dev/null 2>&1
docker-php-ext-install pgsql pdo_pgsql mysqli >/dev/null 2>&1
pecl_install memcached
pecl_install amqp
cp -r /src/probe /tmp/probe && cd /tmp/probe
phpize >/dev/null && ./configure --enable-nebula >/dev/null && make -j"$(nproc)" >/dev/null 2>&1
cd /
php_nebula="php -d extension=redis -d extension=memcached -d extension=amqp -d extension=/tmp/probe/modules/nebula.so -d nebula.socket_path=/tmp/nebula.sock"

/agent -socket /tmp/nebula.sock -listen 127.0.0.1:8082 >/dev/null 2>&1 &
agent=$!
trap 'kill $agent' EXIT
sleep 0.5

fail=0
expect() { if [ "$2" = "$3" ]; then echo "  ok   $1"; else echo "  FAIL $1 (got $2, want $3)"; fail=1; fi; }
NEBULA_PROFILE=1 $php_nebula /src/tests/integration/services/redis.php
sleep 0.3
io=$(php -r 'echo file_get_contents("http://127.0.0.1:8082/api/io");')
group() { printf '%s' "$io" | php -r '
    $io = json_decode(stream_get_contents(STDIN), true);
    foreach ($io["groups"] as $g) { if ($g["fingerprint"] === $argv[1]) { echo $g[$argv[2]] === true ? "true" : $g[$argv[2]]; } }' "$1" "$2"; }
expect "a Redis command is a cache event named by command and key" "$(group 'SET session:?' count)" 1
expect "the same command on other keys is one group, its loop flagged" "$(group 'GET product:?' count) $(group 'GET product:?' repeated)" "6 true"
expect "the loop is charged to the application code" "$(group 'GET product:?' origin)" 'App\Catalog::prices'
expect "other commands are recorded too" "$(group 'HSET cart:?' count) $(group 'DEL session:?' count)" "1 1"
total=$(printf '%s' "$io" | php -r '$t = array_column(json_decode(stream_get_contents(STDIN), true)["totals"], "count", "kind"); echo $t["cache"] ?? 0;')
expect "every command is counted" "$total" 9

php -r 'file_get_contents("http://127.0.0.1:8082/api/reset", false, stream_context_create(["http" => ["method" => "POST", "header" => "X-Nebula-Action: reset"]]));'
NEBULA_PROFILE=1 $php_nebula /src/tests/integration/services/redis-cluster.php
sleep 0.3
io=$(php -r 'echo file_get_contents("http://127.0.0.1:8082/api/io");')
expect "RedisCluster commands are recorded the same way" "$(group 'SET order:?' count) $(group 'GET order:?' count)" "1 1"

php -r 'file_get_contents("http://127.0.0.1:8082/api/reset", false, stream_context_create(["http" => ["method" => "POST", "header" => "X-Nebula-Action: reset"]]));'
NEBULA_PROFILE=1 $php_nebula /src/tests/integration/services/memcached.php
sleep 0.3
io=$(php -r 'echo file_get_contents("http://127.0.0.1:8082/api/io");')
expect "Memcached commands are recorded, the loop flagged" "$(group 'SET basket:?' count) $(group 'GET price:?' count) $(group 'GET price:?' repeated)" "1 5 true"

php -r 'file_get_contents("http://127.0.0.1:8082/api/reset", false, stream_context_create(["http" => ["method" => "POST", "header" => "X-Nebula-Action: reset"]]));'
NEBULA_PROFILE=1 $php_nebula /src/tests/integration/services/amqp.php
sleep 0.3
io=$(php -r 'echo file_get_contents("http://127.0.0.1:8082/api/io");')
expect "AMQP messages are queue events: published by routing key, fetched, acknowledged" \
    "$(group 'PUBLISH order.created' count) $(group 'GET' count) $(group 'ACK' count)" "3 1 1"

php -r 'file_get_contents("http://127.0.0.1:8082/api/reset", false, stream_context_create(["http" => ["method" => "POST", "header" => "X-Nebula-Action: reset"]]));'
NEBULA_PROFILE=1 $php_nebula /src/tests/integration/services/databases.php
sleep 0.3
io=$(php -r 'echo file_get_contents("http://127.0.0.1:8082/api/io");')
expect "PostgreSQL through PDO (Pdo\\Pgsql on PHP 8.4+): query and prepared statement" \
    "$(group 'SELECT ? AS pdo_query' count) $(group 'SELECT $? AS pdo_prepared' count)" "1 1"
expect "PostgreSQL through pgsql: pg_query, pg_query_params" "$(group 'SELECT ? AS pg_query' count) $(group 'SELECT $? AS pg_query_params' count)" "1 1"
expect "MariaDB through mysqli: query, the procedural form, execute_query" \
    "$(group 'SELECT ? AS mysqli_query' count) $(group 'SELECT ? AS mysqli_procedural' count) $(group 'SELECT ? AS mysqli_execute_query' count)" "1 1 1"
expect "a prepared mysqli statement's executions show its SQL" \
    "$(group 'SELECT ? AS mysqli_prepared' count) $(group 'SELECT ? AS mysqli_prepared_procedural' count)" "3 1"
exit $fail
