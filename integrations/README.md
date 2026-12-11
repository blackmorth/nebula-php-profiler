# Integrations

## Debug toolbar links

A profiled web request answers with an `X-Nebula-Request` header, and `nebula_request_id()` returns the same id
while it runs. These two packages put a link to the request's Nebula profile in the developer's debug toolbar.
Both read the address of the Nebula interface from `NEBULA_UI_URL` (for example `http://localhost:8082`).

### Symfony web profiler

Copy `symfony/` into the project (or require it as a path repository), then enable the bundle in dev:

```php
// config/bundles.php
Nebula\Symfony\NebulaBundle::class => ['dev' => true],
```

The toolbar shows a **Nebula** item; its link opens the profile on the hot path.

### Laravel Debugbar

Copy `laravel/` into the project (or require it as a path repository), then in a service provider:

```php
// in boot(); 'debugbar' is bound by barryvdh/laravel-debugbar 3 and 4
if ($this->app->bound('debugbar')) {
    $this->app->make('debugbar')->addCollector(new \Nebula\Laravel\NebulaCollector(env('NEBULA_UI_URL')));
}
```

## Profiles of the services a request calls

`http-client/` adds `nebula_propagation_headers()` to the calls a profiled request makes to the hosts you name,
so that the services it calls profile their part, linked to it (see *Calls between your services* in the main
README). Copy it into the project (or require it as a path repository), then:

```php
// Guzzle: a handler middleware
$stack->push(\Nebula\HttpClient\GuzzleMiddleware::propagate(['api.internal', '*.svc.cluster.local']));

// Laravel's Http client: a request middleware
Http::globalRequestMiddleware(\Nebula\HttpClient\GuzzleMiddleware::addHeaders(['api.internal']));
```

```yaml
# Symfony HttpClient, config/services.yaml
Nebula\HttpClient\PropagatingHttpClient:
    decorates: http_client
    arguments: ['@.inner', ['api.internal', '*.svc.cluster.local']]
```

Name your own services only: the headers carry `nebula.trigger_key`. A relative URL goes by its `base_uri`
option. Without the extension, or when the request is not profiled, nothing is added. `make http-client-test`
checks both clients against PHP with the probe.

## GitHub Action

[`github-action`](github-action/action.yml) checks performance budgets in a job and comments the report on the
pull request; see [GitHub Action](../README.md#github-action) in the main README.
