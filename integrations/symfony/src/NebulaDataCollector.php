<?php

declare(strict_types=1);

namespace Nebula\Symfony;

use Symfony\Bundle\FrameworkBundle\DataCollector\AbstractDataCollector;
use Symfony\Component\HttpFoundation\Request;
use Symfony\Component\HttpFoundation\Response;

/**
 * Records the id of the Nebula profile of the request, when the extension profiles it.
 */
final class NebulaDataCollector extends AbstractDataCollector
{
    public const NAME = 'nebula';

    public function __construct(private readonly ?string $interfaceUrl)
    {
    }

    public function collect(Request $request, Response $response, ?\Throwable $exception = null): void
    {
        $requestId = \function_exists('nebula_request_id') ? nebula_request_id() : null;
        $this->data = [
            'loaded' => \extension_loaded('nebula'),
            'request_id' => $requestId,
            'url' => $requestId !== null && $this->interfaceUrl
                ? rtrim($this->interfaceUrl, '/') . '/#flame&request=' . rawurlencode($requestId) . '&hot'
                : null,
        ];
    }

    public function getName(): string
    {
        return self::NAME; // the id of the data_collector tag; the default is the class name
    }

    public static function getTemplate(): ?string
    {
        return '@Nebula/collector.html.twig';
    }

    public function isLoaded(): bool
    {
        return $this->data['loaded'] ?? false;
    }

    public function getRequestId(): ?string
    {
        return $this->data['request_id'] ?? null;
    }

    public function getUrl(): ?string
    {
        return $this->data['url'] ?? null;
    }
}
