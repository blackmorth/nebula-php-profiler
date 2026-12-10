/*
 * Unit tests of probe/protocol.c: the encoding of docs/protocol.md, byte by byte, and the socket to the agent.
 * protocol.c needs no PHP, so these build with any C compiler, under AddressSanitizer and UBSan.
 * Usage: make probe-test
 */
#ifndef _GNU_SOURCE
# define _GNU_SOURCE
#endif
#include "../../probe/protocol.h"

#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/uio.h>
#include <sys/un.h>
#include <unistd.h>

static int failures;

#define CHECK(cond)                                                                                \
    do {                                                                                           \
        if (!(cond)) {                                                                             \
            fprintf(stderr, "%s:%d: %s: expected %s\n", __FILE__, __LINE__, __func__, #cond);      \
            failures++;                                                                            \
        }                                                                                          \
    } while (0)

#define CHECK_BYTES(got, want, n) CHECK(memcmp((got), (want), (n)) == 0)

static void test_header_and_little_endian_integers(void)
{
    uint8_t buf[64];
    nebula_writer w;
    nebula_writer_init(&w, buf, sizeof(buf), NEBULA_MSG_SAMPLE);
    nebula_put_u8(&w, 0xAB);
    nebula_put_u16(&w, 0x0102);
    nebula_put_u32(&w, 0x01020304);
    nebula_put_u64(&w, 0x0102030405060708ULL);
    const uint8_t want[] = {'N', 'B', 2, NEBULA_MSG_SAMPLE, 0xAB, 0x02, 0x01, 0x04, 0x03, 0x02, 0x01,
                            0x08, 0x07, 0x06, 0x05, 0x04, 0x03, 0x02, 0x01};
    CHECK(!w.overflow);
    CHECK(w.len == sizeof(want));
    CHECK_BYTES(buf, want, sizeof(want));
}

static void test_strings_are_length_prefixed(void)
{
    uint8_t buf[32];
    nebula_writer w;
    nebula_writer_init(&w, buf, sizeof(buf), NEBULA_MSG_FRAMES);
    nebula_put_str(&w, "App::run", 8);
    nebula_put_str(&w, "", 0);
    const uint8_t want[] = {8, 0, 'A', 'p', 'p', ':', ':', 'r', 'u', 'n', 0, 0};
    CHECK(w.len == 4 + sizeof(want));
    CHECK_BYTES(buf + 4, want, sizeof(want));
}

/* A string longer than a u16 can say is cut to 65535 bytes, never sent with a wrong length. */
static void test_long_strings_are_cut_to_their_length_field(void)
{
    size_t cap = 4 + 2 + 70000;
    uint8_t *buf = malloc(cap);
    char *text = malloc(70000);
    memset(text, 'x', 70000);
    nebula_writer w;
    nebula_writer_init(&w, buf, cap, NEBULA_MSG_EVENTS);
    nebula_put_str(&w, text, 70000);
    CHECK(!w.overflow);
    CHECK(buf[4] == 0xFF && buf[5] == 0xFF);
    CHECK(w.len == 4 + 2 + 65535);
    free(text);
    free(buf);
}

static void test_u32_array_writes_what_u32_writes(void)
{
    const uint32_t values[] = {0, 1, 0xDEADBEEF, 0xFFFFFFFF, 42};
    uint8_t one_by_one[64], at_once[64];
    nebula_writer a, b;
    nebula_writer_init(&a, one_by_one, sizeof(one_by_one), NEBULA_MSG_EVENTS);
    nebula_writer_init(&b, at_once, sizeof(at_once), NEBULA_MSG_EVENTS);
    for (size_t i = 0; i < 5; i++) {
        nebula_put_u32(&a, values[i]);
    }
    nebula_put_u32_array(&b, values, 5);
    CHECK(a.len == b.len);
    CHECK_BYTES(one_by_one, at_once, a.len);
}

/* Past the capacity nothing is written, and the message is marked so that it is never sent half-built. */
static void test_overflow_stops_writing_and_sticks(void)
{
    uint8_t buf[16];
    memset(buf, 0xEE, sizeof(buf));
    nebula_writer w;
    nebula_writer_init(&w, buf, 10, NEBULA_MSG_SAMPLE);
    CHECK(nebula_writer_room(&w) == 6);
    nebula_put_u32(&w, 1);
    nebula_put_u32(&w, 2); /* 4 + 4 + 4 > 10 */
    CHECK(w.overflow);
    CHECK(w.len == 8);
    CHECK(nebula_writer_room(&w) == 0);
    nebula_put_u8(&w, 3); /* would fit, but the message is already broken */
    CHECK(w.len == 8);
    const uint32_t many[] = {1, 2};
    nebula_put_u32_array(&w, many, 2);
    nebula_put_str(&w, "x", 1);
    CHECK(w.len == 8);
    for (size_t i = 10; i < sizeof(buf); i++) {
        CHECK(buf[i] == 0xEE);
    }
}

/* ── the socket ──────────────────────────────────────────────────────────── */

static char socket_path[108];

/* An agent: a datagram socket bound to socket_path. */
static int agent_listen(void)
{
    unlink(socket_path);
    int fd = socket(AF_UNIX, SOCK_DGRAM | SOCK_CLOEXEC, 0);
    struct sockaddr_un addr = {.sun_family = AF_UNIX};
    strcpy(addr.sun_path, socket_path);
    if (fd < 0 || bind(fd, (struct sockaddr *)&addr, sizeof(addr)) != 0) {
        perror("agent socket");
        exit(2);
    }
    struct timeval timeout = {1, 0};
    setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &timeout, sizeof(timeout));
    return fd;
}

static ssize_t agent_receive(int fd, uint8_t *buf, size_t cap)
{
    return recv(fd, buf, cap, 0);
}

static void message(nebula_writer *w, uint8_t *buf, size_t cap, uint64_t request_id)
{
    nebula_writer_init(w, buf, cap, NEBULA_MSG_HEARTBEAT);
    nebula_put_u64(w, request_id);
}

static void test_send_reaches_the_agent(void)
{
    int agent = agent_listen();
    nebula_transport_open(socket_path);
    uint8_t buf[64], got[64];
    nebula_writer w;
    message(&w, buf, sizeof(buf), 7);
    CHECK(nebula_transport_send(&w));
    CHECK(agent_receive(agent, got, sizeof(got)) == (ssize_t)w.len);
    CHECK_BYTES(got, buf, w.len);
    nebula_transport_close();
    close(agent);
}

static void test_a_broken_message_is_never_sent(void)
{
    int agent = agent_listen();
    nebula_transport_open(socket_path);
    uint8_t buf[8];
    nebula_writer w;
    message(&w, buf, sizeof(buf), 7); /* 4 + 8 > 8 */
    CHECK(w.overflow);
    CHECK(!nebula_transport_send(&w));
    nebula_transport_close();
    close(agent);
}

static void test_send_many_sends_each_datagram_alone(void)
{
    int agent = agent_listen();
    nebula_transport_open(socket_path);
    uint8_t bufs[3][32];
    struct iovec datagrams[3];
    for (int i = 0; i < 3; i++) {
        nebula_writer w;
        message(&w, bufs[i], sizeof(bufs[i]), 100 + (uint64_t)i);
        datagrams[i] = (struct iovec){bufs[i], w.len};
    }
    CHECK(nebula_transport_send_many(datagrams, 3) == 3);
    for (int i = 0; i < 3; i++) {
        uint8_t got[32];
        CHECK(agent_receive(agent, got, sizeof(got)) == 12);
        CHECK(got[4] == 100 + i);
    }
    nebula_transport_close();
    close(agent);
}

/* PHP starts before the agent, or runs without it: sends fail at once, never block, and work once it is up. */
static void test_without_an_agent_sends_fail_then_work_when_it_starts(void)
{
    unlink(socket_path);
    nebula_transport_open(socket_path);
    uint8_t buf[32];
    nebula_writer w;
    message(&w, buf, sizeof(buf), 1);
    CHECK(!nebula_transport_send(&w));
    CHECK(!nebula_transport_send_control(&w));
    int agent = agent_listen();
    CHECK(nebula_transport_send(&w));
    uint8_t got[32];
    CHECK(agent_receive(agent, got, sizeof(got)) == (ssize_t)w.len);
    nebula_transport_close();
    close(agent);
}

/* The agent restarts: its socket is a new one at the same path; the probe connects to it again. */
static void test_reconnects_when_the_agent_restarts(void)
{
    int agent = agent_listen();
    nebula_transport_open(socket_path);
    uint8_t buf[32], got[32];
    nebula_writer w;
    message(&w, buf, sizeof(buf), 1);
    CHECK(nebula_transport_send(&w));
    CHECK(agent_receive(agent, got, sizeof(got)) > 0);

    close(agent);
    agent = agent_listen();
    CHECK(nebula_transport_send(&w));
    CHECK(agent_receive(agent, got, sizeof(got)) == (ssize_t)w.len);

    close(agent);
    agent = agent_listen();
    struct iovec datagram = {buf, w.len};
    CHECK(nebula_transport_send_many(&datagram, 1) == 1);
    CHECK(agent_receive(agent, got, sizeof(got)) == (ssize_t)w.len);
    nebula_transport_close();
    close(agent);
}

int main(void)
{
    snprintf(socket_path, sizeof(socket_path), "/tmp/nebula-probe-test-%d.sock", (int)getpid());
    test_header_and_little_endian_integers();
    test_strings_are_length_prefixed();
    test_long_strings_are_cut_to_their_length_field();
    test_u32_array_writes_what_u32_writes();
    test_overflow_stops_writing_and_sticks();
    test_send_reaches_the_agent();
    test_a_broken_message_is_never_sent();
    test_send_many_sends_each_datagram_alone();
    test_without_an_agent_sends_fail_then_work_when_it_starts();
    test_reconnects_when_the_agent_restarts();
    unlink(socket_path);
    if (failures > 0) {
        fprintf(stderr, "%d failure(s)\n", failures);
        return 1;
    }
    printf("protocol: ok\n");
    return 0;
}
