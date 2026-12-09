<?php
// FrankenPHP worker: one run of this script serves request after request.
require __DIR__ . '/index.php';

while (frankenphp_handle_request(static fn () => route($_SERVER['REQUEST_URI']))) {
    gc_collect_cycles();
}
