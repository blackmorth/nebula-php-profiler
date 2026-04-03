#ifndef NEBULA_SAMPLER_H
#define NEBULA_SAMPLER_H

#include <stdatomic.h>
#include "Zend/zend_execute.h"

extern atomic_int nebula_tick;

void nebula_sampler_start();
void nebula_sampler_stop();
void nebula_sample_now(zend_execute_data *ex);

#endif
