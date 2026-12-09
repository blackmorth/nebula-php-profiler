# Changelog

## Unreleased

- Links to what is on screen: the address keeps the view and the selected request
  (`#tree&request=ID`); adding `&hot` unfolds the call tree along the most expensive path.
- `install.sh`: PHP 8.5 quotes the paths printed by `php --ini`.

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
