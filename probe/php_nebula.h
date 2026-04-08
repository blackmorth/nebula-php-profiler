#ifndef PHP_NEBULA_H
#define PHP_NEBULA_H

extern zend_module_entry nebula_module_entry;
#define phpext_nebula_ptr &nebula_module_entry

/* Globals PHP pour les paramètres INI */
ZEND_BEGIN_MODULE_GLOBALS(nebula)
    zend_long sample_interval_ms;
    char     *socket_path;
ZEND_END_MODULE_GLOBALS(nebula)

ZEND_EXTERN_MODULE_GLOBALS(nebula)
#define NEBULA_G(v) ZEND_MODULE_GLOBALS_ACCESSOR(nebula, v)

#endif
