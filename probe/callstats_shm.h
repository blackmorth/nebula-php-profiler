#ifndef NEBULA_CALLSTATS_SHM_H
#define NEBULA_CALLSTATS_SHM_H

#include <stdint.h>

#define NEBULA_CALLS_MAX_ENTRIES 1024
#define NEBULA_CALLS_KEY_SIZE      96

typedef struct {
    char     name[NEBULA_CALLS_KEY_SIZE];
    uint64_t call_count;
    uint64_t total_wall_ns;
    uint64_t total_cpu_ns;
    uint64_t min_wall_ns;
    uint64_t max_wall_ns;
    int64_t  total_mem_delta;
} nebula_call_entry_t;

int  nebula_calls_shm_init(void);
void nebula_flush_call_stats(void);

#endif
