#include "stack.h"

static inline uint64_t fnv1a(uint64_t h, uint64_t x)
{
    h ^= x;
    h *= 1099511628211ULL;
    return h;
}

uint64_t nebula_stack_hash(zend_execute_data *ex)
{
    uint64_t h = 1469598103934665603ULL;
    int depth = 0;

    while (ex && depth < 64) {
        zend_function *f = ex->func;
        h = fnv1a(h, (uint64_t)(uintptr_t)f);
        ex = ex->prev_execute_data;
        depth++;
    }

    return h;
}
