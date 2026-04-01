#ifndef NEBULA_RINGBUF_H
#define NEBULA_RINGBUF_H

#include <stdint.h>

typedef struct {
    uint64_t ts;
    uint64_t stack_hash;
} nebula_event_t;

#endif
