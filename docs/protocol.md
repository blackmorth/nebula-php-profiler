# Wire protocol (version 2)

The extension sends one Unix datagram (`SOCK_DGRAM`) per message to the agent socket, without waiting for an
answer. Sends never block: when the socket is missing or its buffer is full, the message is dropped and the
probe counts the loss. Encoder: `probe/protocol.c`; decoder and reference encoder: `agent/internal/protocol`.

Every integer is little-endian. A string is a `u16` byte length followed by the bytes (UTF-8 as PHP has it, no
terminator). A datagram stays under 65 000 bytes.

## Header

| Offset | Type | Value |
|---|---|---|
| 0 | 2 bytes | `N` `B` |
| 2 | u8 | protocol version, `2` |
| 3 | u8 | message type |

## 1 · request begin

| Field | Type | |
|---|---|---|
| request id | u64 | thread id in the high 32 bits, per-thread counter in the low ones |
| pid | u32 | id of the PHP thread (`gettid()`): the process id without ZTS, where PHP has one thread |
| interval | u64 | nanoseconds between two timer ticks |
| start | u64 | wall clock, nanoseconds since the Unix epoch |
| sapi | string | `fpm-fcgi`, `cli`, `cli-server`… |
| method | string | empty in the CLI |
| uri | string | `REQUEST_URI`, or the script path in the CLI |

## 2 · sample

One datagram per sample. The probe sends them in bursts of up to eight, at most 100 ms after the
first of a burst, and the last ones before the request's end message.

| Field | Type | |
|---|---|---|
| request id | u64 | |
| offset | u64 | nanoseconds since the start of the request |
| weight | u32 | timer ticks since the previous sample; wall time = weight × interval |
| cpu | u64 | CPU nanoseconds used by the request so far |
| memory | u64 | `memory_get_usage()` at the sample |
| frame count | u16 | at most 128 |
| frames | string × count | root first: `{main}`, `Class::method`, `function`, `{closure}`, `include file.php`, `eval()`, `[truncated]` |

## 3 · request end

| Field | Type | |
|---|---|---|
| request id | u64 | |
| wall | u64 | nanoseconds from start to end |
| cpu | u64 | CPU nanoseconds |
| peak memory | u64 | `memory_get_peak_usage()` |
| samples | u32 | samples sent |
| dropped | u32 | samples lost (socket missing or full) |
| status | u16 | HTTP status, 0 in the CLI |

## 4 · call stats

Sent at the end of a request when `nebula.call_stats=1`, split over as many datagrams as needed; each datagram
stands alone and the agent adds them up.

| Field | Type | |
|---|---|---|
| request id | u64 | |
| entries | repeated until the end of the datagram | |
| · name | string | as in frames |
| · calls | u64 | |
| · wall | u64 | inclusive nanoseconds over all calls |
| · self | u64 | wall minus the observed calls it made |
| · max | u64 | slowest single call |
| · memory | i64 | net bytes allocated |

## 5 · heartbeat

Sent every second by the sampling thread while a request is profiled, even when PHP is blocked in a long call
and takes no sample. The agent reports a request that has been silent for three seconds as interrupted: its
process was killed or crashed and the end message will not come.

| Field | Type | |
|---|---|---|
| request id | u64 | |

## 6 · frames

Names of the PHP functions that events refer to, sent once per request and function. A frames datagram always
leaves before the first events datagram that uses its ids.

| Field | Type | |
|---|---|---|
| request id | u64 | |
| entries | repeated until the end of the datagram | |
| · id | u32 | from 0, per request |
| · name | string | as in samples |

## 7 · events

Database queries, HTTP calls and file accesses (probe/io.c lists the functions observed), sent in batches while
the request runs and at its end. Past 10,000 events in a request, the probe only counts them: a last entry of
kind 0 carries their number in its duration field.

| Field | Type | |
|---|---|---|
| request id | u64 | |
| entries | repeated until the end of the datagram | |
| · kind | u8 | 1 SQL, 2 HTTP, 3 file, 4 cache (Redis, Memcached), 5 queue (AMQP), 6 external command, 7 sleep; 0 events left out |
| · offset | u64 | nanoseconds since the start of the request |
| · duration | u64 | nanoseconds; for a `curl_multi` transfer, from `curl_multi_add_handle` to `curl_multi_remove_handle` |
| · status | u16 | 1: the call failed (exception, `false` except for a cache or queue, no HTTP response); else the HTTP status of a curl call; else 0 |
| · label | string | the SQL, URL, path, command, or `GET key` for a cache, `usleep(15000)` for a sleep; at most 4,000 bytes |
| · frame count | u16 | |
| · frames | u32 × count | ids of the PHP functions that made the call, innermost first, user code only |

The functions observed also get exact call counts, sent as call stats (type 4) named after the function
(`PDOStatement::execute`, `curl_exec`...), whatever `nebula.call_stats` says.

## 8 · facts

The settings of the PHP that runs the request, sent after its begin message; the agent's recommendations read
them. Keys are left out when they do not apply (no OPcache settings without OPcache, no `xdebug.mode` without
Xdebug).

| Field | Type | |
|---|---|---|
| request id | u64 | |
| entries | repeated until the end of the datagram | |
| · key | string | `php.version`, `opcache` (`on`, `off`, `missing`), `opcache.validate_timestamps`, `opcache.revalidate_freq`, `opcache.jit`, `opcache.jit_buffer_size`, `xdebug.mode`, `APP_ENV`, `APP_DEBUG`, `samples` (`off: opcache.jit` when the probe does not sample), `parent` (the id of the profile that called this request, from its `X-Nebula-Parent` header), `site` (`nebula.site`, else the request's `Host` header) |
| · value | string | |

## 9 · metrics

The application's own counters, `nebula_count()`, sent at the end of a unit that counted something, before its
end message: the totals, each name once.

| Field | Type | |
|---|---|---|
| request id | u64 | |
| entries | repeated until the end of the datagram | |
| · name | string | at most 100 bytes, 64 names per unit |
| · value | u64 | |

## 10 · errors

The PHP errors (warnings, notices, deprecations, fatal errors) and exceptions of a unit, sent at its end, after
its last frames and events and before its end message: one entry per site, where a site is the kind, the type,
the file and the line. PHP's error observer sees an error before the application's error handler and whatever
`error_reporting` says; the exception hook sees every throw, caught or not. At most 100 sites per unit: the errors
of further sites are counted in a last entry of kind 0. Entries that do not fit a datagram go on in another.

| Field | Type | |
|---|---|---|
| request id | u64 | |
| entries | repeated until the end of the datagram | |
| · kind | u8 | 1 PHP error, 2 exception; 0 the errors of sites left out, in count |
| · type | u16 | `E_WARNING`, `E_DEPRECATED`... (PHP's values); 0 for an exception |
| · count | u32 | times raised at that site in the unit |
| · first offset | u64 | nanoseconds from the start of the unit to the first one |
| · message | string | the first one's, at most 1,000 bytes; `Class: message` for an exception |
| · file | string | where it was raised (where the exception was created), at most 512 bytes |
| · line | u32 | |
| · frame count | u16 | |
| · frames | u32 × count | ids of the PHP functions of the first one (frames, type 6), innermost first, user code only |

## Compatibility

Changing a message means a new protocol version. The agent refuses other versions and counts those datagrams
as malformed (`/api/status`), so a mismatched probe and agent show up instead of producing wrong data.

New message types are added without changing the version: an agent skips the types it does not know, so a
newer probe still works with an older agent. Heartbeats (type 5) came in 1.1.0, frames and events (types 6 and
7) in 1.3.0, facts (type 8) in 1.4.0, metrics (type 9) in 1.6.0, errors (type 10) in 1.7.0.

The agent's socket holds few datagrams (`net.unix.max_dgram_qlen`, 10 by default): the probe never waits for
samples and events, which are dropped and counted when the socket is full, but waits up to 2 ms to send the
begin, facts, metrics and end of a request.
