#!/bin/sh
# End-to-end test with FrankenPHP (thread-safe PHP, classic and worker mode): tests/integration/frankenphp/run.sh [8.3 8.4 8.5]
set -eu
root=$(cd "$(dirname "$0")/../../.." && pwd)
versions=${*:-8.3 8.4 8.5}
agent=$(mktemp -d)/nebula-agent
(cd "$root/agent" && CGO_ENABLED=0 go build -o "$agent" ./cmd/nebula-agent)
for v in $versions; do
    echo "== FrankenPHP, PHP $v"
    docker run --rm --entrypoint sh -v "$root:/src:ro" -v "$agent:/agent:ro" "dunglas/frankenphp:1-php$v" /src/tests/integration/frankenphp/check.sh
done
