#!/bin/sh
# Runs inside a php:<version>-fpm container: builds the probe, starts the agent, profiles workload.php.
# Usage: tests/integration/run.sh (from the repository).
set -eu
cp -r /src/probe /tmp/probe
cd /tmp/probe
phpize >/dev/null
./configure --enable-nebula >/dev/null
# GCC's static analyzer: its findings are warnings, and a warning fails the build.
make -j"$(nproc)" CFLAGS="-g -O2 -fanalyzer" >/dev/null 2>make.log || { cat make.log; exit 1; }
if grep -E 'warning:' make.log; then echo "the probe must build without warnings, the static analyzer's included"; exit 1; fi
docker-php-ext-install pcntl >/dev/null 2>&1 # for the fork test of cli-check.sh

/agent -socket /tmp/nebula.sock -listen 127.0.0.1:8082 &
agent=$!
trap 'kill $agent' EXIT
sleep 0.5

echo "PHP $(php -r 'echo PHP_VERSION;')"
NEBULA_PROFILE=1 php -d extension=/tmp/probe/modules/nebula.so -d nebula.socket_path=/tmp/nebula.sock -d nebula.call_stats=1 /src/tests/integration/workload.php
# A request without the trigger must not be profiled.
php -d extension=/tmp/probe/modules/nebula.so -d nebula.socket_path=/tmp/nebula.sock /src/tests/integration/workload.php
sleep 0.3
php /src/tests/integration/check.php
sh /src/tests/integration/cli-check.sh
sh /src/tests/integration/io-check.sh
sh /src/tests/integration/features-check.sh
sh /src/tests/integration/web-check.sh
sh /src/tests/integration/fpm-check.sh
