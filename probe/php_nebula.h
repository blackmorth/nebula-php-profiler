#ifndef PHP_NEBULA_H
#define PHP_NEBULA_H

#include "php.h"

#define PHP_NEBULA_VERSION "1.9.4"

extern zend_module_entry nebula_module_entry;
#define phpext_nebula_ptr &nebula_module_entry

ZEND_BEGIN_MODULE_GLOBALS(nebula)
    /* INI settings, see nebula.ini */
    bool       enabled;
    zend_long  sample_interval_us;
    char      *socket_path;
    char      *trigger_key;
    char      *site;
    double     sample_rate;
    bool       call_stats;
    bool       io_events;
ZEND_END_MODULE_GLOBALS(nebula)

ZEND_EXTERN_MODULE_GLOBALS(nebula)
#define NEBULA_G(v) ZEND_MODULE_GLOBALS_ACCESSOR(nebula, v)

#endif
