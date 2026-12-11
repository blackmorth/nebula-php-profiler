#!/bin/sh
# Profiles of the services a profiled request calls (integrations/http-client): PHP 8.5 with the probe serves
# service.php, caller.php (in the same container) calls it through Guzzle and Symfony HttpClient, the agent built from the tree links the
# profiles. Needs Docker (Composer runs in its image) and Go.
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd)
probe=$root/dist/probe/nebula-php8.5-$(uname -m).so
[ -f "$probe" ] || make -C "$root" probe PHP=8.5
work=$(mktemp -d)
trap 'docker stop nebula-http-client-test >/dev/null 2>&1 || true; [ -n "${agent:-}" ] && kill "$agent"; rm -rf "$work"' EXIT
cp "$root/tests/http-client/composer.json" "$work/"
docker run --rm -u "$(id -u):$(id -g)" -e COMPOSER_HOME=/tmp/composer -v "$work:/work" -v "$root:/src:ro" -w /work \
	composer:2 install --quiet --no-interaction --no-progress --ignore-platform-reqs
(cd "$root/agent" && go build -o "$work/agent" ./cmd/nebula-agent)
"$work/agent" -socket "$work/nebula.sock" -listen 127.0.0.1:8094 >"$work/agent.log" 2>&1 &
agent=$!
until [ -S "$work/nebula.sock" ]; do sleep 0.1; done
printf 'extension=/opt/nebula.so\nnebula.socket_path=/work/nebula.sock\nnebula.trigger_key = "k+y/9="\n' >"$work/nebula.ini"
docker run -d --rm --name nebula-http-client-test -p 127.0.0.1:8095:8095 -v "$work:/work" -v "$root/tests/http-client:/test:ro" \
	-v "$probe:/opt/nebula.so:ro" -v "$work/nebula.ini:/usr/local/etc/php/conf.d/nebula.ini:ro" php:8.5-cli \
	php -S 0.0.0.0:8095 /test/service.php >/dev/null
tries=0
until curl -s -o /dev/null http://127.0.0.1:8095/; do
	tries=$((tries + 1)); [ $tries -lt 100 ] || { echo "the service did not start"; exit 1; }; sleep 0.2
done

fail=0
expect() { if [ "$2" = "$3" ]; then echo "  ok   $1"; else echo "  FAIL $1 (got $2, want $3)"; fail=1; fi; }
json() { python3 -c 'import json, sys; d = json.load(sys.stdin); print(eval(sys.argv[1]))' "$1"; }
caller() { docker exec "$@" nebula-http-client-test php /test/caller.php; }

out=$(caller -e NEBULA_PROFILE=1)
parent=$(echo "$out" | json 'd["id"]')
expect "Guzzle passes the parent and the key" "$(echo "$out" | json 'd["guzzle"]["parent"] == d["id"] and d["guzzle"]["profile"]')" "k+y/9="
expect "the called service is profiled" "$(echo "$out" | json 'd["guzzle"]["id"] is not None and d["symfony"]["id"] is not None')" True
expect "Symfony HttpClient passes them" "$(echo "$out" | json 'd["symfony"]["parent"] == d["id"]')" True
expect "a relative URL goes by base_uri" "$(echo "$out" | json 'd["symfony_base_uri"]["parent"] == d["id"]')" True
expect "a host not allowed gets nothing" "$(echo "$out" | json '[d["other_host"]["parent"], d["other_host"]["id"]]')" "[None, None]"
sleep 0.5
expect "the agent links the called requests to their caller" \
	"$(curl -s http://127.0.0.1:8094/api/requests | json 'sorted(r["uri"] for r in d if r.get("parent") == "'"$parent"'")')" \
	"['/base', '/guzzle', '/symfony']"
out=$(caller)
expect "unprofiled, nothing is passed" "$(echo "$out" | json '[d["id"], d["guzzle"]["parent"], d["guzzle"]["id"]]')" "[None, None, None]"
exit $fail
