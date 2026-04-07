#ifndef NEBULA_SAMPLER_H
#define NEBULA_SAMPLER_H

#include <stdatomic.h>
#include <stdbool.h>
#include "Zend/zend_execute.h"

extern atomic_int nebula_tick;
extern _Atomic bool nebula_sampling_enabled;

void nebula_check_trigger(void);
void nebula_sampler_start();
void nebula_sampler_stop();
void nebula_sample_now(zend_execute_data *ex);

#endif