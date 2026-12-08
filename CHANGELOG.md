# Changelog

## 1.0.0

First public release, gathering the earlier `nebula` and `flownebula` prototypes into one project.

- Extension: sampling through the engine interrupt, without hooking function calls; profiling by header (with
  an optional key), environment variable or sample rate; exact call counts on demand (`nebula.call_stats`).
- Agent: single static binary with the web interface embedded: flame graph, call tree, functions, endpoints,
  comparison, folded export, JSON API.
- PHP 8.2 to 8.5, PHP-FPM, CLI and built-in server, Linux amd64 and arm64; packages, Docker image and a demo.
