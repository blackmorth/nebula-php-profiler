#ifndef NEBULA_IO_H
#define NEBULA_IO_H

#include "php.h"

/*
 * Database queries, HTTP calls and file reads of a profiled request, each with its text (the SQL, the URL,
 * the path), duration and the PHP call stack that issued it, plus exact call counts of the functions behind
 * them. Sampling shows where the time goes; these events say which query, and how often: an N+1 loop shows up
 * as the same query run 300 times from the same place.
 *
 * Only a short list of internal functions is wrapped (PDO, mysqli, pgsql, curl, file_get_contents...): other
 * calls cost nothing, and wrapped ones only do work in a profiled request. Specification: docs/protocol.md.
 */
void nebula_io_minit(void);
void nebula_io_mshutdown(void);
void nebula_io_request_start(void);
/*
 * The ids of the user functions from a frame outwards, innermost first, at most 48, their names sent with the
 * events' (frames messages); 0 when no profiled request records events.
 */
uint16_t nebula_io_capture_frames(zend_execute_data *from, uint32_t *out);
/* Sends what is left of the request's events and the call counts, then frees them. */
void nebula_io_request_end(uint64_t request_id);

#endif
