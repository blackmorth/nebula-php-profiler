#ifndef NEBULA_RINGBUF_H
#define NEBULA_RINGBUF_H

#include <stdint.h>
#include <stdatomic.h>

#define NEBULA_CAPACITY 65536 // 64k events

/* FIX: flag dans la stack string pour signaler une troncature au collecteur.
   Le dernier octet du champ stack est réservé : 1 = tronqué. */
#define NEBULA_STACK_SIZE 512
#define NEBULA_TRUNCATED_MARKER '\x01'

typedef struct {
    uint64_t ts;
    uint64_t stack_hash;
    char     stack[NEBULA_STACK_SIZE];
    uint8_t  truncated; /* FIX: 1 si la stack a été tronquée à 512 octets */
} nebula_event_t;

typedef struct {
    atomic_uint_least64_t write_pos;
    atomic_uint_least64_t commit_pos;
    atomic_uint_least64_t read_pos;
    nebula_event_t buffer[NEBULA_CAPACITY];
} nebula_ring_t;

extern nebula_ring_t *nebula_ring;

int nebula_ring_init();
int nebula_ring_push(nebula_event_t ev);

#endif