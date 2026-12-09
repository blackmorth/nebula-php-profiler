<?php
// Pages served by FrankenPHP, in classic mode (this file) and in worker mode (worker.php).

function pageAlpha(): void
{
    $sum = 0;
    for ($i = 0; $i < 400000; $i++) {
        $sum += $i % 7;
    }
    usleep(15000);
    // Two file reads per request: their events must land in this request's profile, and only there.
    file_get_contents(__FILE__);
    file_get_contents(__FILE__);
    echo "alpha $sum\n";
}

function pageBeta(): void
{
    usleep(25000);
    http_response_code(201);
    echo "beta\n";
}

function route(string $uri): void
{
    match (parse_url($uri, PHP_URL_PATH)) {
        '/beta' => pageBeta(),
        default => pageAlpha(),
    };
}

if (!function_exists('frankenphp_handle_request') || !isset($_SERVER['FRANKENPHP_WORKER'])) {
    route($_SERVER['REQUEST_URI']);
}
