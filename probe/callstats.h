#ifndef NEBULA_CALLSTATS_H
#define NEBULA_CALLSTATS_H

#include "php.h"

/*
 * Exact call counts and timings per PHP function, through the observer API. Sampling says where the time
 * goes; these counts say how often (an N+1 query loop shows up as a function called 500 times). Observing
 * calls slows the profiled requests, and, merely by being registered, every user function call (less under
 * PHP-FPM and Apache, see observer_init), so it only runs with nebula.call_stats=1.
 */
void nebula_callstats_minit(void);
void nebula_callstats_request_start(void);
/* Sends the counts of the request to the agent and frees them. */
void nebula_callstats_request_end(uint64_t request_id);

#endif
