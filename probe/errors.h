#ifndef NEBULA_ERRORS_H
#define NEBULA_ERRORS_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

#include "protocol.h"

/*
 * The PHP errors (warnings, notices, deprecations...) and the exceptions of a profiled unit, one entry per place
 * they come from, with a count: plain C, without PHP, so that it is tested on its own
 * (tests/probe-unit/errors_test.c). io.c fills it from PHP's error observer and exception hook, and sends it at
 * the end of the unit (message 10, docs/protocol.md). A deprecation raised 10,000 times in a loop is one entry.
 */

#define NEBULA_MAX_ERROR_SITES   100
#define NEBULA_MAX_ERROR_MESSAGE 1000
#define NEBULA_MAX_ERROR_FILE    512
#define NEBULA_MAX_ERROR_FRAMES  48

typedef enum {
    NEBULA_ERROR_LEFT_OUT  = 0, /* on the wire only: the errors of sites past NEBULA_MAX_ERROR_SITES */
    NEBULA_ERROR_PHP       = 1,
    NEBULA_ERROR_EXCEPTION = 2,
} nebula_error_kind;

typedef struct {
    uint8_t  kind;
    uint16_t type;            /* E_WARNING, E_DEPRECATED...; 0 for an exception */
    uint32_t line;
    uint32_t count;
    uint64_t first_offset_ns; /* since the start of the unit */
    uint16_t file_len;
    uint16_t message_len;
    uint16_t frame_count;
    char     file[NEBULA_MAX_ERROR_FILE];
    char     message[NEBULA_MAX_ERROR_MESSAGE]; /* the first one raised there */
    uint32_t frames[NEBULA_MAX_ERROR_FRAMES];   /* the PHP code of the first one, innermost first */
} nebula_error_site;

typedef struct {
    nebula_error_site *sites; /* the caller's storage, of capacity entries */
    uint32_t           capacity;
    uint32_t           count;
    uint64_t           left_out; /* errors of new sites past capacity */
} nebula_errors;

void nebula_errors_reset(nebula_errors *e, nebula_error_site *storage, uint32_t capacity);

/*
 * Counts an error at its site (kind, type, file, line). Returns the site when the error is the first raised
 * there, for the caller to record its frames; NULL when the site was known, or when there is no room left.
 * Longer files and messages are cut.
 */
nebula_error_site *nebula_errors_add(nebula_errors *e, uint8_t kind, uint16_t type, const char *file, size_t file_len,
                                     uint32_t line, const char *message, size_t message_len, uint64_t offset_ns);

/*
 * Appends sites to an errors message, from *next on, as many as the datagram holds, then the entry of the errors
 * left out once every site is written. Returns true when everything is written; else the caller sends the
 * datagram and calls again.
 */
bool nebula_errors_write(const nebula_errors *e, nebula_writer *w, uint32_t *next);

#endif
