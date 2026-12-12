#!/bin/sh
# Redis, Memcached and AMQP commands, against real servers: tests/integration/cache/run.sh [8.5]
# The cache watches of the probe are tested nowhere else: the PHP images have none of these extensions.
set -eu
root=$(cd "$(dirname "$0")/../../.." && pwd)
version=${1:-8.5}
agent=$(mktemp -d)/nebula-agent
(cd "$root/agent" && CGO_ENABLED=0 go build -o "$agent" ./cmd/nebula-agent)
name=nebula-cache-redis-$$
# On the default network, by their address: a network of their own would cut the PHP container off from PECL here.
docker run -d --rm --name "$name" redis:7-alpine >/dev/null
# A cluster of one node that holds every slot: enough for RedisCluster.
docker run -d --rm --name "$name-cluster" redis:7-alpine redis-server --cluster-enabled yes >/dev/null
docker run -d --rm --name "$name-memcached" memcached:1-alpine >/dev/null
docker run -d --rm --name "$name-rabbitmq" rabbitmq:4-alpine >/dev/null
trap 'docker rm -f "$name" "$name-cluster" "$name-memcached" "$name-rabbitmq" >/dev/null 2>&1' EXIT
address() { docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$1"; }
sleep 1
# A node alone does not know its address, and would tell clients to reach its slots at "".
docker exec "$name-cluster" redis-cli config set cluster-announce-ip "$(address "$name-cluster")" >/dev/null
docker exec "$name-cluster" redis-cli cluster addslotsrange 0 16383 >/dev/null
until docker exec "$name-cluster" redis-cli cluster info | grep -q 'cluster_state:ok'; do sleep 0.2; done
until docker exec "$name-rabbitmq" rabbitmq-diagnostics -q check_port_connectivity >/dev/null 2>&1; do sleep 1; done
echo "== Redis, Memcached and RabbitMQ, PHP $version"
docker run --rm -e REDIS_HOST="$(address "$name")" -e REDIS_CLUSTER="$(address "$name-cluster"):6379" \
    -e MEMCACHED_HOST="$(address "$name-memcached")" -e AMQP_HOST="$(address "$name-rabbitmq")" \
    -v "$root:/src:ro" -v "$agent:/agent:ro" "php:$version-cli" sh /src/tests/integration/cache/check.sh
