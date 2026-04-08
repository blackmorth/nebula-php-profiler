#include "sampler.h"
#include "stack.h"
#include "ringbuf.h"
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

_Atomic int         nebula_tick             = 0;
_Atomic bool        nebula_sampling_enabled = false;
_Atomic uint64_t    nebula_request_id       = 0;
char                nebula_current_uri[128] = {0};
uint64_t            nebula_request_cpu_start = 0;

static pthread_t  sampler_thread;
static atomic_int running = 0;

/* ── helpers temps ─────────────────────────────────────────────────── */

static uint64_t now_ns_wall(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + ts.tv_nsec;
}

/*
 * Temps CPU consommé par ce thread depuis le début de la requête.
 * CLOCK_THREAD_CPUTIME_ID mesure le temps où le thread est effectivement
 * sur le CPU — ignorant les sleeps, attentes réseau, locks, etc.
 * wall_ns >> cpu_ns → frame principalement I/O-bound ou en attente.
 * wall_ns ≈ cpu_ns → frame CPU-bound.
 */
static uint64_t now_ns_cpu(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_THREAD_CPUTIME_ID, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + ts.tv_nsec;
}

/* ── thread sampler ────────────────────────────────────────────────── */

static void *nebula_thread_fn(void *arg)
{
    struct timespec ts = { .tv_sec = 0, .tv_nsec = 1 * 1000 * 1000 }; // 1ms
    while (atomic_load_explicit(&running, memory_order_acquire)) {
        nanosleep(&ts, NULL);
        atomic_store(&nebula_tick, 1);
    }
    return NULL;
}

/* ── capture d'un sample ───────────────────────────────────────────── */

void nebula_sample_now(zend_execute_data *ex)
{
    if (!ex || !nebula_ring) return;

    nebula_event_t ev;
    memset(&ev, 0, sizeof(ev));

    /* timing */
    ev.ts     = now_ns_wall();
    ev.cpu_ns = now_ns_cpu() - nebula_request_cpu_start;

    /* identification requête */
    ev.request_id  = atomic_load_explicit(&nebula_request_id, memory_order_relaxed);
    ev.stack_hash  = nebula_stack_hash(ex);

    /* mémoire PHP allouée à cet instant
     * zend_memory_usage(0) retourne la mémoire allouée sans compter les
     * blocs libérés mais non retournés à l'OS (réelle consommation Zend MM). */
    ev.memory_bytes = (uint64_t)zend_memory_usage(0);

    /* URI de la requête courante */
    strncpy(ev.uri, nebula_current_uri, sizeof(ev.uri) - 1);

    /* stack trace — retourne la profondeur réelle */
    int written = nebula_stack_trace(ex, ev.stack, sizeof(ev.stack), &ev.stack_depth);
    ev.truncated = (written == (int)sizeof(ev.stack) - 1) ? 1 : 0;

    nebula_ring_push(ev);
}

/* ── cycle de vie sampler ──────────────────────────────────────────── */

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

/* ── trigger + collecte des métadonnées requête ────────────────────── */

void nebula_check_trigger(void)
{
    atomic_store(&nebula_sampling_enabled, false);
    memset(nebula_current_uri, 0, sizeof(nebula_current_uri));

    if (!zend_is_auto_global_str(ZEND_STRL("_SERVER"))) goto check_env;

    {
        zval *server = zend_hash_str_find(&EG(symbol_table), ZEND_STRL("_SERVER"));
        if (!server || Z_TYPE_P(server) != IS_ARRAY) goto check_env;

        /* header de déclenchement */
        zval *header = zend_hash_str_find(Z_ARRVAL_P(server),
                            ZEND_STRL("HTTP_X_NEBULA_PROFILE"));
        if (header && Z_TYPE_P(header) == IS_STRING && Z_STRLEN_P(header) > 0) {
            atomic_store(&nebula_sampling_enabled, true);
        }

        /* REQUEST_URI — sert à ségréger les profils par endpoint côté agent */
        zval *uri = zend_hash_str_find(Z_ARRVAL_P(server), ZEND_STRL("REQUEST_URI"));
        if (uri && Z_TYPE_P(uri) == IS_STRING) {
            strncpy(nebula_current_uri, Z_STRVAL_P(uri), sizeof(nebula_current_uri) - 1);
        } else {
            /* CLI ou script direct : utiliser le script filename */
            zval *sf = zend_hash_str_find(Z_ARRVAL_P(server), ZEND_STRL("SCRIPT_FILENAME"));
            if (sf && Z_TYPE_P(sf) == IS_STRING) {
                strncpy(nebula_current_uri, Z_STRVAL_P(sf), sizeof(nebula_current_uri) - 1);
            }
        }
    }

check_env:
    {
        char *env = getenv("NEBULA_PROFILE");
        if (env && env[0] != '\0') {
            atomic_store(&nebula_sampling_enabled, true);
        }
    }

    if (atomic_load(&nebula_sampling_enabled)) {
        /* Nouveau request_id et baseline CPU pour cette requête */
        atomic_fetch_add_explicit(&nebula_request_id, 1, memory_order_relaxed);
        nebula_request_cpu_start = now_ns_cpu();
    }
}
