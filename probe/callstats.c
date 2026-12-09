#include "callstats.h"
#include "sampler.h"
#include "stack.h"
#include "protocol.h"

#include "Zend/zend_observer.h"

typedef struct {
    zend_string *name;
    uint64_t     calls;
    uint64_t     wall_ns;  /* inclusive */
    uint64_t     self_ns;  /* minus the time of the observed calls it made */
    uint64_t     max_ns;
    int64_t      memory;   /* net bytes allocated during the calls */
} call_stat;

typedef struct {
    zend_execute_data *ex;
    call_stat         *stat;
    uint64_t           start_ns;
    uint64_t           children_ns;
    size_t             start_memory;
} open_call;

#define MAX_OPEN_CALLS 1024

ZEND_TLS HashTable  stats;          /* zend_function pointer -> call_stat */
ZEND_TLS bool       stats_ready;
ZEND_TLS open_call  open_calls[MAX_OPEN_CALLS];
ZEND_TLS int        open_depth;
ZEND_TLS int        skipped_depth;  /* calls past MAX_OPEN_CALLS, ignored */

static void stat_dtor(zval *zv)
{
    call_stat *stat = Z_PTR_P(zv);
    zend_string_release(stat->name);
    efree(stat);
}

static call_stat *stat_for(zend_execute_data *ex)
{
    zend_ulong key = (zend_ulong)(uintptr_t)ex->func;
    call_stat *stat = zend_hash_index_find_ptr(&stats, key);
    if (stat) {
        return stat;
    }
    char name[NEBULA_MAX_FRAME_NAME];
    size_t len = nebula_frame_name(ex, nebula_is_outermost(ex), name, sizeof(name));
    stat = ecalloc(1, sizeof(*stat));
    stat->name = zend_string_init(name, len, 0);
    zend_hash_index_add_new_ptr(&stats, key, stat);
    return stat;
}

static void observer_begin(zend_execute_data *ex)
{
    if (!nebula_request.active || !stats_ready) {
        return;
    }
    if (open_depth >= MAX_OPEN_CALLS) {
        skipped_depth++;
        return;
    }
    open_call *call = &open_calls[open_depth++];
    call->ex = ex;
    call->stat = stat_for(ex);
    call->children_ns = 0;
    call->start_memory = zend_memory_usage(0);
    call->start_ns = nebula_mono_ns();
}

static void observer_end(zend_execute_data *ex, zval *return_value)
{
    (void)return_value;
    if (!nebula_request.active || !stats_ready) {
        return;
    }
    if (skipped_depth > 0) {
        skipped_depth--;
        return;
    }
    /* Usually the top call; generators and fibers can end calls out of order. */
    int slot = open_depth - 1;
    while (slot >= 0 && open_calls[slot].ex != ex) {
        slot--;
    }
    if (slot < 0) {
        return;
    }
    uint64_t now = nebula_mono_ns();
    open_call *call = &open_calls[slot];
    uint64_t elapsed = now - call->start_ns;
    call_stat *stat = call->stat;
    stat->calls++;
    stat->wall_ns += elapsed;
    stat->self_ns += elapsed > call->children_ns ? elapsed - call->children_ns : 0;
    if (elapsed > stat->max_ns) {
        stat->max_ns = elapsed;
    }
    stat->memory += (int64_t)zend_memory_usage(0) - (int64_t)call->start_memory;

    open_depth = slot;
    if (slot > 0) {
        open_calls[slot - 1].children_ns += elapsed;
    }
}

static zend_observer_fcall_handlers observer_init(zend_execute_data *ex)
{
    /* Internal functions are seen by sampling; observing them would cost far more. */
    if (!ex->func || ex->func->type != ZEND_USER_FUNCTION) {
        return (zend_observer_fcall_handlers){NULL, NULL};
    }
    return (zend_observer_fcall_handlers){observer_begin, observer_end};
}

void nebula_callstats_minit(void)
{
    zend_observer_fcall_register(observer_init);
}

void nebula_callstats_request_start(void)
{
    zend_hash_init(&stats, 256, NULL, stat_dtor, 0);
    stats_ready = true;
    open_depth = 0;
    skipped_depth = 0;
}

ZEND_TLS uint8_t dgram[NEBULA_DGRAM_MAX];

static void start_message(nebula_writer *w, uint64_t request_id)
{
    nebula_writer_init(w, dgram, sizeof(dgram), NEBULA_MSG_CALL_STATS);
    nebula_put_u64(w, request_id);
}

void nebula_callstats_request_end(uint64_t request_id)
{
    if (!stats_ready) {
        return;
    }
    /* Entries are spread over as many datagrams as needed; each one stands alone. */
    nebula_writer w;
    start_message(&w, request_id);
    size_t entries = 0;
    call_stat *stat;
    ZEND_HASH_FOREACH_PTR(&stats, stat) {
        if (stat->calls == 0) {
            continue;
        }
        size_t need = 2 + ZSTR_LEN(stat->name) + 5 * 8;
        if (nebula_writer_room(&w) < need && entries > 0) {
            nebula_transport_send(&w);
            start_message(&w, request_id);
            entries = 0;
        }
        nebula_put_str(&w, ZSTR_VAL(stat->name), ZSTR_LEN(stat->name));
        nebula_put_u64(&w, stat->calls);
        nebula_put_u64(&w, stat->wall_ns);
        nebula_put_u64(&w, stat->self_ns);
        nebula_put_u64(&w, stat->max_ns);
        nebula_put_u64(&w, (uint64_t)stat->memory);
        entries++;
    } ZEND_HASH_FOREACH_END();
    if (entries > 0) {
        nebula_transport_send(&w);
    }
    zend_hash_destroy(&stats);
    stats_ready = false;
}
