#ifndef NEBULA_RINGBUF_H
#define NEBULA_RINGBUF_H

#include <stdint.h>
#include <stdatomic.h>

#define NEBULA_CAPACITY 65536 // 64k events

typedef struct {
    uint64_t ts;
    uint64_t stack_hash;
    char stack[512];
} nebula_event_t;

typedef struct {
    atomic_uint_least64_t write_pos;
    atomic_uint_least64_t read_pos;
    nebula_event_t buffer[NEBULA_CAPACITY];
} nebula_ring_t;

extern nebula_ring_t *nebula_ring;

int nebula_ring_init();
int nebula_ring_push(nebula_event_t ev);

#endif
