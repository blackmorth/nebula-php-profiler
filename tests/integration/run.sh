#!/bin/sh
# End-to-end test against real PHP versions (official php-fpm images, which also ship the CLI): tests/integration/run.sh [8.2 8.3 8.4 8.5]
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd)
versions=${*:-8.2 8.3 8.4 8.5}
agent=$(mktemp -d)/nebula-agent
(cd "$root/agent" && CGO_ENABLED=0 go build -o "$agent" ./cmd/nebula-agent && CGO_ENABLED=0 go build -o "$(dirname "$agent")/nebula" ./cmd/nebula)
for v in $versions; do
    echo "== PHP $v"
    docker run --rm -v "$root:/src:ro" -v "$agent:/agent:ro" -v "$(dirname "$agent")/nebula:/nebula:ro" "php:$v-fpm" sh /src/tests/integration/in-container.sh
done
