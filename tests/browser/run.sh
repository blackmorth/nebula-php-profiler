#!/bin/sh
# End-to-end test of the browser extension (browser/): Chromium loads the package made for Chrome, PHP 8.5 with the probe serves
# tests/browser/site, the agent built from the tree records. Three runs: no trigger key, a key with the base64
# characters + / =, and an agent behind -ui-password. Needs Docker, Go, Node and Playwright with Chromium
# (PLAYWRIGHT: where to require it from, when not installed globally).
set -e
root=$(cd "$(dirname "$0")/../.." && pwd)
probe=$root/dist/probe/nebula-php8.5-$(uname -m).so
[ -f "$probe" ] || make -C "$root" probe PHP=8.5
work=$(mktemp -d)
(cd "$root/agent" && go build -o "$work/agent" ./cmd/nebula-agent)
"$root/packaging/chrome-extension.sh" "$work/extension"

run() { # run KEY PASSWORD
	rm -f "$work/nebula.sock"
	NEBULA_UI_PASSWORD="$2" "$work/agent" -socket "$work/nebula.sock" -listen 127.0.0.1:8094 >"$work/agent.log" 2>&1 &
	agent=$!
	until [ -S "$work/nebula.sock" ]; do sleep 0.1; done
	# The key goes through an ini file: php -d cuts a value at its "=".
	printf 'nebula.trigger_key = "%s"\n' "$1" >"$work/key.ini"
	docker run -d --rm --name nebula-browser-test -p 127.0.0.1:8095:80 \
		-v "$root/tests/browser/site:/site:ro" -v "$work:/run/nebula" -v "$probe:/opt/nebula.so:ro" \
		-v "$work/key.ini:/usr/local/etc/php/conf.d/key.ini:ro" php:8.5-cli \
		php -d extension=/opt/nebula.so -d nebula.socket_path=/run/nebula/nebula.sock -S 0.0.0.0:80 -t /site >/dev/null
	until curl -s -o /dev/null http://127.0.0.1:8095/api.php; do sleep 0.2; done
	status=0
	EXTENSION="$work/extension" KEY="$1" PW="$2" node "$root/tests/browser/extension-test.mjs" || status=$?
	docker stop nebula-browser-test >/dev/null
	kill $agent
	wait $agent 2>/dev/null || true
	return $status
}

trap 'docker stop nebula-browser-test >/dev/null 2>&1 || true; rm -rf "$work"' EXIT
echo "== no trigger key"; run "" ""
echo "== trigger key s3cr+t/k="; run "s3cr+t/k=" ""
echo "== agent password"; run "" "pass word"
