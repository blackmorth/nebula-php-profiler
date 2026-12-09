# Debug toolbar links

A profiled web request answers with an `X-Nebula-Request` header, and `nebula_request_id()` returns the same id
while it runs. These two packages put a link to the request's Nebula profile in the developer's debug toolbar.
Both read the address of the Nebula interface from `NEBULA_UI_URL` (for example `http://localhost:8082`).

## Symfony web profiler

Copy `symfony/` into the project (or require it as a path repository), then enable the bundle in dev:

```php
// config/bundles.php
Nebula\Symfony\NebulaBundle::class => ['dev' => true],
```

The toolbar shows a **Nebula** item; its link opens the profile on the hot path.

## Laravel Debugbar

Copy `laravel/` into the project (or require it as a path repository), then in a service provider:

```php
// in boot(); 'debugbar' is bound by barryvdh/laravel-debugbar 3 and 4
if ($this->app->bound('debugbar')) {
    $this->app->make('debugbar')->addCollector(new \Nebula\Laravel\NebulaCollector(env('NEBULA_UI_URL')));
}
```
