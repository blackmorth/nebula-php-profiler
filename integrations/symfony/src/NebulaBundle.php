<?php

declare(strict_types=1);

namespace Nebula\Symfony;

use Symfony\Component\DependencyInjection\ContainerBuilder;
use Symfony\Component\DependencyInjection\Definition;
use Symfony\Component\HttpKernel\Bundle\Bundle;

/**
 * Adds a "Nebula" panel to the Symfony web profiler, linking to the Nebula profile of the same request.
 * Register it for the dev environment only, next to WebProfilerBundle.
 */
final class NebulaBundle extends Bundle
{
    public function build(ContainerBuilder $container): void
    {
        $collector = new Definition(NebulaDataCollector::class, ['%env(default::NEBULA_UI_URL)%']);
        $collector->addTag('data_collector', ['template' => '@Nebula/collector.html.twig', 'id' => NebulaDataCollector::NAME]);
        $container->setDefinition(NebulaDataCollector::class, $collector);
    }

    public function getPath(): string
    {
        return __DIR__;
    }
}
