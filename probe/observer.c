#include "observer.h"
#include "sampler.h"
#include <string.h>
#include <time.h>

HashTable nebula_call_stats;
bool      nebula_observer_active = false;

/*
 * Stockage des données par-frame.
 *
 * ZEND_OBSERVER_DATA est une macro interne du moteur Zend, non accessible
 * depuis une extension PHP normale (réservée aux Zend extensions comme
 * OPcache/Xdebug). On utilise à la place une HashTable indexée par
 * execute_data (pointeur → nebula_frame_t *). Allouée dans l'arène de la
 * requête via un simple tableau de pointeurs.
 *
 * Implémentation : stack d'appels locale (tableau fixe) car PHP maintient
 * lui-même la pile d'exécution. On empile à begin, on dépile à end.
 * La profondeur max est bornée par NEBULA_FRAME_STACK_MAX.
 */
#define NEBULA_FRAME_STACK_MAX 512

typedef struct {
    zend_execute_data *ex;
    nebula_frame_t     frame;
} nebula_frame_slot_t;

static nebula_frame_slot_t frame_stack[NEBULA_FRAME_STACK_MAX];
static int frame_stack_top = 0;

/* ── helpers temps ─────────────────────────────────────────────────── */

static inline uint64_t obs_wall_ns(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + ts.tv_nsec;
}

static inline uint64_t obs_cpu_ns(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_THREAD_CPUTIME_ID, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + ts.tv_nsec;
}

/* ── clé de lookup ─────────────────────────────────────────────────── */

static const char *make_key(zend_function *f, char *buf, size_t buf_size)
{
    if (!f) return "unknown";

    const char *fn  = f->common.function_name
                      ? ZSTR_VAL(f->common.function_name) : "{main}";
    const char *cls = (f->common.scope && f->common.scope->name)
                      ? ZSTR_VAL(f->common.scope->name) : NULL;

    if (cls) {
        snprintf(buf, buf_size, "%s::%s", cls, fn);
    } else {
        snprintf(buf, buf_size, "%s", fn);
    }
    return buf;
}

/* ── observer handlers ─────────────────────────────────────────────── */

void nebula_observer_begin(zend_execute_data *ex)
{
    /*
     * Filtrage : si la requête n'est pas profilée, on ne fait rien.
     * Les handlers begin/end sont appelés à chaque invocation de la
     * fonction, donc c'est ici qu'on filtre (pas dans fcall_init qui
     * n'est appelé qu'une fois par fonction au chargement de l'op_array).
     */
    if (!atomic_load_explicit(&nebula_sampling_enabled, memory_order_relaxed)) {
        return;
    }

    if (frame_stack_top >= NEBULA_FRAME_STACK_MAX) {
        return; /* stack overflow de notre structure interne → on ignore */
    }

    frame_stack[frame_stack_top].ex             = ex;
    frame_stack[frame_stack_top].frame.wall_start = obs_wall_ns();
    frame_stack[frame_stack_top].frame.cpu_start  = obs_cpu_ns();
    frame_stack[frame_stack_top].frame.mem_start  = (zend_long)zend_memory_usage(0);
    frame_stack_top++;
}

void nebula_observer_end(zend_execute_data *ex, zval *retval)
{
    /*
     * On cherche notre slot depuis le haut de la stack.
     * En pratique c'est presque toujours le dernier slot (appels imbriqués
     * classiques), mais on protège contre les cas avec exceptions/bailout.
     */
    int slot = -1;
    for (int i = frame_stack_top - 1; i >= 0; i--) {
        if (frame_stack[i].ex == ex) {
            slot = i;
            break;
        }
    }
    if (slot < 0) return; /* begin ignoré (sampling pas actif, ou overflow) */

    nebula_frame_t *frame = &frame_stack[slot].frame;

    uint64_t  wall_elapsed = obs_wall_ns()  - frame->wall_start;
    uint64_t  cpu_elapsed  = obs_cpu_ns()   - frame->cpu_start;
    zend_long mem_delta    = (zend_long)zend_memory_usage(0) - frame->mem_start;

    /* Retirer le slot : décaler les entrées au-dessus vers le bas */
    for (int i = slot; i < frame_stack_top - 1; i++) {
        frame_stack[i] = frame_stack[i + 1];
    }
    frame_stack_top--;

    zend_function *f = ex->func;
    if (!f) return;

    char key_buf[256];
    const char *key = make_key(f, key_buf, sizeof(key_buf));
    size_t key_len  = strlen(key);

    nebula_call_stat_t *stat = zend_hash_str_find_ptr(&nebula_call_stats, key, key_len);
    if (!stat) {
        nebula_call_stat_t new_stat = {
            .call_count      = 0,
            .total_wall_ns   = 0,
            .total_cpu_ns    = 0,
            .min_wall_ns     = UINT64_MAX,
            .max_wall_ns     = 0,
            .total_mem_delta = 0,
        };
        stat = zend_hash_str_update_mem(&nebula_call_stats, key, key_len,
                                        &new_stat, sizeof(new_stat));
    }
    if (!stat) return;

    stat->call_count++;
    stat->total_wall_ns   += wall_elapsed;
    stat->total_cpu_ns    += cpu_elapsed;
    stat->total_mem_delta += (uint64_t)(mem_delta > 0 ? mem_delta : 0);
    if (wall_elapsed < stat->min_wall_ns) stat->min_wall_ns = wall_elapsed;
    if (wall_elapsed > stat->max_wall_ns) stat->max_wall_ns = wall_elapsed;
}

/* ── init du callback observer ─────────────────────────────────────── */

static zend_observer_fcall_handlers nebula_observer_fcall_init(zend_execute_data *ex)
{
    /*
     * N'observer que les fonctions userland PHP (ZEND_USER_FUNCTION).
     * Les fonctions C internes sont déjà annotées [c] dans le sampler.
     *
     * Note : ce callback est appelé UNE SEULE FOIS par fonction (au premier
     * appel / à la résolution du runtime cache). On retourne toujours les
     * handlers — le filtrage par requête se fait dans begin() via
     * nebula_sampling_enabled.
     */
    if (!ex->func || ex->func->type != ZEND_USER_FUNCTION) {
        return (zend_observer_fcall_handlers){NULL, NULL};
    }

    return (zend_observer_fcall_handlers){
        .begin = nebula_observer_begin,
        .end   = nebula_observer_end,
    };
}

/* ── lifecycle ─────────────────────────────────────────────────────── */

void nebula_observer_init(void)
{
    zend_hash_init(&nebula_call_stats, 256, NULL, NULL, 0);
    frame_stack_top = 0;
    zend_observer_fcall_register(nebula_observer_fcall_init);
    nebula_observer_active = true;
}

void nebula_observer_shutdown(void)
{
    zend_hash_destroy(&nebula_call_stats);
    nebula_observer_active = false;
}

void nebula_call_stats_reset(void)
{
    zend_hash_clean(&nebula_call_stats);
    frame_stack_top = 0;
}