#include "php.h"
#include "php_nebula.h"
#include "sampler.h"
#include "ringbuf.h"
#include "observer.h"
#include "callstats_shm.h"
#include <stdatomic.h>

static void (*orig_execute_ex)(zend_execute_data *execute_data);

static void nebula_execute_ex(zend_execute_data *execute_data)
{
    if (nebula_sampling_enabled && atomic_exchange(&nebula_tick, 0) == 1) {
        nebula_sample_now(execute_data);
    }
    orig_execute_ex(execute_data);
}

PHP_MINIT_FUNCTION(nebula)
{
    nebula_ring_init();
    nebula_calls_shm_init();
    nebula_observer_init();

    orig_execute_ex = zend_execute_ex;
    zend_execute_ex = nebula_execute_ex;

    return SUCCESS;
}

PHP_MSHUTDOWN_FUNCTION(nebula)
{
    zend_execute_ex = orig_execute_ex;
    nebula_observer_shutdown();
    return SUCCESS;
}

PHP_RINIT_FUNCTION(nebula)
{
    nebula_check_trigger();
    if (nebula_sampling_enabled) {
        atomic_store(&nebula_tick, 0);
        nebula_sampler_start();
        nebula_call_stats_reset();
    }
    return SUCCESS;
}

PHP_RSHUTDOWN_FUNCTION(nebula)
{
    if (nebula_sampling_enabled) {
        nebula_sampler_stop();
        nebula_flush_call_stats();
    }
    return SUCCESS;
}

zend_module_entry nebula_module_entry = {
    STANDARD_MODULE_HEADER,
    "nebula",
    NULL,
    PHP_MINIT(nebula),
    PHP_MSHUTDOWN(nebula),
    PHP_RINIT(nebula),
    PHP_RSHUTDOWN(nebula),
    NULL,
    "0.4.0",
    STANDARD_MODULE_PROPERTIES
};

ZEND_GET_MODULE(nebula)