# Changelog

## 1.9.5

- Queries, HTTP calls and errors are charged to the right closure and the right included file. The probe told functions
  apart by their address, which PHP gives again as soon as a closure or an `include` ends: the query of a second
  closure could be shown as the first one's.
- A profiled script receives the signals it blocks. One that blocks a signal and waits for it (`pcntl_sigprocmask()`,
  then `pcntl_sigtimedwait()`) saw its handler run at once, in the probe's thread, and the wait fail.
- Recommendations: 5 to 7 times faster on real profiles (45 ms to 7 for 500 requests), the frames being compared with
  the framework rules once rather than at every view.

## 1.9.4

- Recommendations: a loop of calls that ask a remote storage whether files exist is named as such (LiipImagine's
  thumbnails, Flysystem, the AWS SDK, Laravel's Storage), with the fix of each. On a photo site, the one given for
  LiipImagine took a page from 70 HTTP calls to none, and from about 125 ms to 30.
- Browser extension: signed by Mozilla, Firefox installs it for good (`nebula-browser-extension-1.9.3.xpi`, added to
  the 1.9.3 release).
- Recommendations: a worker warming up is no longer taken for a leak. The first visit of each page loads its classes
  and templates for good: twenty requests over ten pages read "311 KB more per request" where the worker then grew by
  50. The rule now looks at the second half of the requests between two restarts of the worker, and leaves out growth
  below 8 KB per request.
- Recommendations checked on four more projects (two Symfony sites, Concrete CMS, a library's test suite):
  - the time spent waiting for external commands is counted: `proc_open()` returns at once, the wait is in
    `proc_close()` or Symfony's `Process::wait()`. A test suite spent 9 of its 12 seconds there, unreported;
  - the cost of a loop includes the library code around its calls (the ORM that builds objects, the client that signs
    requests), not only the queries or HTTP calls: a page read "26 ms" for storage checks that took 150, and lost 143
    once they were cached;
  - a problem that only some of the requests have shows what it costs them ("≈ 150 ms in 10 of 35 requests",
    `concerned` in the API) instead of an average over all of them;
  - loops of writes and slow writes have their own advice (rows written together, one transaction): an index or
    a JOIN does nothing for an `INSERT`;
  - what happens "on every page" (Composer's autoloader, AssetMapper, the configuration checks) is read in the median
    request: one cold start made the autoloader read "7.8 ms per request" on pages of 8 ms, where it takes 2;
  - memory that grows in a worker under Symfony's debug mode says so, at low severity: 50 KB per request on a site that
    grew by 3 with APP_DEBUG=0;
  - Doctrine's lazy loading and the query loop it makes are one problem, not two;
  - the origin of a query is found in applications whose namespace is not declared: `Page::populatePage` rather
    than Doctrine's `PDOStatement::execute`;
  - a few exceptions in a run of several seconds are no longer an "exception loop", nor quick file reads a problem.
- One agent can serve several sites: their requests for the same path are no longer one endpoint, in the endpoints, the
  trends and the alerts, and a menu picks a site. The probe sends the `Host` header of the request, or `nebula.site`
  when set (a site with many names, command lines). The trends recorded before the upgrade go to the first site seen
  on each endpoint. The API has `site` as a filter and a field.
- Browser extension: a package of its own for Chrome and Edge (`nebula-chrome-extension-<version>.zip`), without the
  Firefox keys of the manifest that Chrome reports as errors.
- API: an unknown parameter is refused. `?request=12` for `?requests=12` was ignored and gave the figures of every request.

## 1.9.3

- Browser extension: Firefox's default policy for Manifest V3 extensions turns `http://` calls into `https://`,
  which an agent does not speak; the extension now gives its own policy.
- Browser extension: when the agent does not answer, the popup names the address it tried, and tells another
  server at that address from nothing at all.

## 1.9.2

- Recommendations: the problems that come from the same calls are one problem. A loop of HTTP calls, their
  404s and the exceptions the HTTP client throws for them (matched by the URL in their message) were four
  entries; the most serious now leads and the others are listed under it as "same cause", in the interface,
  the `nebula` command, the pull request report and the API (`related`). A slow query run in a loop too.
- Recommendations: HTTP calls that all answer 404 are no longer reported as a failing service. Storage clients
  (S3, Flysystem) ask whether a file exists that way: this is now a separate, medium recommendation that
  tells a cache being filled from files never stored. A service that does fail has its answers listed
  ("503 × 4, no response × 2") with several requests selected too, where it only said "errors".

## 1.9.1

- pprof export: the duration adds up the requests' wall times, so `go tool pprof` shows the sampled share
  (95%) instead of a share of the days between the first and the last request.
- Probe: queries through a PDO driver subclass were not recorded. On PHP 8.4+, `PDO::connect()` (and Doctrine
  DBAL with it) returns `Pdo\Pgsql`, `Pdo\Mysql` or `Pdo\Sqlite`, whose `query()` and `exec()` are copies made
  before the probe wrapped PDO's: they are now wrapped too. Found on a Symfony application whose queries without
  parameters were missing from the I/O view.
- A request that frees its memory before the end is still flagged when it grew by 32 MB or more at some point
  (the highest memory sampled, `high_memory`, not the memory at the end).
- Pull request reports: a function or a metric missing from the base reads "new", a change that rounds to 0%
  reads "=", and only functions that changed by 2 ms or 5% of the request are listed, so that one sample more
  or less is not reported.
- Probe: `RedisCluster` commands are recorded like those of `Redis`. A new test runs the Redis, Memcached, AMQP,
  pgsql and mysqli watches, and PDO on PostgreSQL, against real servers, a Redis Cluster included
  (`make services-test`, and a CI job); none had run before.
- Probe: the frame where a fiber starts reads `{fiber}` (`{main};Fiber::start;{fiber};…`), not `{unknown}`.
- Probe: the executions of a prepared mysqli statement show its SQL, kept from `mysqli::prepare()` (or
  `mysqli_stmt::prepare()`), instead of "mysqli_stmt::execute" for all of them: the statements are grouped and
  their loops flagged like PDO's.
- Probe: `mysqli::execute_query()` and `mysqli_execute_query()` (PHP 8.2+) are recorded like `mysqli::query()`.
- Recommendations checked on a real Symfony application (an ERP, FrankenPHP in worker mode):
  - a new one names a Doctrine query parameter given without its type (a `DateTimeImmutable`) that Doctrine takes
    for an entity, throwing a MappingException on every query, instead of an exception loop and "Doctrine reads
    the mapping on every request";
  - a cache that only the first requests fill (Twig templates, Doctrine metadata after a worker start) is reported
    as a warm-up, "in 16 of 54 requests", at low severity; with fewer than 4 requests, no "on every request";
  - counts read "3 PHP warnings and notices in 54 requests" or "1 PHP warning or notice", not "0.0 per request".
- Call graph: a function above the threshold whose callers are all under it (`preg_match` called from many
  small places) is linked to its nearest shown callers by a dashed arrow, instead of floating at the top.
- I/O: file paths are cut at their start, so that the end, which names the file, stays visible; the code that
  ran a statement no longer takes the width of the statement.
- Errors: the message wraps on up to three lines instead of being cut on one, and the file is cut at its start.
- Compare: the default baseline is the oldest other request of the endpoint looked at, not the oldest request of
  any endpoint; once picked, a baseline stays.
- Interface: the request summary is no longer cut short around 1100 px, and the request list no longer spills over
  the content under 900 px.
- The demo shop shows every kind of problem: an N+1 query, a slow helper, six calls to a profiled stock
  service, a report holding 100 MB, warnings, deprecations and exceptions. The README starts with what Nebula
  finds, with screenshots of that demo, and how to use it in development, CI and production.

## 1.9.0

- Recommendations that know frameworks: Doctrine (mapping read or proxies generated on every request,
  hydration, lazy loading of relations, costly flush), Eloquent hydration, Laravel config and route caches,
  Blade, Twig and the Symfony container compiled during requests, debug toolbars left on. Caches that a
  deployment fills are reported as expected in development.
- Memory: the timeline draws the memory in use at each sample (kept in saved profiles, `memory` in
  `/api/timeline`); requests report `start_memory` and `end_memory`. Recommendations for a worker that leaks
  between requests (the memory each request starts with grows steadily, with the code that allocates most) and
  for a request that gains 32 MB or more.

## 1.8.0

- Profiles of the services a request calls: `nebula_propagation_headers()` gives the headers that make a called
  PHP service profile its part, linked to the caller (`X-Nebula-Parent`, reported as the `parent` fact).
  `integrations/http-client` adds them for Guzzle, Laravel's Http client and Symfony HttpClient, to the hosts you
  name only, since they carry the trigger key. The interface links a request to the ones it called (the HTTP
  calls of the I/O timeline open their profile) and back; `nebula curl` lists them, `--json` under `called`.
- Alerts: given `-alert-webhook`, the agent posts when an endpoint gets slower, a new fatal error or uncaught
  exception appears, or a request exceeds a budget of `-alert-budgets`; as text with ntfy headers, for Slack,
  or as JSON, each with a link to the profile.
- GitHub Action (`integrations/github-action`): profiles URLs and scenarios in a job, checks their budgets and
  reports in the job summary and in one pull request comment, updated on each push. `nebula curl` and
  `nebula run` take `--markdown FILE` for that report.
- Comparison with the base branch: the action keeps the measures of branch builds as an artifact and, on a pull
  request, compares each request with the last build of its base (time, CPU, memory, the counts that changed,
  the functions whose self time changed most). `nebula curl` and `nebula run` take `--save` and `--baseline`.
- Trends: the agent keeps every profiled request in an hourly history per endpoint for `-history-days` (30),
  saved in `-data-dir`, beyond the profiles it keeps. The Trends view compares each endpoint over the last day,
  week or month with the period before (median, p95, CPU, SQL, errors) and opens its course hour by hour with
  the functions whose self time changed most. Paths that differ by an id count as one. API `/api/trends`.

## 1.7.0

- PHP errors and exceptions: an **Errors** view lists the warnings, notices, deprecations, fatal errors and
  exceptions of the selection, one row per place with its count, message and call stack. The probe records them
  before the application's error handler and whatever `error_reporting` hides, and exceptions when thrown,
  caught or not. The request list marks requests with errors; recommendations flag a fatal error, warnings,
  deprecations and an exception thrown in a loop; `nebula curl` prints them and budgets take `errors` and
  `exceptions`. Protocol: message type 10 (an older agent ignores it).
- A browser extension for Firefox and Chromium (`browser/`, `nebula-browser-extension-<version>.zip` in the
  release): profiles a tab or a single page through the `X-Nebula-Profile` header, sent to that site only, and
  lists the tab's profiles with links to the interface. `make browser-test` drives it in Chromium against PHP.

## 1.6.1

Fixes from an audit of 1.6.0.

- Probe: under PHP's JIT in any mode but tracing (`opcache.jit=function`, `1205`, `1235`...), a profiled request
  could compute wrong results or loop on "Undefined variable" warnings: PHP resumes the code wrongly after an
  engine interrupt (a PHP bug, reproduced without Nebula). The probe takes no samples there; queries, HTTP
  calls and counters are still recorded, and a recommendation says why the call stacks are missing.
- Agent: the interface answers only to `localhost`, IP addresses and the names given to the new `-allowed-host`,
  so that a web page cannot read the profiles through DNS rebinding. Behind a reverse proxy with a name, add
  that name.
- Agent: clearing the profiles (`POST /api/reset`) needs the header `X-Nebula-Action: reset`, which only the
  interface sends: a page on another port of localhost, or in a browser without `Sec-Fetch-Site`, could clear them.
- `nebula_count()` checks the name whether or not a profile runs: a name over 100 bytes threw only in the
  profiled requests, so only in production with `nebula.sample_rate`.
- The bookmarklet's cookie works with a trigger key holding `+`, `/` or `=` (a base64 key): the probe decodes
  the cookie's `%XX` escapes.
- `nebula run`: a `Host:` header in a `.http` file is sent (Go dropped it), to reach a site by IP.
- Compare: per-request times divide by the requests the agent merged, not by the 500 the list shows.
- pprof export: the period is left out when the requests were sampled at different intervals, and the duration
  spans the requests instead of adding them up.
- `nebula curl --json` prints `"results": []` without budgets; 1.6.0 changed it from `null` without saying so.
- Built with Go 1.27.5 (1.6.0 was built with Go 1.24, no longer maintained); release workflow actions pinned
  to commits, write permissions given only to the jobs that publish; a fuzz test of the datagram decoder.
- install.sh: colours only on a terminal, and no hint about the agent's interface with `--probe-only`.

## 1.6.0

What other profilers offer: exports, a differential flame graph, scenarios, your own counters, trends.

- Endpoints: the trend of the latest requests of each endpoint, and its change (newer half against older half,
  red from +20%).
- `nebula_count('emails.sent')`: the application's own counters, shown with the request, printed by `nebula curl`
  and bounded by budgets (`metrics[emails.sent]: <= 1`). Returns at once when nothing is profiled. A new message
  (type 9), which older agents skip.
- `nebula run FILE`: the requests of a `.http` scenario (VS Code REST Client, JetBrains) in order, with their
  cookies, values captured from a response (`# @capture`, a CSRF token) and budgets per request.
- Compare: a differential flame graph, each call path of the current selection red when slower than the
  baseline, blue when faster.
- Export to speedscope (one profile per request, in time order) and pprof (wall, CPU, samples and memory, for
  `go tool pprof`, Pyroscope and Grafana): *Export* menu, `/api/speedscope` and `/api/pprof`.
- Agent: recommendations sum the time of every frame kind in one pass over the stacks (3.1 ms -> 0.57 ms over
  200 requests).
- Probe: the header or cookie is compared with `nebula.trigger_key` in constant time, so the time a refused
  request takes no longer tells how much of the key was right.
- Development: the probe passes cppcheck and GCC's `-fanalyzer`, has C unit tests (protocol, trigger, watched
  functions, frame names and sample batches) under ASan/UBSan, and a profiled script runs under Valgrind in CI.

## 1.5.0

Performance.

- `call_stats=1` under PHP-FPM, Apache, CGI and the built-in server: requests that are not profiled no longer
  run the observer's handlers; the engine asks again in each request, so a profiled request is still counted
  in full. CLI scripts and FrankenPHP keep observing every function, for the profiles nebula_start() begins;
  a CLI script started without `NEBULA_PROFILE` and with `sample_rate=0` cannot profile, and registers no
  observer: `call_stats=1` in php.ini no longer slows composer or console commands.
- `call_stats=1`, profiled: calls are timed with the CPU's counter (TSC, or the arm64 generic timer) turned into
  nanoseconds at the end of the request, and find their entry through a slot of the runtime cache instead of a
  hash lookup: about 40% faster on call-heavy code.
- The probe's socket is connected once: the kernel no longer resolves the agent's path for every datagram. It
  reconnects when the agent restarts.
- Samples leave in batches of up to 8 datagrams, one `sendmmsg()` each, at most 100 ms late: waking the agent
  was most of the cost of a sample. Profiling at a 100 µs interval costs about a quarter of what it did. The
  protocol does not change.
- One timer thread per PHP thread, kept between profiles: about 80 µs less per profiled request.
- Agent: the API's answers are gzipped for clients that accept it (a call tree of many requests is megabytes
  of JSON); the interface rebuilds the request list only when it changed.
- I/O events: a loop's calls reuse the frame ids of the previous event (about 45% less per event on deep
  stacks); past the 10000 events kept per request, the next ones are only counted; a watched function finds its
  watch by address instead of comparing names with 139 entries, on every call, profiled or not.
- Agent: the I/O view and the recommendations work out each event's group and origin once (474 ms -> 29 ms for
  100 000 queries), and SQL is fingerprinted by hand-written scans instead of regular expressions (9× faster).
- Agent: frame names are kept once for the whole store; saved profiles are read on every CPU at startup (four
  times faster).
- Agent: samples are recorded about ten times faster with one allocation each; the Functions view,
  recommendations and call trees over many requests take a fraction of the time they did.
- Agent: frame names are numbered and the views index them by number (Functions view 43 ms -> 9 ms over
  500 requests), and a sample finds its stack by a hash of its frames: less than half the memory for the same
  profiles.
- Agent: identical stacks are summed before the call tree and the Functions view are built (call tree over 200
  requests 20 ms -> 4.4 ms); the I/O view groups events by numbered fingerprints and origins (22.6 ms -> 5.9 ms
  for 100 000 queries); saved profiles are read with a third less memory.

## 1.4.0

- Recommendations: "N problems found" above each profile, the most serious first, each with what it costs and
  how to fix it: OPcache missing, off or checking files on every request; Xdebug loaded; Symfony in debug mode;
  AssetMapper checking its assets on every page; the Composer autoloader searching for files; query, cache and
  HTTP loops (N+1); HTTP calls that all fail; slow queries; many file reads or checks; sleeps; external
  commands. The probe reports the settings they need in a new message (type 8). `GET /api/recommendations`.
- Memory per function: the memory gained between two samples is charged to the stack that ran, for a flame
  graph and a call graph sized by memory allocated (who allocates), and Memory columns in the call tree and
  Functions view.
- Timeline view: one request over time as a flame chart, above lanes with its I/O on the same axis.
  `GET /api/timeline/{id}`.
- More waits recorded: Redis (phpredis) and Memcached commands, AMQP messages, external commands (`proc_open`,
  `shell_exec`, `exec`, `system`, `passthru`, `popen`) and sleeps (`sleep`, `usleep`, `time_nanosleep`,
  `time_sleep_until`).
- Profiling from the browser without an extension: the `nebula_profile` cookie triggers a profile like the
  header (with `nebula.trigger_key` as its value when set); the **Browser** button gives a bookmark that sets and
  clears it.
- A profiled web request answers with `X-Nebula-Request: <id>`, and `nebula_request_id()` returns it.
  `integrations/` puts a link to the profile in the Symfony web profiler and in Laravel Debugbar.
- `nebula curl URL`: profiles a request from a terminal or CI and prints a summary; `--assert .nebula.yaml`
  checks performance budgets (`wall: < 150ms`, `sql.count: < 20`, `calls[...]`) and fails the job when one is
  exceeded. In the agent's packages and Docker image.
- The agent reads its socket without waiting for the store, and the probe waits up to 2 ms to send the begin and
  end of a request: under bursts of concurrent requests, the kernel's queue of 10 datagrams dropped some.

## 1.3.0

- SQL queries, HTTP calls and file reads (I/O view): each with its text, duration, status and the PHP code
  that made it, for PDO, mysqli, pgsql, curl (Guzzle included, through `curl_multi`) and `file_get_contents` /
  `file_put_contents`. The same statement with other values is one row; one run 5 times or more from the same
  place in a request is flagged as a loop (N+1). A timeline lists the events of a request in order.
  `nebula.io_events=0` turns them off. Protocol: message types 6 (frames) and 7 (events).
- Exact call counts for those functions, always, without `nebula.call_stats`. They are wrapped, not observed:
  requests that are not profiled still run at full speed.
- Call graph: one box per function and one arrow per caller → callee, the hot path in orange; click a function
  to follow its callers and callees.
- Profiles kept on disk (`-data-dir`, `/var/lib/nebula` in the package and the Docker image) and reloaded when
  the agent starts.
- Links to what is on screen: the address keeps the view and the selected request (`#io&request=ID`), **Copy
  link** copies it; adding `&hot` unfolds the call tree along the most expensive path.
- `-ui-password` (or `NEBULA_UI_PASSWORD`) protects the interface and the API, for an agent others can reach.
- `install.sh`: PHP 8.5 quotes the paths printed by `php --ini`.
- Request ids start from a random counter in each PHP thread, and the agent takes a second begin with the same id
  for a new request: a restarted PHP reuses thread ids, and its requests mixed with the previous process's.

## 1.2.0

- Thread-safe PHP: FrankenPHP in classic and in worker mode, where each request served by the worker script
  is a profile of its own; concurrent requests on different threads stay apart. Release builds `-zts`.
- Readable framework profiles: the call tree and flame graph fold the frames libraries chain internally
  (Group libraries), colour frames by owner (your code, Twig templates, each library, PHP), use short names, and
  name compiled Twig templates after their file.
- `install.sh` installs the agent and the right extension for each PHP, checked against `SHA256SUMS`.
- `-app-namespace` names the application's namespaces (`App` by default).
- Requests carry the PHP thread id, in the field that held the process id (the same without ZTS).

## 1.1.0

- Workers and other long-running scripts: `nebula_start($label)` and `nebula_stop()` make one profile per job.
- Requests are listed as running, done or interrupted: the probe sends a heartbeat every second, so a process
  that was killed or crashed no longer leaves a request running forever.
- Fix: a child of `pcntl_fork()` hung at exit when its parent was being profiled.
- An agent skips message types it does not know instead of counting them as malformed.

## 1.0.0

First public release, gathering the earlier `nebula` and `flownebula` prototypes into one project.

- Extension: sampling through the engine interrupt, without hooking function calls; profiling by header (with
  an optional key), environment variable or sample rate; exact call counts on demand (`nebula.call_stats`).
- Agent: single static binary with the web interface embedded: flame graph, call tree, functions, endpoints,
  comparison, folded export, JSON API.
- PHP 8.2 to 8.5, PHP-FPM, CLI and built-in server, Linux amd64 and arm64; packages, Docker image and a demo.
