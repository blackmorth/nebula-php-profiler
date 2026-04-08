#include "callstats_shm.h"
#include "observer.h"
#include "sampler.h"
#include "transport.h"
#include <string.h>
#include <stdlib.h>

/*
 * nebula_flush_call_stats — sérialise les call stats et les envoie
 * via le transport UDS à RSHUTDOWN.
 *
 * Format du payload MsgTypeCallStats :
 *   [0..7]  request_id  (uint64 LE)
 *   [8..]   tableau de nebula_call_entry_t
 */
void nebula_flush_call_stats(void)
{
    uint32_t count = zend_hash_num_elements(&nebula_call_stats);
    if (count == 0) return;

    /* Limiter pour rester sous le seuil UDS (~200KB) */
    if (count > NEBULA_CALLS_MAX_ENTRIES)
        count = NEBULA_CALLS_MAX_ENTRIES;

    size_t payload_size = 8 + count * sizeof(nebula_call_entry_t);
    uint8_t *buf = malloc(payload_size);
    if (!buf) return;

    /* request_id en little-endian */
    uint64_t rid = atomic_load(&nebula_request_id);
    memcpy(buf, &rid, 8);

    uint32_t idx = 0;
    zend_string *key;
    nebula_call_stat_t *stat;

    ZEND_HASH_FOREACH_STR_KEY_PTR(&nebula_call_stats, key, stat) {
        if (idx >= count) break;
        if (!key || !stat || stat->call_count == 0) continue;

        nebula_call_entry_t *entry = (nebula_call_entry_t *)(buf + 8 + idx * sizeof(nebula_call_entry_t));
        memset(entry, 0, sizeof(*entry));
        strncpy(entry->name, ZSTR_VAL(key), NEBULA_CALLS_KEY_SIZE - 1);
        entry->call_count      = stat->call_count;
        entry->total_wall_ns   = stat->total_wall_ns;
        entry->total_cpu_ns    = stat->total_cpu_ns;
        entry->min_wall_ns     = stat->min_wall_ns == UINT64_MAX ? 0 : stat->min_wall_ns;
        entry->max_wall_ns     = stat->max_wall_ns;
        entry->total_mem_delta = (int64_t)stat->total_mem_delta;
        idx++;
    } ZEND_HASH_FOREACH_END();

    /* Ajuster la taille au nombre réel d'entrées écrites */
    size_t real_size = 8 + idx * sizeof(nebula_call_entry_t);
    nebula_transport_send_callstats(buf, real_size);

    free(buf);
}

/* Init vide — plus de shm à ouvrir */
int nebula_calls_shm_init(void) { return 0; }
