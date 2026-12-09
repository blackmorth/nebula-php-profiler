# Changelog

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
