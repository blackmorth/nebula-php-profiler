#ifndef NEBULA_OBSERVER_H
#define NEBULA_OBSERVER_H

#include "php.h"
#include "Zend/zend_observer.h"
#include <stdint.h>
#include <stdatomic.h>
#include <stdbool.h>

typedef struct {
    uint64_t  call_count;
    uint64_t  total_wall_ns;
    uint64_t  total_cpu_ns;
    uint64_t  min_wall_ns;
    uint64_t  max_wall_ns;
    uint64_t  total_mem_delta;
} nebula_call_stat_t;

/*
 * nebula_frame_t — état d'une frame en cours.
 * Stockée dans un tableau statique local (frame_stack), indexé par
 * position sur la stack d'appels PHP. N'utilise pas ZEND_OBSERVER_DATA
 * qui est réservé aux Zend extensions.
 */
typedef struct {
    uint64_t  wall_start;
    uint64_t  cpu_start;
    zend_long mem_start;
} nebula_frame_t;

extern HashTable nebula_call_stats;
extern bool      nebula_observer_active;

void nebula_observer_init(void);
void nebula_observer_shutdown(void);
void nebula_call_stats_reset(void);

void nebula_observer_begin(zend_execute_data *ex);
void nebula_observer_end(zend_execute_data *ex, zval *retval);

#endif