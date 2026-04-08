#include "sampler.h"
#include "stack.h"
#include "transport.h"
#include <pthread.h>
#include <time.h>
#include <unistd.h>
#include <string.h>
#include "php.h"
#include "php_globals.h"
#include "php_variables.h"
#include "zend_API.h"
#include "zend_hash.h"
#include "zend_types.h"

_Atomic int          nebula_tick              = 0;
_Atomic bool         nebula_sampling_enabled  = false;
_Atomic uint64_t     nebula_request_id        = 0;
char                 nebula_current_uri[128]  = {0};
uint64_t             nebula_request_cpu_start = 0;

static pthread_t  sampler_thread;
static atomic_int running = 0;

static uint64_t now_ns_wall(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + ts.tv_nsec;
}

static uint64_t now_ns_cpu(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_THREAD_CPUTIME_ID, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + ts.tv_nsec;
}

static void *nebula_thread_fn(void *arg)
{
    /* Intervalle configurable via ini nebula.sample_interval_ms (défaut 1ms) */
    long interval_ms = 1; /* sera lu depuis les globals PHP si on a accès */
    struct timespec ts = {
        .tv_sec  = 0,
        .tv_nsec = interval_ms * 1000 * 1000
    };
    while (atomic_load_explicit(&running, memory_order_acquire)) {
        nanosleep(&ts, NULL);
        atomic_store(&nebula_tick, 1);
    }
    return NULL;
}

void nebula_sample_now(zend_execute_data *ex)
{
    if (!ex) return;

    nebula_event_t ev;
    memset(&ev, 0, sizeof(ev));

    ev.ts            = now_ns_wall();
    ev.cpu_ns        = now_ns_cpu() - nebula_request_cpu_start;
    ev.request_id    = atomic_load_explicit(&nebula_request_id, memory_order_relaxed);
    ev.stack_hash    = nebula_stack_hash(ex);
    ev.memory_bytes  = (uint64_t)zend_memory_usage(0);

    strncpy(ev.uri, nebula_current_uri, sizeof(ev.uri) - 1);

    int written = nebula_stack_trace(ex, ev.stack, sizeof(ev.stack), &ev.stack_depth);
    ev.truncated = (written == (int)sizeof(ev.stack) - 1) ? 1 : 0;

    /* Envoyer via UDS — non-bloquant, drop silencieux si agent absent */
    nebula_transport_send(&ev);
}

void nebula_sampler_start(void)
{
    int expected = 0;
    if (!atomic_compare_exchange_strong(&running, &expected, 1)) return;
    pthread_create(&sampler_thread, NULL, nebula_thread_fn, NULL);
}

void nebula_sampler_stop(void)
{
    int expected = 1;
    if (!atomic_compare_exchange_strong(&running, &expected, 0)) return;
    pthread_join(sampler_thread, NULL);
}

void nebula_check_trigger(void)
{
    atomic_store(&nebula_sampling_enabled, false);
    memset(nebula_current_uri, 0, sizeof(nebula_current_uri));

    if (!zend_is_auto_global_str(ZEND_STRL("_SERVER"))) goto check_env;

    {
        zval *server = zend_hash_str_find(&EG(symbol_table), ZEND_STRL("_SERVER"));
        if (!server || Z_TYPE_P(server) != IS_ARRAY) goto check_env;

        zval *header = zend_hash_str_find(Z_ARRVAL_P(server),
                           ZEND_STRL("HTTP_X_NEBULA_PROFILE"));
        if (header && Z_TYPE_P(header) == IS_STRING && Z_STRLEN_P(header) > 0)
            atomic_store(&nebula_sampling_enabled, true);

        zval *uri = zend_hash_str_find(Z_ARRVAL_P(server), ZEND_STRL("REQUEST_URI"));
        if (uri && Z_TYPE_P(uri) == IS_STRING)
            strncpy(nebula_current_uri, Z_STRVAL_P(uri), sizeof(nebula_current_uri) - 1);
        else {
            zval *sf = zend_hash_str_find(Z_ARRVAL_P(server), ZEND_STRL("SCRIPT_FILENAME"));
            if (sf && Z_TYPE_P(sf) == IS_STRING)
                strncpy(nebula_current_uri, Z_STRVAL_P(sf), sizeof(nebula_current_uri) - 1);
        }
    }

check_env:
    {
        char *env = getenv("NEBULA_PROFILE");
        if (env && env[0] != '\0')
            atomic_store(&nebula_sampling_enabled, true);
    }

    if (atomic_load(&nebula_sampling_enabled)) {
        atomic_fetch_add_explicit(&nebula_request_id, 1, memory_order_relaxed);
        nebula_request_cpu_start = now_ns_cpu();
    }
}
