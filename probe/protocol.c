#include "protocol.h"

#include <errno.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <unistd.h>

void nebula_writer_init(nebula_writer *w, uint8_t *buf, size_t cap, uint8_t msg_type)
{
    w->buf = buf;
    w->cap = cap;
    w->len = 0;
    w->overflow = false;
    nebula_put_u8(w, NEBULA_MAGIC_0);
    nebula_put_u8(w, NEBULA_MAGIC_1);
    nebula_put_u8(w, NEBULA_PROTOCOL_VERSION);
    nebula_put_u8(w, msg_type);
}

static inline bool reserve(nebula_writer *w, size_t n)
{
    if (w->overflow || w->len + n > w->cap) {
        w->overflow = true;
        return false;
    }
    return true;
}

void nebula_put_u8(nebula_writer *w, uint8_t v)
{
    if (reserve(w, 1)) {
        w->buf[w->len++] = v;
    }
}

void nebula_put_u16(nebula_writer *w, uint16_t v)
{
    if (reserve(w, 2)) {
        w->buf[w->len++] = (uint8_t)v;
        w->buf[w->len++] = (uint8_t)(v >> 8);
    }
}

void nebula_put_u32(nebula_writer *w, uint32_t v)
{
    if (reserve(w, 4)) {
        for (int i = 0; i < 4; i++) {
            w->buf[w->len++] = (uint8_t)(v >> (8 * i));
        }
    }
}

void nebula_put_u64(nebula_writer *w, uint64_t v)
{
    if (reserve(w, 8)) {
        for (int i = 0; i < 8; i++) {
            w->buf[w->len++] = (uint8_t)(v >> (8 * i));
        }
    }
}

void nebula_put_str(nebula_writer *w, const char *s, size_t len)
{
    if (len > UINT16_MAX) {
        len = UINT16_MAX;
    }
    if (reserve(w, 2 + len)) {
        nebula_put_u16(w, (uint16_t)len);
        if (len > 0) {
            memcpy(w->buf + w->len, s, len);
            w->len += len;
        }
    }
}

size_t nebula_writer_room(const nebula_writer *w)
{
    return w->overflow ? 0 : w->cap - w->len;
}

static int socket_fd = -1;
static struct sockaddr_un agent_addr;
static socklen_t agent_addr_len;

void nebula_transport_open(const char *socket_path)
{
    if (socket_fd >= 0 || !socket_path || !socket_path[0]) {
        return;
    }
    if (strlen(socket_path) >= sizeof(agent_addr.sun_path)) {
        return;
    }
    memset(&agent_addr, 0, sizeof(agent_addr));
    agent_addr.sun_family = AF_UNIX;
    strcpy(agent_addr.sun_path, socket_path);
    agent_addr_len = (socklen_t)sizeof(agent_addr);

    socket_fd = socket(AF_UNIX, SOCK_DGRAM | SOCK_NONBLOCK | SOCK_CLOEXEC, 0);
    if (socket_fd < 0) {
        return;
    }
    /* Room for bursts of samples while the agent catches up. */
    int sndbuf = 1 << 20;
    setsockopt(socket_fd, SOL_SOCKET, SO_SNDBUF, &sndbuf, sizeof(sndbuf));
}

void nebula_transport_close(void)
{
    if (socket_fd >= 0) {
        close(socket_fd);
        socket_fd = -1;
    }
}

bool nebula_transport_send(const nebula_writer *w)
{
    if (socket_fd < 0 || w->overflow) {
        return false;
    }
    ssize_t sent;
    do {
        sent = sendto(socket_fd, w->buf, w->len, MSG_DONTWAIT,
                      (const struct sockaddr *)&agent_addr, agent_addr_len);
    } while (sent < 0 && errno == EINTR);
    return sent == (ssize_t)w->len;
}
