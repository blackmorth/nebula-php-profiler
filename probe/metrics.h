#ifndef NEBULA_METRICS_H
#define NEBULA_METRICS_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

#include "protocol.h"

/*
 * The application's own counters, nebula_count('emails.sent'): plain C, without PHP, so that it is tested on its
 * own (tests/probe-unit/metrics_test.c). nebula.c keeps one table per PHP thread and sends it at the end of a
 * profiled unit (message 9, docs/protocol.md).
 */

/* Enough for the counters of an application, and all of them fit one datagram. */
#define NEBULA_MAX_METRICS     64
#define NEBULA_MAX_METRIC_NAME 100

typedef struct {
    char     name[NEBULA_MAX_METRIC_NAME];
    uint8_t  len;
    uint64_t value;
} nebula_metric;

typedef struct {
    nebula_metric entries[NEBULA_MAX_METRICS];
    uint32_t      count;
} nebula_metrics;

typedef enum {
    NEBULA_METRIC_ADDED,
    NEBULA_METRIC_BAD_NAME, /* empty, or longer than NEBULA_MAX_METRIC_NAME */
    NEBULA_METRIC_FULL,     /* a new name past NEBULA_MAX_METRICS */
} nebula_metric_result;

void nebula_metrics_reset(nebula_metrics *m);

/* Adds by to the counter name, created at 0 when new; a counter stops at UINT64_MAX rather than wrap. */
nebula_metric_result nebula_metrics_add(nebula_metrics *m, const char *name, size_t len, uint64_t by);

/* Appends the counters to a metrics message: name and value each, in the order they were first counted. */
void nebula_metrics_write(const nebula_metrics *m, nebula_writer *w);

#endif
