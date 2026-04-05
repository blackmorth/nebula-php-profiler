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
static int running = 0;
bool nebula_sampling_enabled = false;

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

    while (running) {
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
    nebula_stack_trace(ex, ev.stack, sizeof(ev.stack));

    nebula_ring_push(ev);
}

void nebula_sampler_start()
{
    if (running) return;
    running = 1;
    pthread_create(&sampler_thread, NULL, nebula_thread_fn, NULL);
}

void nebula_sampler_stop()
{
    if (!running) return;
    running = 0;
    pthread_join(sampler_thread, NULL);
}

void nebula_check_trigger(void)
{
    nebula_sampling_enabled = false;

    // Force $_SERVER initialization
    if (!zend_is_auto_global_str(ZEND_STRL("_SERVER"))) {
        return;
    }

    zval *server = zend_hash_str_find(&EG(symbol_table), ZEND_STRL("_SERVER"));
    if (!server || Z_TYPE_P(server) != IS_ARRAY) {
        return;
    }

    // Check header
    zval *header = zend_hash_str_find(Z_ARRVAL_P(server), ZEND_STRL("HTTP_X_NEBULA_PROFILE"));
    if (header && Z_TYPE_P(header) == IS_STRING && Z_STRLEN_P(header) > 0) {
        nebula_sampling_enabled = true;
        return;
    }

    // Check environment variable
    char *env = getenv("NEBULA_PROFILE");
    if (env && env[0] != '\0') {
        nebula_sampling_enabled = true;
    }
}
