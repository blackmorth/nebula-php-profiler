#ifndef NEBULA_JIT_H
#define NEBULA_JIT_H

#include <stdbool.h>

/*
 * Whether the samples may be taken under the JIT in use. PHP's JIT in any mode but tracing (opcache.jit=function,
 * or a CRTO number whose trigger digit T is not 5) resumes the code wrongly after an engine interrupt: a function
 * returns a wrong result, or loops on "Undefined variable" warnings. Reproduced on PHP 8.2 to 8.5 without Nebula,
 * with pcntl signals, which raise the same interrupt. Sampling raises it every interval, so it is turned off under
 * those modes. Plain C, tested on its own (tests/probe-unit/jit_test.c).
 */

typedef enum {
    NEBULA_JIT_OFF,
    NEBULA_JIT_TRACING,
    NEBULA_JIT_UNSAFE, /* function JIT, or a value not understood: assumed unsafe */
} nebula_jit_mode;

/* From opcache.jit and opcache.jit_buffer_size, for an OPcache that is on; NULL values read as not set. */
nebula_jit_mode nebula_jit_mode_of(const char *jit, const char *buffer_size);

#endif
