<?php

declare(strict_types=1);

namespace Nebula\Laravel;

use DebugBar\DataCollector\DataCollector;
use DebugBar\DataCollector\Renderable;

/**
 * Adds a "Nebula" tab to Laravel Debugbar (php-debugbar), linking to the Nebula profile of the same request.
 *
 *     app('debugbar')->addCollector(new \Nebula\Laravel\NebulaCollector(env('NEBULA_UI_URL')));
 */
final class NebulaCollector extends DataCollector implements Renderable
{
    public function __construct(private readonly ?string $interfaceUrl = null)
    {
    }

    /** @return array{profile: string} */
    public function collect(): array
    {
        $requestId = \function_exists('nebula_request_id') ? nebula_request_id() : null;
        if ($requestId === null) {
            $text = \extension_loaded('nebula')
                ? 'Not profiled: send X-Nebula-Profile, or use the bookmarklet of the Nebula interface.'
                : 'The nebula extension is not loaded.';

            return ['profile' => htmlspecialchars($text)];
        }
        if (!$this->interfaceUrl) {
            return ['profile' => htmlspecialchars($requestId . ' (set NEBULA_UI_URL for a link)')];
        }
        $url = rtrim($this->interfaceUrl, '/') . '/#flame&request=' . rawurlencode($requestId) . '&hot';

        return ['profile' => '<a href="' . htmlspecialchars($url) . '" target="_blank" rel="noopener">Open profile ' . htmlspecialchars($requestId) . '</a>'];
    }

    public function getName(): string
    {
        return 'nebula';
    }

    /** @return array<string, array<string, string>> */
    public function getWidgets(): array
    {
        return [
            'nebula' => [
                'icon' => 'tachometer',
                'widget' => 'PhpDebugBar.Widgets.HtmlVariableListWidget',
                'map' => 'nebula',
                'default' => '{}',
            ],
        ];
    }
}
