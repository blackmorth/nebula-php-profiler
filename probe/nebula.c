#include "php.h"
#include "php_nebula.h"
#include "sampler.h"
#include "ringbuf.h"

PHP_MINIT_FUNCTION(nebula)
{
    nebula_ring_init();
    return SUCCESS;
}

PHP_RINIT_FUNCTION(nebula)
{
    nebula_sampler_start();
    return SUCCESS;
}

PHP_RSHUTDOWN_FUNCTION(nebula)
{
    nebula_sampler_stop();
    return SUCCESS;
}

zend_module_entry nebula_module_entry = {
    STANDARD_MODULE_HEADER,
    "nebula",
    NULL,
    PHP_MINIT(nebula),
    NULL,
    PHP_RINIT(nebula),
    PHP_RSHUTDOWN(nebula),
    NULL,
    "0.2.0",
    STANDARD_MODULE_PROPERTIES
};

ZEND_GET_MODULE(nebula)
