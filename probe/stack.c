#include "stack.h"
#include "ringbuf.h"
#include <stdio.h>
#include <string.h>
#include "Zend/zend_types.h"

static inline uint64_t fnv1a(uint64_t h, const char *s, size_t len)
{
    for (size_t i = 0; i < len; i++) {
        h ^= (uint64_t)(unsigned char)s[i];
        h *= 1099511628211ULL;
    }
    return h;
}

/*
 * FIX: hash calculé sur les noms de fonctions (chaînes) plutôt que sur les
 * pointeurs zend_function *. Les pointeurs varient avec ASLR et les recharges
 * OPcache, rendant l'agrégation cross-requête impossible.
 * On mixe : class_name::method_name ou function_name, + filename pour {main}.
 */
uint64_t nebula_stack_hash(zend_execute_data *ex)
{
    uint64_t h = 14695981039346656037ULL; // FNV offset basis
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
                /* {main} : on hash le nom de fichier pour différencier les scripts */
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

int nebula_stack_trace(zend_execute_data *ex, char *buf, uint32_t buf_size)
{
    if (!buf || buf_size == 0) return 0;

    const int max_depth = 64;
    const char *frames[64];
    int depth = 0;
    char tmp_frames[64][96];

    while (ex && depth < max_depth) {
        zend_function *f = ex->func;
        const char *name = "{main}";
        const char *filename = NULL;
        int lineno = 0;

        if (f) {
            if (f->common.function_name) {
                name = ZSTR_VAL(f->common.function_name);
            }
            if (f->type == ZEND_USER_FUNCTION) {
                filename = ZSTR_VAL(f->op_array.filename);
            }
        }
        if (ex->opline) {
            lineno = ex->opline->lineno;
        }

        if (strcmp(name, "{main}") == 0 && filename) {
            snprintf(tmp_frames[depth], sizeof(tmp_frames[depth]), "%s", nebula_basename(filename));
        } else {
            snprintf(tmp_frames[depth], sizeof(tmp_frames[depth]), "%s:%d", name, lineno);
        }

        frames[depth] = tmp_frames[depth];
        ex = ex->prev_execute_data;
        depth++;
    }

    int written = 0;
    for (int i = depth - 1; i >= 0; i--) {
        const char *sep = (i == depth - 1) ? "" : "->";
        int n = snprintf(buf + written, buf_size - (uint32_t)written, "%s%s", sep, frames[i]);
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
