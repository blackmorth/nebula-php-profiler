#!/bin/sh
# Runs a profiled script (memcheck.php) under Valgrind, with PHP's allocator off so that every allocation is
# seen, on the NTS and ZTS builds, with an agent receiving. Any memory error or definite leak fails.
# Usage: tests/probe-unit/memcheck.sh [PHP version] (from the repository); needs Docker and Go.
set -eu
version=${1:-8.5}
root=$(pwd)
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
(cd agent && CGO_ENABLED=0 go build -o "$out/agent" ./cmd/nebula-agent)
for image in "php:$version-cli" "php:$version-zts"; do
  echo "== $image"
  docker run --rm -v "$root/probe:/src/probe:ro" -v "$root/tests/probe-unit:/src/tests:ro" -v "$out/agent:/agent:ro" "$image" sh -c '
    set -eu
    apt-get update -qq >/dev/null && apt-get install -y -qq valgrind >/dev/null 2>&1
    cp -r /src/probe /tmp/probe && cd /tmp/probe
    phpize >/dev/null && ./configure --enable-nebula >/dev/null && make -j"$(nproc)" CFLAGS="-g -O1" >/dev/null 2>&1
    /agent -socket /tmp/n.sock -listen 127.0.0.1:8082 >/tmp/agent.log 2>&1 &
    sleep 1
    USE_ZEND_ALLOC=0 NEBULA_PROFILE=1 valgrind --error-exitcode=1 --leak-check=full --errors-for-leak-kinds=definite \
      --show-leak-kinds=definite --num-callers=30 -q \
      php -n -d extension=/tmp/probe/modules/nebula.so -d nebula.call_stats=1 -d nebula.sample_interval_us=200 \
      -d nebula.socket_path=/tmp/n.sock /src/tests/memcheck.php
  '
done
