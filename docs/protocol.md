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
| request id | u64 | pid in the high 32 bits, per-process counter in the low ones |
| pid | u32 | |
| interval | u64 | nanoseconds between two timer ticks |
| start | u64 | wall clock, nanoseconds since the Unix epoch |
| sapi | string | `fpm-fcgi`, `cli`, `cli-server`… |
| method | string | empty in the CLI |
| uri | string | `REQUEST_URI`, or the script path in the CLI |

## 2 · sample

| Field | Type | |
|---|---|---|
| request id | u64 | |
| offset | u64 | nanoseconds since the start of the request |
| weight | u32 | timer ticks since the previous sample; wall time = weight × interval |
| cpu | u64 | CPU nanoseconds used by the request so far |
| memory | u64 | `memory_get_usage()` at the sample |
| frame count | u16 | at most 128 |
| frames | string × count | root first: `{main}`, `Class::method`, `function`, `{closure}`, `include file.php`, `[truncated]` |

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

## Compatibility

A new field or message type means a new protocol version. The agent refuses other versions and counts those
datagrams as malformed (`/api/status`), so a mismatched probe and agent show up instead of producing wrong data.
