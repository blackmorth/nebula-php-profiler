/* sendmmsg() */
#ifndef _GNU_SOURCE
# define _GNU_SOURCE
#endif
#include "protocol.h"

#include <errno.h>
#include <pthread.h>
#include <stdatomic.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <sys/uio.h>
#include <time.h>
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

void nebula_put_u32_array(nebula_writer *w, const uint32_t *values, size_t count)
{
    if (!reserve(w, 4 * count)) {
        return;
    }
#if defined(__BYTE_ORDER__) && __BYTE_ORDER__ == __ORDER_LITTLE_ENDIAN__
    memcpy(w->buf + w->len, values, 4 * count);
    w->len += 4 * count;
#else
    for (size_t i = 0; i < count; i++) {
        for (int b = 0; b < 4; b++) {
            w->buf[w->len++] = (uint8_t)(values[i] >> (8 * b));
        }
    }
#endif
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

/*
 * One socket per process, shared by the PHP threads of a ZTS build and the timer threads: sending datagrams
 * on it concurrently is safe; opening and closing are serialised, and socket_fd is published after the
 * address it sends to.
 */
static atomic_int socket_fd = -1;
static struct sockaddr_un agent_addr;
static socklen_t agent_addr_len;
static pthread_mutex_t transport_mutex = PTHREAD_MUTEX_INITIALIZER;

void nebula_transport_open(const char *socket_path)
{
    if (atomic_load(&socket_fd) >= 0 || !socket_path || !socket_path[0]) {
        return;
    }
    if (strlen(socket_path) >= sizeof(agent_addr.sun_path)) {
        return;
    }
    pthread_mutex_lock(&transport_mutex);
    if (atomic_load(&socket_fd) >= 0) {
        pthread_mutex_unlock(&transport_mutex);
        return;
    }
    memset(&agent_addr, 0, sizeof(agent_addr));
    agent_addr.sun_family = AF_UNIX;
    strcpy(agent_addr.sun_path, socket_path);
    agent_addr_len = (socklen_t)sizeof(agent_addr);

    int fd = socket(AF_UNIX, SOCK_DGRAM | SOCK_NONBLOCK | SOCK_CLOEXEC, 0);
    if (fd >= 0) {
        /* Room for bursts of samples while the agent catches up. */
        int sndbuf = 1 << 20;
        setsockopt(fd, SOL_SOCKET, SO_SNDBUF, &sndbuf, sizeof(sndbuf));
        /* Connected, the kernel resolves the socket's path once rather than for every datagram (about half the
         * cost of a send). The agent may not be there yet: then the first send connects. */
        (void)connect(fd, (const struct sockaddr *)&agent_addr, agent_addr_len);
        atomic_store(&socket_fd, fd);
    }
    pthread_mutex_unlock(&transport_mutex);
}

void nebula_transport_close(void)
{
    pthread_mutex_lock(&transport_mutex);
    int fd = atomic_exchange(&socket_fd, -1);
    if (fd >= 0) {
        close(fd);
    }
    pthread_mutex_unlock(&transport_mutex);
}

bool nebula_transport_send(const nebula_writer *w)
{
    int fd = atomic_load(&socket_fd);
    if (fd < 0 || w->overflow) {
        return false;
    }
    ssize_t sent;
    bool reconnected = false;
    for (;;) {
        sent = send(fd, w->buf, w->len, MSG_DONTWAIT);
        if (sent >= 0 || errno == EINTR) {
            if (sent >= 0) {
                break;
            }
            continue;
        }
        /* Not connected yet, or the agent restarted and its socket is a new one: connect again, once. */
        bool lost_peer = errno == ENOTCONN || errno == ECONNREFUSED || errno == EDESTADDRREQ;
        if (!lost_peer || reconnected) {
            break;
        }
        reconnected = true;
        if (connect(fd, (const struct sockaddr *)&agent_addr, agent_addr_len) != 0) {
            break;
        }
    }
    return sent == (ssize_t)w->len;
}

int nebula_transport_send_many(struct iovec *datagrams, unsigned count)
{
    int fd = atomic_load(&socket_fd);
    if (fd < 0 || count == 0) {
        return 0;
    }
    struct mmsghdr messages[NEBULA_SEND_MANY_MAX];
    if (count > NEBULA_SEND_MANY_MAX) {
        count = NEBULA_SEND_MANY_MAX;
    }
    memset(messages, 0, sizeof(messages[0]) * count);
    for (unsigned i = 0; i < count; i++) {
        messages[i].msg_hdr.msg_iov = &datagrams[i];
        messages[i].msg_hdr.msg_iovlen = 1;
    }
    bool reconnected = false;
    for (;;) {
        int sent = sendmmsg(fd, messages, count, MSG_DONTWAIT);
        if (sent >= 0) {
            return sent;
        }
        if (errno == EINTR) {
            continue;
        }
        bool lost_peer = errno == ENOTCONN || errno == ECONNREFUSED || errno == EDESTADDRREQ;
        if (!lost_peer || reconnected) {
            return 0;
        }
        reconnected = true;
        if (connect(fd, (const struct sockaddr *)&agent_addr, agent_addr_len) != 0) {
            return 0;
        }
    }
}

bool nebula_transport_send_control(const nebula_writer *w)
{
    /* The agent's socket holds only a few datagrams (net.unix.max_dgram_qlen); under a burst, wait for it a little,
     * at most 2 ms, rather than lose the beginning or the end of a request. */
    for (int attempt = 0; attempt < 20; attempt++) {
        errno = 0;
        if (nebula_transport_send(w)) {
            return true;
        }
        if (errno != EAGAIN && errno != EWOULDBLOCK) {
            return false;
        }
        struct timespec pause = {0, 100000};
        nanosleep(&pause, NULL);
    }
    return false;
}
