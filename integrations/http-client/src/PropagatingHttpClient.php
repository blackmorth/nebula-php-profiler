<?php

declare(strict_types=1);

namespace Nebula\HttpClient;

use Symfony\Component\HttpClient\DecoratorTrait;
use Symfony\Contracts\HttpClient\HttpClientInterface;
use Symfony\Contracts\HttpClient\ResponseInterface;

/**
 * Symfony HttpClient decorator: calls to the given hosts made by a profiled request are profiled too, linked to it.
 *
 *     # config/services.yaml
 *     Nebula\HttpClient\PropagatingHttpClient:
 *         decorates: http_client
 *         arguments: ['@.inner', ['api.internal', '*.svc.cluster.local']]
 */
final class PropagatingHttpClient implements HttpClientInterface
{
    use DecoratorTrait;

    private readonly PropagationHosts $allowed;

    /** @param list<string> $hosts see PropagationHosts */
    public function __construct(HttpClientInterface $client, array $hosts)
    {
        $this->client = $client;
        $this->allowed = new PropagationHosts($hosts);
    }

    public function request(string $method, string $url, array $options = []): ResponseInterface
    {
        // A relative URL goes to the base_uri's host.
        $target = parse_url($url, \PHP_URL_HOST) === null && isset($options['base_uri']) ? (string) $options['base_uri'] : $url;
        foreach ($this->allowed->headersFor($target) as $name => $value) {
            $options['headers'][$name] = $value;
        }

        return $this->client->request($method, $url, $options);
    }
}
