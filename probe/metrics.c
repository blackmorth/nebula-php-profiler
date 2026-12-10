/* The application's own counters, see metrics.h. */
#include "metrics.h"

#include <string.h>

void nebula_metrics_reset(nebula_metrics *m)
{
    m->count = 0;
}

nebula_metric_result nebula_metrics_add(nebula_metrics *m, const char *name, size_t len, uint64_t by)
{
    if (len == 0 || len > NEBULA_MAX_METRIC_NAME) {
        return NEBULA_METRIC_BAD_NAME;
    }
    /* A linear search: a few counters, each counted a few times per request. */
    for (uint32_t i = 0; i < m->count; i++) {
        nebula_metric *e = &m->entries[i];
        if (e->len == len && memcmp(e->name, name, len) == 0) {
            e->value = by > UINT64_MAX - e->value ? UINT64_MAX : e->value + by;
            return NEBULA_METRIC_ADDED;
        }
    }
    if (m->count == NEBULA_MAX_METRICS) {
        return NEBULA_METRIC_FULL;
    }
    nebula_metric *e = &m->entries[m->count++];
    memcpy(e->name, name, len);
    e->len = (uint8_t)len;
    e->value = by;
    return NEBULA_METRIC_ADDED;
}

void nebula_metrics_write(const nebula_metrics *m, nebula_writer *w)
{
    for (uint32_t i = 0; i < m->count; i++) {
        nebula_put_str(w, m->entries[i].name, m->entries[i].len);
        nebula_put_u64(w, m->entries[i].value);
    }
}
