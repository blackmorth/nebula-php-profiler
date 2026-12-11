#ifndef NEBULA_PROTOCOL_H
#define NEBULA_PROTOCOL_H

/*
 * Wire protocol between the probe and the agent: one Unix datagram per message.
 * Specification: docs/protocol.md. The Go decoder is agent/internal/protocol.
 *
 * Every integer is little-endian, every string is a u16 length followed by its bytes.
 */

#include <stddef.h>
#include <stdint.h>
#include <stdbool.h>

#define NEBULA_MAGIC_0 'N'
#define NEBULA_MAGIC_1 'B'
#define NEBULA_PROTOCOL_VERSION 2

enum nebula_msg_type {
    NEBULA_MSG_REQUEST_BEGIN = 1,
    NEBULA_MSG_SAMPLE        = 2,
    NEBULA_MSG_REQUEST_END   = 3,
    NEBULA_MSG_CALL_STATS    = 4,
    NEBULA_MSG_HEARTBEAT     = 5,
    NEBULA_MSG_FRAMES        = 6,
    NEBULA_MSG_EVENTS        = 7,
    NEBULA_MSG_FACTS         = 8,
    NEBULA_MSG_METRICS       = 9,
    NEBULA_MSG_ERRORS        = 10,
};

/* Datagrams stay well under the default Unix datagram limits. */
#define NEBULA_DGRAM_MAX 65000

typedef struct {
    uint8_t *buf;
    size_t   cap;
    size_t   len;
    bool     overflow;
} nebula_writer;

void nebula_writer_init(nebula_writer *w, uint8_t *buf, size_t cap, uint8_t msg_type);
void nebula_put_u8(nebula_writer *w, uint8_t v);
void nebula_put_u16(nebula_writer *w, uint16_t v);
void nebula_put_u32(nebula_writer *w, uint32_t v);
void nebula_put_u64(nebula_writer *w, uint64_t v);
/* count u32 at once, as nebula_put_u32 would write them one by one. */
void nebula_put_u32_array(nebula_writer *w, const uint32_t *values, size_t count);
void nebula_put_str(nebula_writer *w, const char *s, size_t len);
/* Room left for payload bytes. */
size_t nebula_writer_room(const nebula_writer *w);

/* Socket handling. Sending never blocks: when the agent is absent or slow, the message is dropped. */
void nebula_transport_open(const char *socket_path);
void nebula_transport_close(void);
/* Returns true when the datagram left, false when it was dropped. */
bool nebula_transport_send(const nebula_writer *w);
/*
 * Sends up to NEBULA_SEND_MANY_MAX datagrams in one system call; returns how many left. Waking the agent is
 * most of the cost of a send, and a batch wakes it once.
 */
#define NEBULA_SEND_MANY_MAX 8
struct iovec;
int nebula_transport_send_many(struct iovec *datagrams, unsigned count);
/* For the beginning, settings and end of a request: waits up to 2 ms for room in the agent's socket. */
bool nebula_transport_send_control(const nebula_writer *w);

#endif
