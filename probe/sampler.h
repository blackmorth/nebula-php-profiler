#ifndef NEBULA_SAMPLER_H
#define NEBULA_SAMPLER_H

#include "php.h"

/* Thread-safe builds reach their executor globals through this per-file cache (defined in nebula.c). */
#if defined(ZTS) && defined(COMPILE_DL_NEBULA)
ZEND_TSRMLS_CACHE_EXTERN()
#endif
#include <stdbool.h>
#include <stdint.h>

/* State of the profiled request. One per process: the probe supports non-thread-safe PHP only. */
typedef struct {
    bool     active;
    uint64_t id;
    uint64_t start_mono_ns;
    uint64_t start_cpu_ns;
    uint64_t interval_ns;
    uint32_t samples;
    uint32_t dropped;
} nebula_request_t;

/* The request profiled on this PHP thread (one per process without ZTS). */
extern ZEND_EXT_TLS nebula_request_t nebula_request;

uint64_t nebula_mono_ns(void);
uint64_t nebula_cpu_ns(void);
uint64_t nebula_wall_ns(void);

void nebula_sampler_minit(void);
void nebula_sampler_mshutdown(void);

/* Starts the timer thread that asks the engine for a sample every interval. */
void nebula_sampler_start(uint64_t interval_ns);
/* Stops it; returns once the thread is gone. */
void nebula_sampler_stop(void);

#endif
