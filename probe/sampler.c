#include "sampler.h"
#include "stack.h"
#include "ringbuf.h"
#include <pthread.h>
#include <time.h>
#include <unistd.h>
#include "php.h"
#include "php_globals.h"
#include "php_variables.h"
#include "zend_API.h"
#include "zend_hash.h"
#include "zend_types.h"
#include <string.h>

_Atomic int nebula_tick = 0;

static pthread_t sampler_thread;
/* FIX: atomic_int pour éviter le data race thread PHP / thread sampler */
static atomic_int running = 0;
/* FIX: _Atomic bool pour la visibilité cross-thread */
_Atomic bool nebula_sampling_enabled = false;

static uint64_t now_ns()
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + ts.tv_nsec;
}

static void *nebula_thread_fn(void *arg)
{
    struct timespec ts;
    ts.tv_sec = 0;
    ts.tv_nsec = 1 * 1000 * 1000; // 1ms

    /* FIX: lecture atomique */
    while (atomic_load_explicit(&running, memory_order_acquire)) {
        nanosleep(&ts, NULL);
        atomic_store(&nebula_tick, 1);
    }
    return NULL;
}

void nebula_sample_now(zend_execute_data *ex)
{
    if (!ex || !nebula_ring) return;

    nebula_event_t ev;
    ev.ts = now_ns();
    ev.stack_hash = nebula_stack_hash(ex);
    memset(ev.stack, 0, sizeof(ev.stack));

    int written = nebula_stack_trace(ex, ev.stack, sizeof(ev.stack));

    /* FIX: détecter la troncature — si on a rempli tout le buffer, la trace
       est probablement coupée. */
    ev.truncated = (written == (int)sizeof(ev.stack) - 1) ? 1 : 0;

    nebula_ring_push(ev);
}

void nebula_sampler_start()
{
    /* FIX: compare_exchange pour éviter un double-start */
    int expected = 0;
    if (!atomic_compare_exchange_strong(&running, &expected, 1)) return;
    pthread_create(&sampler_thread, NULL, nebula_thread_fn, NULL);
}

void nebula_sampler_stop()
{
    int expected = 1;
    if (!atomic_compare_exchange_strong(&running, &expected, 0)) return;
    pthread_join(sampler_thread, NULL);
}

void nebula_check_trigger(void)
{
    atomic_store(&nebula_sampling_enabled, false);

    if (!zend_is_auto_global_str(ZEND_STRL("_SERVER"))) {
        return;
    }

    zval *server = zend_hash_str_find(&EG(symbol_table), ZEND_STRL("_SERVER"));
    if (!server || Z_TYPE_P(server) != IS_ARRAY) {
        return;
    }

    zval *header = zend_hash_str_find(Z_ARRVAL_P(server), ZEND_STRL("HTTP_X_NEBULA_PROFILE"));
    if (header && Z_TYPE_P(header) == IS_STRING && Z_STRLEN_P(header) > 0) {
        atomic_store(&nebula_sampling_enabled, true);
        return;
    }

    char *env = getenv("NEBULA_PROFILE");
    if (env && env[0] != '\0') {
        atomic_store(&nebula_sampling_enabled, true);
    }
}