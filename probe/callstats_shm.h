#ifndef NEBULA_CALLSTATS_SHM_H
#define NEBULA_CALLSTATS_SHM_H

#include <stdint.h>
#include <stdatomic.h>

/*
 * Canal de communication pour les call stats (comptage d'appels).
 *
 * Design : un second shm /nebula_calls dédié, distinct du ring buffer
 * de sampling. Pourquoi séparé ?
 *   - Les call stats arrivent en bloc à RSHUTDOWN (pas en continu)
 *   - Les données sont structurées différemment (clé→struct)
 *   - Évite de polluer le ring de sampling avec des events hétérogènes
 *
 * Format du shm :
 *   Header (32 bytes) :
 *     [0..7]   seq_write   : numéro de séquence incrémenté avant écriture
 *     [8..15]  seq_commit  : numéro de séquence incrémenté après écriture
 *     [16..23] request_id  : request_id PHP de la dernière requête écrite
 *     [24..31] entry_count : nombre d'entrées dans le bloc courant
 *
 *   Corps : NEBULA_CALLS_MAX_ENTRIES × nebula_call_entry_t
 *
 * L'agent lit quand seq_write == seq_commit (écriture terminée) et que
 * seq_commit a changé depuis sa dernière lecture.
 *
 * Concurrence : un seul writer (thread PHP, à RSHUTDOWN), un seul reader
 * (agent Go) → pas besoin de CAS complexe, juste les barrières seq.
 */

#define NEBULA_CALLS_MAX_ENTRIES  4096
#define NEBULA_CALLS_KEY_SIZE       96

typedef struct {
    char     name[NEBULA_CALLS_KEY_SIZE]; /* "ClassName::method" ou "fn"   */
    uint64_t call_count;                  /* nombre d'appels                */
    uint64_t total_wall_ns;               /* temps wall cumulé              */
    uint64_t total_cpu_ns;                /* temps CPU cumulé               */
    uint64_t min_wall_ns;                 /* appel le plus rapide           */
    uint64_t max_wall_ns;                 /* appel le plus lent             */
    int64_t  total_mem_delta;             /* delta mémoire cumulé (bytes)   */
} nebula_call_entry_t;

typedef struct {
    atomic_uint_least64_t seq_write;
    atomic_uint_least64_t seq_commit;
    atomic_uint_least64_t request_id;
    atomic_uint_least64_t entry_count;
    nebula_call_entry_t   entries[NEBULA_CALLS_MAX_ENTRIES];
} nebula_calls_shm_t;

extern nebula_calls_shm_t *nebula_calls_shm;

int  nebula_calls_shm_init(void);
void nebula_flush_call_stats(void);

#endif