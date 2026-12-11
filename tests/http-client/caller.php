<?php
// The calling request, profiled: the same service through Guzzle, Symfony HttpClient, and a host not allowed.
require '/work/vendor/autoload.php';

use GuzzleHttp\Client;
use GuzzleHttp\HandlerStack;
use Nebula\HttpClient\GuzzleMiddleware;
use Nebula\HttpClient\PropagatingHttpClient;
use Symfony\Component\HttpClient\HttpClient;

$hosts = ['127.0.0.1'];
$stack = HandlerStack::create();
$stack->push(GuzzleMiddleware::propagate($hosts));
$guzzle = new Client(['handler' => $stack]);
$symfony = new PropagatingHttpClient(HttpClient::create(), $hosts);

echo json_encode([
    'id' => nebula_request_id(),
    'guzzle' => json_decode((string) $guzzle->get('http://127.0.0.1:8095/guzzle')->getBody(), true),
    'symfony' => $symfony->request('GET', 'http://127.0.0.1:8095/symfony')->toArray(),
    'symfony_base_uri' => $symfony->request('GET', '/base', ['base_uri' => 'http://127.0.0.1:8095'])->toArray(),
    'other_host' => json_decode((string) $guzzle->get('http://localhost:8095/other')->getBody(), true),
]);
