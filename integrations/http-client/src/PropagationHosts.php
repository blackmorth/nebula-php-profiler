<?php

declare(strict_types=1);

namespace Nebula\HttpClient;

/**
 * The hosts that receive nebula_propagation_headers(): your own services, never a third party, since the headers
 * carry nebula.trigger_key. "api.internal" is that host, "*.internal" any host under it.
 */
final class PropagationHosts
{
    /** @var list<string> */
    private readonly array $hosts;

    /** @param list<string> $hosts */
    public function __construct(array $hosts)
    {
        $this->hosts = array_map(strtolower(...), $hosts);
    }

    /**
     * The headers to add to a call to $url: empty when nothing is profiled, when the extension is not loaded, or
     * when the host is not one of ours.
     *
     * @return array<string, string>
     */
    public function headersFor(string $url): array
    {
        if (!\function_exists('nebula_propagation_headers')) {
            return [];
        }
        $host = parse_url($url, \PHP_URL_HOST);
        if (!\is_string($host) || !$this->allows(strtolower($host))) {
            return [];
        }

        return nebula_propagation_headers();
    }

    private function allows(string $host): bool
    {
        foreach ($this->hosts as $allowed) {
            if ($host === $allowed || (str_starts_with($allowed, '*.') && str_ends_with($host, substr($allowed, 1)))) {
                return true;
            }
        }

        return false;
    }
}
