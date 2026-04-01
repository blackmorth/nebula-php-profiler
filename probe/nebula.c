#include "php.h"
#include "php_nebula.h"
#include "sampler.h"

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
    NULL,
    NULL,
    PHP_RINIT(nebula),
    PHP_RSHUTDOWN(nebula),
    NULL,
    NULL,
    "0.1.0",
    STANDARD_MODULE_PROPERTIES
};

ZEND_GET_MODULE(nebula)
