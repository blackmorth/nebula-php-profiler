#include "php.h"
#include "php_nebula.h"
#include "sampler.h"
#include "ringbuf.h"
static void (*orig_execute_ex)(zend_execute_data *execute_data);

static void nebula_execute_ex(zend_execute_data *execute_data)
{
    if (nebula_sampling_enabled) {
        nebula_sample_now(execute_data);
    }

    orig_execute_ex(execute_data);
}

PHP_MINIT_FUNCTION(nebula)
{
    nebula_ring_init();

    orig_execute_ex = zend_execute_ex;
    zend_execute_ex = nebula_execute_ex;

    return SUCCESS;
}

PHP_MSHUTDOWN_FUNCTION(nebula)
{
    zend_execute_ex = orig_execute_ex;
    return SUCCESS;
}

PHP_RINIT_FUNCTION(nebula)
{
    nebula_check_trigger();
    return SUCCESS;
}

PHP_RSHUTDOWN_FUNCTION(nebula)
{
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
    "0.3.0",
    STANDARD_MODULE_PROPERTIES
};

ZEND_GET_MODULE(nebula)
