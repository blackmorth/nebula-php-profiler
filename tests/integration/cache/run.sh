#!/bin/sh
# Redis commands through phpredis, against a real Redis server: tests/integration/cache/run.sh [8.5]
# The 86 Redis watches of the probe are tested nowhere else: the PHP images have no phpredis.
set -eu
root=$(cd "$(dirname "$0")/../../.." && pwd)
version=${1:-8.5}
agent=$(mktemp -d)/nebula-agent
(cd "$root/agent" && CGO_ENABLED=0 go build -o "$agent" ./cmd/nebula-agent)
name=nebula-cache-redis-$$
# On the default network, by its address: a network of its own would cut the PHP container off from PECL here.
docker run -d --rm --name "$name" redis:7-alpine >/dev/null
trap 'docker rm -f "$name" >/dev/null 2>&1' EXIT
host=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$name")
echo "== Redis, PHP $version"
docker run --rm -e REDIS_HOST="$host" -v "$root:/src:ro" -v "$agent:/agent:ro" "php:$version-cli" sh /src/tests/integration/cache/check.sh
