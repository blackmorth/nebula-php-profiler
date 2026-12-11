<?php

declare(strict_types=1);

namespace Nebula\HttpClient;

use Psr\Http\Message\RequestInterface;

/**
 * Guzzle: calls to the given hosts made by a profiled request are profiled too, linked to it.
 *
 *     $stack->push(GuzzleMiddleware::propagate(['api.internal', '*.svc.cluster.local']));
 *     Http::globalRequestMiddleware(GuzzleMiddleware::addHeaders([...])); // Laravel's Http client
 */
final class GuzzleMiddleware
{
    /**
     * A handler middleware, for HandlerStack::push().
     *
     * @param list<string> $hosts see PropagationHosts
     */
    public static function propagate(array $hosts): callable
    {
        $addHeaders = self::addHeaders($hosts);

        return static fn (callable $handler): callable =>
            static fn (RequestInterface $request, array $options) => $handler($addHeaders($request), $options);
    }

    /**
     * The request with the headers added, for request middleware (Laravel's Http::globalRequestMiddleware()).
     *
     * @param list<string> $hosts see PropagationHosts
     *
     * @return callable(RequestInterface): RequestInterface
     */
    public static function addHeaders(array $hosts): callable
    {
        $allowed = new PropagationHosts($hosts);

        return static function (RequestInterface $request) use ($allowed): RequestInterface {
            foreach ($allowed->headersFor((string) $request->getUri()) as $name => $value) {
                $request = $request->withHeader($name, $value);
            }

            return $request;
        };
    }
}
