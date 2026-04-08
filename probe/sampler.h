#ifndef NEBULA_SAMPLER_H
#define NEBULA_SAMPLER_H

#include <stdatomic.h>
#include <stdbool.h>
#include <stdint.h>
#include "Zend/zend_execute.h"

extern atomic_int  nebula_tick;
extern _Atomic bool nebula_sampling_enabled;

/* request_id courant — incrémenté à chaque RINIT, lu dans sampler */
extern _Atomic uint64_t nebula_request_id;

/* URI de la requête courante — rempli dans nebula_check_trigger */
extern char nebula_current_uri[128];

/* cpu_ns de début de requête (CLOCK_THREAD_CPUTIME_ID) */
extern uint64_t nebula_request_cpu_start;

void nebula_check_trigger(void);
void nebula_sampler_start(void);
void nebula_sampler_stop(void);
void nebula_sample_now(zend_execute_data *ex);

#endif