#!/bin/sh
# Starts what the GitHub Action needs in a job: the agent built from the tree on 127.0.0.1:8082 and PHP 8.5 with
# the probe serving site.php on 127.0.0.1:8095. Stop them with: docker stop nebula-action-test; kill $(cat <dir>/agent.pid)
# Usage: tests/github-action/start.sh DIR [AGENT_ADDRESS]
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$1
probe=$root/dist/probe/nebula-php8.5-$(uname -m).so
[ -f "$probe" ] || make -C "$root" probe PHP=8.5
(cd "$root/agent" && go build -o "$work/agent" ./cmd/nebula-agent)
"$work/agent" -socket "$work/nebula.sock" -listen "${2:-127.0.0.1:8082}" >"$work/agent.log" 2>&1 &
echo $! >"$work/agent.pid"
until [ -S "$work/nebula.sock" ]; do sleep 0.1; done
printf 'extension=/opt/nebula.so\nnebula.socket_path=/work/nebula.sock\nnebula.trigger_key=secret\n' >"$work/nebula.ini"
docker run -d --rm --name nebula-action-test -p 127.0.0.1:8095:8095 -v "$work:/work" -v "$root/tests/github-action:/test:ro" \
	-v "$probe:/opt/nebula.so:ro" -v "$work/nebula.ini:/usr/local/etc/php/conf.d/nebula.ini:ro" php:8.5-cli \
	php -S 0.0.0.0:8095 /test/site.php >/dev/null
tries=0
until curl -s -o /dev/null http://127.0.0.1:8095/; do
	tries=$((tries + 1)); [ $tries -lt 100 ] || { echo "the site did not start"; exit 1; }; sleep 0.2
done
