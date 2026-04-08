#include "stack.h"
#include "ringbuf.h"
#include <stdio.h>
#include <string.h>
#include "Zend/zend_types.h"
#include "Zend/zend_compile.h"

static inline uint64_t fnv1a(uint64_t h, const char *s, size_t len)
{
    for (size_t i = 0; i < len; i++) {
        h ^= (uint64_t)(unsigned char)s[i];
        h *= 1099511628211ULL;
    }
    return h;
}

uint64_t nebula_stack_hash(zend_execute_data *ex)
{
    uint64_t h = 14695981039346656037ULL;
    int depth = 0;

    while (ex && depth < 64) {
        zend_function *f = ex->func;
        if (f) {
            if (f->common.scope && f->common.scope->name) {
                const char *cls = ZSTR_VAL(f->common.scope->name);
                h = fnv1a(h, cls, strlen(cls));
                h = fnv1a(h, "::", 2);
            }
            if (f->common.function_name) {
                const char *fn = ZSTR_VAL(f->common.function_name);
                h = fnv1a(h, fn, strlen(fn));
            } else if (f->type == ZEND_USER_FUNCTION && f->op_array.filename) {
                const char *file = ZSTR_VAL(f->op_array.filename);
                h = fnv1a(h, file, strlen(file));
            }
        }
        ex = ex->prev_execute_data;
        depth++;
    }
    return h;
}

static const char *nebula_basename(const char *path)
{
    if (!path) return "unknown";
    const char *slash = strrchr(path, '/');
    return slash ? slash + 1 : path;
}

int nebula_stack_trace(zend_execute_data *ex, char *buf, uint32_t buf_size,
                       uint16_t *out_depth)
{
    if (!buf || buf_size == 0) return 0;

    const int max_depth = 64;
    char  tmp_frames[64][100];
    const char *frames[64];
    int depth = 0;
    int real_depth = 0; /* profondeur réelle avant troncature */

    /* compter d'abord la profondeur totale */
    {
        zend_execute_data *cur = ex;
        while (cur) { real_depth++; cur = cur->prev_execute_data; }
    }
    if (out_depth) *out_depth = (uint16_t)(real_depth < 65535 ? real_depth : 65535);

    while (ex && depth < max_depth) {
        zend_function *f = ex->func;
        const char *name     = "{main}";
        const char *filename = NULL;
        int lineno = 0;
        int is_internal = 0;

        if (f) {
            if (f->common.function_name) {
                name = ZSTR_VAL(f->common.function_name);
            }
            if (f->type == ZEND_USER_FUNCTION) {
                filename = ZSTR_VAL(f->op_array.filename);
            } else if (f->type == ZEND_INTERNAL_FUNCTION) {
                /*
                 * Fonction interne C (array_map, strlen, PDO::query, etc.)
                 * On l'annote [c] pour que l'UI et l'agent puissent distinguer
                 * le temps passé dans les extensions C du temps userland PHP.
                 */
                is_internal = 1;
            }
        }
        if (ex->opline) {
            lineno = ex->opline->lineno;
        }

        if (strcmp(name, "{main}") == 0 && filename) {
            snprintf(tmp_frames[depth], sizeof(tmp_frames[depth]),
                     "%s", nebula_basename(filename));
        } else if (is_internal) {
            snprintf(tmp_frames[depth], sizeof(tmp_frames[depth]),
                     "%s[c]", name);
        } else {
            snprintf(tmp_frames[depth], sizeof(tmp_frames[depth]),
                     "%s:%d", name, lineno);
        }

        frames[depth] = tmp_frames[depth];
        ex = ex->prev_execute_data;
        depth++;
    }

    int written = 0;
    for (int i = depth - 1; i >= 0; i--) {
        const char *sep = (i == depth - 1) ? "" : "->";
        int n = snprintf(buf + written, buf_size - (uint32_t)written,
                         "%s%s", sep, frames[i]);
        if (n < 0) break;
        if ((uint32_t)n >= (buf_size - (uint32_t)written)) {
            written = (int)buf_size - 1;
            break;
        }
        written += n;
    }

    buf[written] = '\0';
    return written;
}
