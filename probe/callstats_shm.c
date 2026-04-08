#include "callstats_shm.h"
#include "observer.h"
#include "sampler.h"
#include <sys/mman.h>
#include <fcntl.h>
#include <unistd.h>
#include <string.h>

nebula_calls_shm_t *nebula_calls_shm = NULL;

int nebula_calls_shm_init(void)
{
    int fd = shm_open("/nebula_calls", O_RDWR, 0600);
    int is_new = 0;

    if (fd < 0) {
        fd = shm_open("/nebula_calls", O_CREAT | O_RDWR, 0600);
        if (fd < 0) return -1;
        is_new = 1;
    }

    size_t size = sizeof(nebula_calls_shm_t);
    if (is_new && ftruncate(fd, size) != 0) { close(fd); return -2; }

    nebula_calls_shm = mmap(NULL, size, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
    close(fd);

    if (nebula_calls_shm == MAP_FAILED) { nebula_calls_shm = NULL; return -3; }
    if (is_new) memset(nebula_calls_shm, 0, size);

    return 0;
}

/*
 * nebula_flush_call_stats — appelé à RSHUTDOWN.
 *
 * Sérialise nebula_call_stats (HashTable) dans le shm partagé avec l'agent.
 * Protocole seq_write/seq_commit :
 *   1. Incrémenter seq_write → l'agent sait qu'une écriture est en cours
 *   2. Écrire les données
 *   3. Incrémenter seq_commit → l'agent sait que les données sont prêtes
 */
void nebula_flush_call_stats(void)
{
    if (!nebula_calls_shm) return;

    uint64_t seq = atomic_fetch_add_explicit(
                       &nebula_calls_shm->seq_write, 1, memory_order_acq_rel) + 1;

    uint64_t count = 0;
    zend_string *key;
    nebula_call_stat_t *stat;

    ZEND_HASH_FOREACH_STR_KEY_PTR(&nebula_call_stats, key, stat) {
        if (count >= NEBULA_CALLS_MAX_ENTRIES) break;
        if (!key || !stat) continue;

        nebula_call_entry_t *entry = &nebula_calls_shm->entries[count];
        strncpy(entry->name, ZSTR_VAL(key), NEBULA_CALLS_KEY_SIZE - 1);
        entry->name[NEBULA_CALLS_KEY_SIZE - 1] = '\0';
        entry->call_count      = stat->call_count;
        entry->total_wall_ns   = stat->total_wall_ns;
        entry->total_cpu_ns    = stat->total_cpu_ns;
        entry->min_wall_ns     = stat->min_wall_ns == UINT64_MAX ? 0 : stat->min_wall_ns;
        entry->max_wall_ns     = stat->max_wall_ns;
        entry->total_mem_delta = (int64_t)stat->total_mem_delta;
        count++;
    } ZEND_HASH_FOREACH_END();

    atomic_store_explicit(&nebula_calls_shm->entry_count,  count,      memory_order_relaxed);
    atomic_store_explicit(&nebula_calls_shm->request_id,
        atomic_load(&nebula_request_id), memory_order_relaxed);

    /* barrière release : toutes les écritures ci-dessus sont visibles
     * avant que seq_commit soit mis à jour */
    atomic_store_explicit(&nebula_calls_shm->seq_commit, seq, memory_order_release);
}