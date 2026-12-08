#!/bin/sh
# PHP-FPM with several workers: the header trigger through FastCGI and request ids unique across workers.
set -eu
[ -x "$(command -v php-fpm)" ] || { echo "  skip (no php-fpm in this image)"; exit 0; }
cat > /tmp/fpm.conf <<CONF
[global]
error_log = /tmp/fpm.log
daemonize = no
[www]
listen = 127.0.0.1:9000
pm = static
pm.max_children = 4
user = root
group = root
CONF
php -r 'file_get_contents("http://127.0.0.1:8082/api/reset", false, stream_context_create(["http" => ["method" => "POST"]]));'
# Loaded like a conf.d file would; php_admin_value cannot set the INI of an extension it loads itself.
php-fpm -R -y /tmp/fpm.conf -d extension=/tmp/probe/modules/nebula.so -d nebula.socket_path=/tmp/nebula.sock &
fpm=$!
sleep 1
clients=""
for i in 1 2 3 4 5 6 7 8; do
    php /src/tests/integration/fcgi.php 127.0.0.1:9000 /src/tests/integration/web.php 1 >/dev/null &
    clients="$clients $!"
done
wait $clients
php /src/tests/integration/fcgi.php 127.0.0.1:9000 /src/tests/integration/web.php >/dev/null
sleep 0.5
kill $fpm; wait $fpm 2>/dev/null || true
php -r '
$r = json_decode(file_get_contents("http://127.0.0.1:8082/api/requests"), true);
$ids = array_unique(array_column($r, "id"));
$pids = array_unique(array_column($r, "pid"));
$ok = count($r) === 8 && count($ids) === 8 && count($pids) > 1 && $r[0]["sapi"] === "fpm-fcgi" && $r[0]["endpoint"] === "GET /shop/items";
printf("  %s 8 FastCGI requests profiled from %d workers, %d distinct ids, sapi %s, endpoint %s\n",
    $ok ? "ok  " : "FAIL", count($pids), count($ids), $r[0]["sapi"] ?? "?", $r[0]["endpoint"] ?? "?");
exit($ok ? 0 : 1);'
