#include "php.h"
#include "php_nebula.h"
#include "sampler.h"
#include "transport.h"
#include "observer.h"
#include "callstats_shm.h"
#include <stdatomic.h>

PHP_INI_BEGIN()
    /* Intervalle d'échantillonnage en ms. Défaut 1ms.
     * Augmenter pour les scripts longs (5-10ms pour des appels de 5 min). */
    STD_PHP_INI_ENTRY("nebula.sample_interval_ms", "1",
        PHP_INI_SYSTEM, OnUpdateLong,
        sample_interval_ms, zend_nebula_globals, nebula_globals)

    /* Chemin du socket UDS. Doit correspondre à NEBULA_SOCK_PATH côté agent. */
    STD_PHP_INI_ENTRY("nebula.socket_path", "/run/nebula/nebula.sock",
        PHP_INI_SYSTEM, OnUpdateString,
        socket_path, zend_nebula_globals, nebula_globals)
PHP_INI_END()

ZEND_DECLARE_MODULE_GLOBALS(nebula)

static void (*orig_execute_ex)(zend_execute_data *execute_data);

static void nebula_execute_ex(zend_execute_data *execute_data)
{
    if (nebula_sampling_enabled && atomic_exchange(&nebula_tick, 0) == 1) {
        nebula_sample_now(execute_data);
    }
    orig_execute_ex(execute_data);
}

PHP_GINIT_FUNCTION(nebula)
{
    nebula_globals->sample_interval_ms = 1;
    nebula_globals->socket_path = NULL;
}

PHP_MINIT_FUNCTION(nebula)
{
    REGISTER_INI_ENTRIES();

    /* Créer le répertoire du socket si absent */
    /* (l'agent le crée aussi, mais la probe peut démarrer avant) */

    nebula_transport_init();
    nebula_observer_init();

    orig_execute_ex = zend_execute_ex;
    zend_execute_ex = nebula_execute_ex;

    return SUCCESS;
}

PHP_MSHUTDOWN_FUNCTION(nebula)
{
    zend_execute_ex = orig_execute_ex;
    nebula_observer_shutdown();
    nebula_transport_close();
    UNREGISTER_INI_ENTRIES();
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
    "0.5.0",
    PHP_MODULE_GLOBALS(nebula),
    PHP_GINIT(nebula),
    NULL, NULL,
    STANDARD_MODULE_PROPERTIES_EX
};

ZEND_GET_MODULE(nebula)
