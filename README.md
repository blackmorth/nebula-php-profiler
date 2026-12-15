# Nebula PHP Profiler

[![CI](https://github.com/blackmorth/nebula-php-profiler/actions/workflows/ci.yml/badge.svg)](https://github.com/blackmorth/nebula-php-profiler/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Nebula tells you why a PHP page is slow, and what to change. A PHP extension samples the call stack of the
requests you choose, records their queries, HTTP calls, errors and memory, and a small agent on the same server
turns them into flame graphs, a list of problems with their fix, and trends over weeks. It runs in development,
in CI on every pull request, and in production, where the requests that are not profiled run at full speed.
No account, no cloud, no change to your code. PHP 8.2 to 8.5, PHP-FPM, CLI, workers and FrankenPHP, Linux
amd64 and arm64.

## What it finds

**The problems first, with what they cost and how to fix them.** Above every view, the recommendations for
the selected request or endpoint: N+1 queries and HTTP calls in a loop, PHP warnings and deprecations hidden by
the framework, exceptions thrown in a loop, OPcache or the Composer autoloader misconfigured, Doctrine,
Eloquent, Twig, Blade or the Symfony container rebuilding caches on every request, a debug toolbar left on in
production, memory leaking between the jobs of a worker. The full list is in
[Reading the profile](#reading-the-profile).

![Problems found in GET /checkout: an N+1 query, the same HTTP call 6 times, warnings, exceptions in a loop and deprecations](docs/images/problems.png)

**Where the time goes**, as a flame graph per request, per endpoint (here 40 requests merged) or for
everything; also as a call graph, a call tree, a timeline and a table of functions. Your code is green, PHP
and libraries grey: the slow helper and the repository called in a loop stand out.

![Flame graph of GET /products](docs/images/flame.png)

**Every SQL query, HTTP call, cache command and file read**, with its duration and the line of your code that
made it. The same statement with other values is one row, and one run in a loop is flagged: here
`SELECT name FROM brand WHERE id = ?`, 60 times per page from `ProductRepository::brand`.

![I/O view: queries grouped by statement, the N+1 flagged, and the request's waterfall](docs/images/io.png)

**Calls between your services.** When a profiled request calls another service that has the extension, the
callee is profiled too and linked to its caller: one click from the checkout to the six stock requests it
waited for, each with its own profile.

![Sub-requests of GET /checkout: six calls to the stock service, each profiled](docs/images/sub-requests.png)

**The errors your framework swallows**: warnings, notices, deprecations, fatal errors and exceptions, one row
per place with how many times it fired and its call stack, recorded before Symfony's or Laravel's error handler
and whatever `error_reporting` hides.

![Errors view: a warning, a deprecation and an exception, each counted, with the line and call stack](docs/images/errors.png)

**Memory over time**: the timeline of a request shows its call stack, its queries and calls, and the memory in
use at each moment, so a report that loads every row before writing it shows as a ramp.

![Timeline of GET /report: memory climbing to 102 MB while the report is built](docs/images/timeline-memory.png)

**Trends over weeks.** Every profiled request counts in an hourly history per endpoint. With 1 request in 100
profiled in production, it shows which pages got slower this week, since when, and in which functions.

![Trends: endpoints over 7 days against the 7 before, the course of one and the functions that grew](docs/images/trends.png)

## How you use it

**While you develop**, profile one request and open it: a header from curl, the
[browser extension](#browser-extension) for a tab or a page, or an environment variable for a command.

```sh
curl -H 'X-Nebula-Profile: 1' http://localhost/products     # answers X-Nebula-Request: <id>
NEBULA_PROFILE=1 php bin/console app:import
```

**In CI, on every pull request**, the [GitHub Action](#github-action) (or `nebula curl --assert` anywhere
else) profiles the pages you list, fails the build when one exceeds its [budgets](#performance-budgets-in-ci),
and comments the pull request with a comparison against its base branch and the functions that changed:

```yaml
# .nebula.yaml
"GET /checkout":
  wall: < 150ms
  http.count: <= 3
"*":
  errors: 0
```

<img src="docs/images/pr-comment.png" alt="Pull request comment: GET /checkout fails its budget, 91% slower than the base, curl_exec +96%, and the problems found" width="700">

**In production**, profile a sample of the requests (`nebula.sample_rate=0.01`) or on demand with a secret
key (`nebula.trigger_key`). The agent keeps the latest profiles, the [trends](#reading-the-profile) for weeks,
and [alerts](#alerts) you on ntfy, Slack or any webhook when an endpoint gets slower, a new fatal error
appears or a budget is exceeded. The interface listens on `127.0.0.1` only: reach it through an SSH tunnel,
or behind a password.

## Try it in one minute

```sh
git clone https://github.com/blackmorth/nebula-php-profiler && cd nebula-php-profiler
make demo   # or: docker compose -f examples/demo/docker-compose.yml up -d --build
for page in products checkout report; do curl -sH 'X-Nebula-Profile: 1' http://localhost:8080/$page >/dev/null; done
```

Then open <http://localhost:8082>. The demo shop is the one in the pictures above: an N+1 query and a slow
helper on `/products`, six calls to a stock service on `/checkout`, a report that holds 100 MB on `/report`,
and warnings, deprecations and exceptions along the way ([its code](examples/demo/app/index.php)).
`DEMO_PORT` and `NEBULA_PORT` change the ports; `make demo-down` removes it.

## How it works

```mermaid
flowchart LR
    subgraph php[PHP-FPM workers]
        P1[nebula.so]
        P2[nebula.so]
    end
    P1 -- samples, Unix datagrams --> A[nebula-agent]
    P2 -- non-blocking, dropped if the agent is away --> A
    A -- http://127.0.0.1:8082 --> B[Browser]
```

While a request is profiled, a timer thread raises the engine's interrupt flag every millisecond. PHP checks
that flag at function entries and loop back-edges and lets the extension record the call stack, weighted by
the time elapsed: loops without calls and blocking calls (`usleep`, queries, HTTP) are seen, and the 128
frames closest to the work are kept in deep framework stacks. Each sample is a single non-blocking `sendto()`
on a Unix socket: when the agent is stopped or slow, samples are dropped and PHP never waits. Requests that
are not profiled are not hooked at all. The agent keeps the last 500 requests, on disk across restarts, and
serves the web interface and a JSON API; profiles export to speedscope, pprof and folded stacks.
[docs/protocol.md](docs/protocol.md) describes the wire format.

## Install

On a server, one command installs the agent (deb or rpm package with its systemd service, or the bare
binary) and the extension for the PHP in your `PATH`, thread-safe or not; every file is checked against the
release's `SHA256SUMS`:

```sh
curl -fsSL https://raw.githubusercontent.com/blackmorth/nebula-php-profiler/main/install.sh | sh
curl -fsSL https://raw.githubusercontent.com/blackmorth/nebula-php-profiler/main/install.sh | sh -s -- --help
```

Then reload PHP-FPM, as the script reminds you. The sections below do the same by hand, and for Docker.

### 1. The agent

Download a package from the [latest release](https://github.com/blackmorth/nebula-php-profiler/releases/latest):

```sh
sudo apt install ./nebula-agent_1.3.0_amd64.deb      # or: sudo dnf install ./nebula-agent-1.3.0-1.x86_64.rpm
sudo systemctl enable --now nebula-agent
```

The service creates `/run/nebula/nebula.sock` for PHP, serves the interface on `127.0.0.1:8082` and keeps
the profiles in `/var/lib/nebula`. Without a package, the static binary `nebula-agent-linux-amd64` runs
anywhere: `nebula-agent -h` lists its options.

With Docker, run the image next to PHP and share the socket directory:

```yaml
services:
  nebula:
    image: ghcr.io/blackmorth/nebula-agent:latest
    volumes: [nebula-run:/run/nebula, nebula-data:/var/lib/nebula]
    ports: ["127.0.0.1:8082:8082"]
  php:
    # your PHP-FPM image, with nebula.so (below)
    volumes: [nebula-run:/run/nebula]
volumes:
  nebula-run:
  nebula-data:   # profiles, kept when the container is replaced
```

### 2. The PHP extension

Releases ship `nebula-php<version>-linux-<arch>.so` for PHP 8.2 to 8.5, and `nebula-php<version>-zts-linux-<arch>.so`
for thread-safe PHP (glibc 2.34 or newer: Debian 12, Ubuntu 22.04, RHEL 9 and later):

```sh
sudo cp nebula-php8.4-linux-amd64.so "$(php-config --extension-dir)/nebula.so"
sudo cp probe/nebula.ini /etc/php/8.4/fpm/conf.d/90-nebula.ini   # path of your distribution
sudo systemctl reload php8.4-fpm
php -m | grep nebula
```

Or build it from source, which also works on Alpine and for any PHP the binaries do not fit:

```sh
cd probe && phpize && ./configure --enable-nebula && make && sudo make install
```

In a Dockerfile based on the official PHP or FrankenPHP images (BuildKit fetches the sources of a tag):

```dockerfile
ADD https://github.com/blackmorth/nebula-php-profiler.git#v1.3.0:probe /usr/src/nebula
RUN cd /usr/src/nebula && phpize && ./configure --enable-nebula && make -j"$(nproc)" && make install \
    && cp nebula.ini "$PHP_INI_DIR/conf.d/nebula.ini"
```

The agent then runs as a second container sharing the socket's directory with PHP, for example
`ghcr.io/blackmorth/nebula-agent` with a volume on `/run/nebula` in both.

### FrankenPHP

FrankenPHP runs a thread-safe PHP: use the `-zts` build, or build from source in its image as above. Both modes
are profiled request by request:

- **classic** (`php_server`): like PHP-FPM;
- **worker** (`php_server { worker … }`): the worker script stays loaded and serves request after request; the
  extension follows each one through the hooks FrankenPHP calls around them, so every request is its own
  profile even though PHP never restarts. Concurrent requests on different threads stay apart.

The `X-Nebula-Profile` header is read from FrankenPHP's request headers in both modes. The stacks start at the
worker's loop (`FrankenPhpWorkerRunner::run` → `frankenphp_handle_request`) and then go down into your code.

## Profile a request

| How | When |
|---|---|
| `X-Nebula-Profile: 1` header | one web request, from curl, the browser dev tools, Postman… |
| [browser extension](#browser-extension) | a tab or a single page in Firefox or Chromium, with links to their profiles |
| `nebula_profile=1` cookie | every request of a site from your browser: the **Browser** button of the interface gives a bookmark that sets and clears it |
| `nebula curl URL` | one request from a terminal or a CI job, with a summary and budgets, see [Performance budgets in CI](#performance-budgets-in-ci) |
| `nebula run FILE` | the requests of a `.http` scenario in order (a login, then the pages behind it), see [Scenarios](#scenarios) |
| `NEBULA_PROFILE=1` environment variable | CLI scripts, workers, or a whole FPM pool (`env[NEBULA_PROFILE] = 1`) |
| `nebula.sample_rate=0.01` | continuous profiling of 1 request in 100, no header needed |

In production, set `nebula.trigger_key`: the header or cookie must then carry that exact value, so visitors
cannot turn profiling on.

A profiled web request answers with an `X-Nebula-Request: <id>` header, and `nebula_request_id()` returns the
same id while it runs. [`integrations/`](integrations/) uses it to put a **Nebula** link in the Symfony web
profiler toolbar and in Laravel Debugbar.

```sh
curl -H 'X-Nebula-Profile: my-secret-key' https://example.com/slow-page
NEBULA_PROFILE=1 php bin/console app:import
```

### Browser extension

[`browser/`](browser/) is an extension for Firefox (128 and later) and Chromium browsers. Its button profiles
the current tab (every page and fetch it sends to its site, until switched off) or a single page, which then
opens in the interface, and lists the tab's profiles with their duration and a link to each.

<img src="docs/images/browser-extension.png" alt="The extension's popup: a tab profiled, its pages and fetches listed with their duration" width="340">

- It adds the `X-Nebula-Profile` header to the requests of that tab to that site only: the trigger key goes to
  no other site, and no cookie is left behind.
- Its settings: the agent's address (an SSH tunnel for a remote server), the `nebula.trigger_key` and the
  `-ui-password`, if any. They stay in the browser.
- It says when a page comes back without a profile: no probe on that server, or a key it refuses.

Install in Firefox: [`nebula-browser-extension-1.9.3.xpi`](https://github.com/blackmorth/nebula-php-profiler/releases/download/v1.9.3/nebula-browser-extension-1.9.3.xpi),
signed by Mozilla; if Firefox saves it instead of asking to add it, drop the file on a Firefox window. It does not
update by itself.

In Chrome, Edge and other Chromium browsers (120 and later): unzip the release's `nebula-chrome-extension-<version>.zip`
(or `make browser`), then `chrome://extensions`, developer mode, **Load unpacked** on the folder; it stays installed as
long as the folder does. In Firefox, `nebula-browser-extension-<version>.zip` loads until it restarts, to try a change:
`about:debugging` → **This Firefox** → **Load Temporary Add-on**.

### Calls between your services

When a profiled request calls another PHP service of yours, that service can profile its part too, its profile
linked to the caller's: the caller lists the requests it made, each HTTP call in the I/O timeline links to the
profile it started, and the called request links back.

`nebula_propagation_headers()` returns the headers to add to the call: `X-Nebula-Profile` with the trigger key,
and `X-Nebula-Parent` with the caller's profile id; nothing when the request is not profiled. Since they carry
the key, send them to **your own services only**. [`integrations/http-client`](integrations/http-client/) adds
them for the hosts you name:

```php
// Guzzle
$stack->push(Nebula\HttpClient\GuzzleMiddleware::propagate(['api.internal', '*.svc.cluster.local']));
// Laravel's Http client
Http::globalRequestMiddleware(Nebula\HttpClient\GuzzleMiddleware::addHeaders(['api.internal']));
```

```yaml
# Symfony HttpClient, config/services.yaml
Nebula\HttpClient\PropagatingHttpClient:
    decorates: http_client
    arguments: ['@.inner', ['api.internal', '*.svc.cluster.local']]
```

The called service needs the probe, the same `nebula.trigger_key`, and an agent: the same one shows both sides
linked; with another, `nebula curl` and the caller still name the called requests. `nebula curl` lists them
under *called*.

### Command-line scripts and workers

A CLI script is profiled from start to finish, like a request; it shows up under its path. A worker that runs
for hours (queue consumer, daemon, ReactPHP loop) would make a single endless profile, so mark each job:

```php
while ($message = $queue->next()) {
    nebula_start('job ' . $message::class); // ends the previous profile, starts this one
    $handler->handle($message);
}
nebula_stop();
```

`nebula_start()` profiles the job only when the process would be profiled (`NEBULA_PROFILE`, or the
`nebula.sample_rate` draw, made again for each job) and returns whether it does; without the extension, guard
the calls with `function_exists('nebula_start')`; [`probe/nebula.stub.php`](probe/nebula.stub.php) declares them for IDEs. Jobs are grouped by their name in the Endpoints view.
Their peak memory is that of the process so far.

While a request or job runs, the list shows it as **running** with its samples so far; one whose process
was killed or crashed turns **interrupted** after three seconds without news. A child of `pcntl_fork()` does
not carry on its parent's profile.

### Your own counters

`nebula_count()` counts what the application does, next to what Nebula measures: emails sent, products loaded,
calls to a payment service.

```php
nebula_count('emails.sent');
nebula_count('products.loaded', count($products));
```

The interface shows the counters with the request (averaged per request over a selection), `nebula curl` prints
them, and budgets bound them: `metrics[emails.sent]: <= 1`. Without a profile in progress the function returns
`false` at once, so the calls can stay in production code; guard them with `function_exists('nebula_count')`
where the extension may be missing. Up to 64 names per profile, 100 bytes each.

### Performance budgets in CI

`nebula` (in the agent's packages and image) sends a profiled request, waits for its profile and prints a
summary: time, queries and calls by kind, loops, PHP errors and exceptions, slowest functions, recommendations, and a link to the profile.
With `--assert`, it checks the budgets of a file and exits with status 1 when one is exceeded, which fails the
CI job:

```yaml
# .nebula.yaml
"GET /realisations":
  wall: < 150ms
  sql.count: < 20
  http.count: 0
"*":                       # every endpoint
  loops: 0
  errors: 0                # no warning, notice or deprecation
  calls[PDOStatement::execute]: <= 30
```

```sh
nebula curl --agent http://127.0.0.1:8082 --key "$NEBULA_TRIGGER_KEY" --assert .nebula.yaml -n 5 https://staging.example.org/realisations
```

Metrics: `wall`, `cpu`, `memory`, `loops`, `errors` (PHP warnings, notices, deprecations, fatal errors),
`exceptions` (throws, caught or not), `<kind>.count` and `<kind>.time` for `sql`, `http`, `cache`, `queue`,
`file`, `exec`, `sleep`, `calls[Function]` for a function counted exactly, and `metrics[name]` for a counter of
`nebula_count()`. Times take `ns`, `us`, `ms`, `s`;
memory `KB`, `MB`, `GB`. `-n 5` sends five requests and checks the median one; `-X`, `-d` and `-H` set the
method, body and headers; `--json` prints the measures for other tools, `--markdown FILE` appends the
report as Markdown. `--save FILE` keeps the measures of the requests, and `--baseline FILE` compares the
Markdown report with them: the build of a pull request with the one of its base branch.

#### GitHub Action

The action runs `nebula` against the application started earlier in the job (with the probe, and the agent
from the image or the package), writes the report in the job summary and keeps one comment up to date on the
pull request:

```yaml
on:
  push:
    branches: [main]            # keeps the measures the pull requests compare with
  pull_request:
permissions:
  contents: read
  actions: read                 # to fetch the measures of the base branch
  pull-requests: write          # for the comment
steps:
  # … start the application with the probe, and nebula-agent
  - uses: blackmorth/nebula-php-profiler/integrations/github-action@v1.9.5
    with:
      urls: |
        http://127.0.0.1:8080/
        http://127.0.0.1:8080/realisations
      scenario: tests/checkout.http   # optional, see Scenarios
      budgets: .nebula.yaml
      key: ${{ secrets.NEBULA_TRIGGER_KEY }}
```

Each request gets a section: its time, queries and calls, a table of its budgets, its comparison with the base
branch and the problems found. The
step fails when a budget is exceeded (`fail-on-budget: false` keeps it green); the outputs `passed` and `report`
(the Markdown file) are there for later steps. Other inputs: `agent` (`http://127.0.0.1:8082`), `runs` (5,
budgets apply to the median), `comment` (`false` for the summary only). Pull requests from forks get a
read-only token: the comment needs `pull_request_target` or stays off, the summary works either way.

To compare, the action keeps the measures as an artifact when it runs on a branch (run it on pushes to the main
branch too) and, on a pull request, fetches those of the last build of the base branch (`actions: read`
permission). The report then shows time, CPU and memory against the base, the other metrics that changed (two
more queries, a new loop) and the five functions whose self time changed most; a request 20% and 1 ms slower
than the base is flagged in its title. The figures come from shared CI runners: take the median of several
runs (`runs`) and read a flag as a lead, not a verdict. `baseline: false` turns it off, `baseline-file` gives
other measures to compare with.

### Alerts

Given a webhook, the agent tells you when, among the requests it profiles (`nebula.sample_rate` in production):

- an endpoint gets slower: its newer half of requests is at least `-alert-slower` percent (30) slower than the
  older half, as in the Endpoints view;
- a fatal error or uncaught exception appears in a place it had not seen since it started;
- a request exceeds a budget of `-alert-budgets`, a file in the format of `nebula curl --assert`.

```sh
NEBULA_ALERT_WEBHOOK=https://ntfy.sh/my-secret-topic nebula-agent -alert-budgets /etc/nebula/budgets.yaml \
  -alert-link https://nebula.example.org/
```

The body is plain text with ntfy's `Title`, `Tags` and `Click` headers by default, `-alert-format slack` posts
`{"text": …}` (Slack, Mattermost, Rocket.Chat), `json` the alert itself (`kind`, `subject`, `title`, `detail`,
`link`). Each alert links to the profile, at the address of `-alert-link`. The same subject alerts at most once
per `-alert-every` (1h); the agent checks every 30 seconds.

## Settings

| INI setting | Default | Meaning |
|---|---|---|
| `nebula.enabled` | `1` | `0` disables the extension entirely |
| `nebula.sample_interval_us` | `1000` | time between samples, in microseconds (minimum 100); 5000–10000 for long workers |
| `nebula.socket_path` | `/run/nebula/nebula.sock` | socket of the agent (`NEBULA_SOCKET` overrides it) |
| `nebula.trigger_key` | empty | when set, the header must equal it |
| `nebula.site` | empty | name of the site, when one agent serves several; empty, the `Host` header of each request. Set it for a site with many host names, or to name command lines |
| `nebula.sample_rate` | `0` | share of requests profiled without a trigger, from 0 to 1 |
| `nebula.call_stats` | `0` | exact call counts per function; costs on every call, see below |
| `nebula.io_events` | `1` | SQL queries, HTTP calls, file reads, PHP errors and exceptions of profiled requests, see [Reading the profile](#reading-the-profile) |

| Agent option | Default | Meaning |
|---|---|---|
| `-socket` | `/run/nebula/nebula.sock` | socket to create (`NEBULA_SOCKET`) |
| `-socket-mode` | `0666` | permissions of the socket; PHP workers must be able to write |
| `-listen` | `127.0.0.1:8082` | interface and API (`NEBULA_LISTEN`) |
| `-max-requests` | `500` | requests kept, oldest dropped first (with their files) |
| `-data-dir` | empty, `/var/lib/nebula` in the package and the image | where finished profiles are saved and reloaded at start (`NEBULA_DATA_DIR`); empty keeps them in memory only |
| `-history-days` | `30` | days of [trends](#reading-the-profile) kept, hour by hour; saved in `-data-dir` (`history.gz`) |
| `-app-namespace` | `App` | root namespaces of your code, comma-separated (`NEBULA_APP_NAMESPACE`): never folded, coloured green, named as the origin of queries |
| `-ui-password` | empty | protects the interface and API (user `nebula`); prefer `NEBULA_UI_PASSWORD`, invisible in `ps` |
| `-allowed-host` | empty | host names the interface answers to besides `localhost` and IP addresses, comma-separated (`NEBULA_ALLOWED_HOST`): the name of a reverse proxy in front of it |
| `-alert-webhook` | empty | where [alerts](#alerts) are posted; prefer `NEBULA_ALERT_WEBHOOK`, invisible in `ps` |
| `-alert-format` | `text` | `text` (ntfy), `slack` or `json` (`NEBULA_ALERT_FORMAT`) |
| `-alert-slower` | `30` | percent slower an endpoint gets before it alerts |
| `-alert-budgets` | empty | budgets checked against every request (`NEBULA_ALERT_BUDGETS`) |
| `-alert-every` | `1h` | least time between two alerts on the same subject |
| `-alert-link` | `http://<listen>/` | address of the interface in alerts, as their readers reach it (`NEBULA_ALERT_LINK`) |

### Scenarios

`nebula run` sends the requests of a `.http` file in order, the format of the REST Client of VS Code and of
JetBrains' HTTP client, keeping the cookies between them: a login, then the pages behind it. Each request is
profiled and checked against the budgets of `--assert`; `-n 5` runs the whole scenario five times and keeps the
median of each request. Redirects are not followed: a request is one step, the file says where to go next.

```http
@base = https://staging.example.org

### Login page
# @capture token name="_csrf_token" value="([^"]+)"
# @noprofile
GET {{base}}/login

### Log in
POST {{base}}/login
Content-Type: application/x-www-form-urlencoded

_username=demo&_password={{$processEnv DEMO_PASSWORD}}&_csrf_token={{token}}

### Dashboard
GET {{base}}/dashboard
```

```sh
nebula run --assert .nebula.yaml --var base=http://127.0.0.1:8000 -n 3 login.http
```

`# @capture NAME REGEXP` keeps the first group of the pattern, found in the response, as `{{NAME}}`;
`# @noprofile` sends a request without profiling it. The other tools ignore both comments.

## Reading the profile

- **Problems found**: above the views, the recommendations for the selection, the most serious first:
  a fatal error, PHP warnings and deprecations, an exception thrown in a loop, OPcache off or checking files on every request, Xdebug loaded, Symfony in debug mode, AssetMapper checking its
  assets on every page, the Composer autoloader searching for files, query, cache and HTTP loops (N+1), HTTP
  calls that all fail, slow queries, many file reads or checks, sleeps and external commands. Frameworks too:
  Doctrine reading its mapping or generating proxies on every request, hydrating many rows, loading relations
  one by one, comparing many entities on flush, or taking a query parameter given without its type (a `DateTimeImmutable`) for an entity and throwing on every query; Eloquent hydrating many models; Laravel without its config or
  route cache; Blade, Twig or the Symfony container compiled during requests; a debug toolbar (Debugbar,
  Telescope, Clockwork, the Symfony profiler) left on. Memory: a worker whose requests each start with more
  memory than the one before (a leak between jobs, judged from 10 requests of a process, once warmed up), and a
  request that gains 32 MB or more while it runs. Caches filled at deployment are expected with
  `APP_ENV=dev` or `local`, and reported as such; a cache filled by the first requests only (after a deployment
  or a worker start) is reported as a warm-up, with how many requests paid for it. Each one says what it costs per request when that can be
  measured, and how to fix it.
- **Flame graph**: wider is slower. Click a frame to zoom, type in the search box to highlight a function.
  *Memory allocated* sizes the frames by the memory gained while they ran instead: who allocates.
- **Call graph**: one box per function, wherever it is called from, and one arrow per caller → callee, as
  thick as the time it carries. The hot path is in orange; click a box to follow its callers and callees.
  Recursion (a template rendering a template) shows as arrows going back up.
- **Call tree**: the same data as an expandable table, opened along the hot path.
- **I/O**: the SQL queries, HTTP calls (curl, Guzzle, `file_get_contents` on a URL) and file reads. Rows group
  a statement whatever its values; *loop* marks one run 5 times or more from the same place in one request,
  *Called from* names the first frame of your code (`-app-namespace`) or template that made it. For one
  request, the timeline lists them in order, with a waterfall; click one for its call stack. Also recorded:
  Redis (phpredis, `Redis` and `RedisCluster`) and Memcached commands, AMQP messages, external commands (`proc_open`, `shell_exec`, `exec`,
  `system`, `passthru`, `popen`) and sleeps (`sleep`, `usleep`, `time_nanosleep`).
- **Errors**: the PHP warnings, notices, deprecations, fatal errors and exceptions, one row per place (a
  deprecation raised 300 times in a loop is one row, counted), with the message, the file and line, how many
  requests raised it and the call stack of the first. They are recorded before the application's error handler
  (Symfony's, Laravel's swallow them) and whatever `error_reporting` hides; exceptions when thrown, caught or
  not. The request list marks the requests with errors, and a fatal one.

- **Timeline**: one request over time, as a flame chart: the call stack at each moment, above lanes with its
  queries, calls and sleeps on the same axis (failures in red), and the memory in use at each sample. Wheel to
  zoom, drag to move, double-click a frame to fit it.
- **Functions**: self time (spent in the function itself), inclusive time (with what it called) and CPU time,
  all sampled, and the memory allocated while each ran; with `nebula.call_stats=1`, also the exact number of
  calls, the time per call and the slowest call.
- **Endpoints**: requests grouped by method and path, ranked by total time, with p95, peak memory, the trend of
  the latest requests and how much slower or faster the newer half is than the older (from 10 requests). The
  agent keeps `-max-requests` profiles in all (500), shared by every endpoint: with `nebula.sample_rate` in
  production, that is the latest hours of a busy site. For longer, see Trends.
- **Trends**: every profiled request also counts, hour by hour, in a history kept for weeks (`-history-days`,
  30) and saved in `-data-dir`, whatever the number of profiles kept. Per endpoint, over the last 24 hours, 7 or
  30 days: requests, median, p95, CPU, SQL queries and PHP errors, against the period before. An endpoint opens
  its course (median, p95 and requests per hour) and the functions whose self time per request changed most.
  Paths that differ by an id (`/product/12`, a UUID) count as one; with `nebula.sample_rate=0.01` in
  production, this is continuous profiling of every page.
- **Compare**: a differential flame graph, the current selection coloured by how each call path changed since a
  baseline request (red slower, blue faster), then the difference per function.
- **Export**: the selection as a speedscope file, a pprof profile or folded stacks, to open in other tools.

The address of the page follows what is on screen (`#io&request=123…`): **Copy link** puts it in the clipboard,
and with profiles kept on disk the link stays valid after a restart of the agent. Add `&hot` to open the call
tree along its hot path.

Wall time is sampled: a function shorter than the interval appears only when a tick lands in it, and the
times are multiples of the interval. CPU time is the CPU used between two samples, charged to the later one.
Time inside a blocking internal call is charged to that call (`usleep`) or, depending on the PHP version, to
the PHP function that made it.

## Overhead

`fib(30)`, about 2.7 million function calls, median of 7 runs on PHP 8.4 (`make bench` reproduces it):

| Configuration | Time | |
|---|---|---|
| without the extension | 46.0 ms | |
| extension loaded, request not profiled | 45.4 ms | no measurable cost |
| profiled, 1 ms interval | 46.7 ms | +2% |
| profiled, 10 ms interval | 45.6 ms | within noise |
| `call_stats=1`, CLI script without `NEBULA_PROFILE` nor `sample_rate` | 45.1 ms | no cost: no observer |
| `call_stats=1`, request not profiled, web (FPM, Apache, built-in server) | 50.6 ms vs 36.4 ms | +39% |
| `call_stats=1`, profiled | 133 ms | ×2.9 |

Under a web SAPI the engine asks in every request which functions to observe, and a request that is not
profiled leaves them all unobserved; what remains is the engine's own cost once an observer is registered. A
CLI script that may profile (`NEBULA_PROFILE` set, or `sample_rate` above 0) observes every function, for the
profiles `nebula_start()` may begin later; one that cannot registers no observer at all.

This benchmark is nothing but function calls, the worst case for `call_stats`; a typical web request spends
most of its time elsewhere. Still, keep `call_stats` for development or a dedicated FPM pool.

## API

Every view of the interface is a JSON endpoint of the agent. Request ids are strings: they exceed the
integers JavaScript represents exactly. A parameter the API does not know is refused (400) rather than ignored.

| Endpoint | Returns |
|---|---|
| `GET /api/status` | version, requests kept, samples, losses, `sites` |
| `GET /api/requests?endpoint=&site=&limit=` | latest requests, newest first |
| `GET /api/requests/{id}` | one request |
| `GET /api/profile?requests=id,id` or `?endpoint=GET /path`, `&site=host` | merged call tree (no parameter: all requests) |
| `GET /api/functions?…` | per-function table, same selectors |
| `GET /api/endpoints` | statistics per endpoint (and `site`) |
| `GET /api/trends?days=7` | the history: each endpoint over the period and the one before |
| `GET /api/trends/course?endpoint=…&site=…&days=7` | an endpoint hour by hour, and the functions whose self time changed most |
| `GET /api/recommendations?…` | problems found and how to fix them, same selectors; `related` holds those with the same cause, `concerned` the cost in the requests that have the problem when not all do |
| `GET /api/timeline/{id}?group=1` | samples of one request in time order, with its I/O events |
| `GET /api/io?…` | queries, HTTP calls and file accesses: totals, groups, and the events of a single request |
| `GET /api/errors?…` | PHP errors and exceptions, one group per place, with counts and the call stack of the first |
| `GET /api/collapsed?…` | folded stacks, one `frame;frame value` line per stack (microseconds) |
| `GET /api/speedscope?…` | a [speedscope](https://www.speedscope.app) file, one profile per request, samples in time order |
| `GET /api/pprof?…` | the selection merged in a gzipped pprof profile: wall, CPU, samples, memory (`go tool pprof`, Pyroscope, Grafana) |
| `POST /api/reset` | forgets every request; needs the header `X-Nebula-Action: reset` |

## Security

- The agent listens on `127.0.0.1` only. Reach a remote one through an SSH tunnel:
  `ssh -L 8082:127.0.0.1:8082 server`. Profiles reveal code paths, URLs and SQL: do not expose the port
  without `-ui-password` (and HTTPS in front, since basic authentication sends the password in clear).
- Loopback is not private: every user of the server, and any code on it that can be made to fetch a URL (an
  SSRF flaw in an application), can read `http://127.0.0.1:8082`. On a shared server, set `-ui-password`.
- The interface answers only to `localhost` and IP addresses, which stops a web page from reading it through
  DNS rebinding; behind a reverse proxy with a name, give that name to `-allowed-host`. Clearing the profiles
  needs a header that only the interface sends.
- SQL is recorded as PHP sends it: with prepared statements (Doctrine, PDO placeholders) values stay out of
  the profile, but a query built by concatenation carries its values. `nebula.io_events=0` turns events off.
- Set `nebula.trigger_key` in production. `nebula_propagation_headers()` carries it: add those headers to calls
  to your own services only (`integrations/http-client` takes a list of hosts), never to a third party.
- Any local user who can write to the socket can send samples to the agent; restrict it with
  `-socket-mode 0660` and a shared group if that matters on your server.

## Limitations

- Thread-safe builds are tested with FrankenPHP (classic and worker mode); Apache's worker MPM should work the
  same way but is not part of the tests.
- Linux only (Unix datagram sockets, `clock_nanosleep`).
- Under PHP's JIT in any mode but `tracing` (`opcache.jit=function`, or a number whose third digit is not 5),
  the probe takes no samples: PHP resumes the code wrongly after the interrupt that sampling raises. Queries,
  HTTP calls and counters are still recorded, and the interface says why the call stacks are missing.
- Stacks deeper than 128 frames keep the 128 closest to the work, under a `[truncated]` root.
- Recursion is counted once per stack in inclusive times; call counts (`call_stats`) count every call.
- Time inside a blocking call (a long `sleep`, a query) is recorded when the call returns, charged to the
  function that made it.

## Development

```sh
make test          # Go unit tests
make lint          # gofmt, go vet and staticcheck
make probe-lint    # cppcheck on the extension (Docker)
make probe-test    # unit tests of the extension's C (protocol, trigger, watch table), with sanitizers
make probe-memcheck  # a profiled script under Valgrind: memory errors and leaks fail
make integration   # builds the extension (no warning allowed, GCC's analyzer on) and profiles real scripts
                   # on PHP 8.2-8.5, CLI and FPM (Docker)
make integration-frankenphp   # the same with FrankenPHP 8.3-8.5, classic and worker mode
make services-test  # the watched clients (Redis, Memcached, AMQP, PostgreSQL, MariaDB) against real servers
make browser-test  # the browser extension in Chromium against PHP 8.5 (needs Node and Playwright)
make bench         # overhead table above
make probes agent  # release artefacts in dist/
```

The extension is in `probe/` (C), the agent in `agent/` (Go, standard library only), the interface in
`agent/internal/server/ui/` (plain HTML, CSS and ES modules, one per view, embedded in the agent binary).

## License

MIT, see [LICENSE](LICENSE).
