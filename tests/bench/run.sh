#!/bin/sh
# Overhead of the probe: tests/bench/run.sh [php version, default 8.4]
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd)
agent=$(mktemp -d)/nebula-agent
(cd "$root/agent" && CGO_ENABLED=0 go build -o "$agent" ./cmd/nebula-agent)
docker run --rm -v "$root:/src:ro" -v "$agent:/agent:ro" "php:${1:-8.4}-fpm" sh /src/tests/bench/in-container.sh
