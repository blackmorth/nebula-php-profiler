#ifndef NEBULA_WATCHES_H
#define NEBULA_WATCHES_H

#include "php.h"

/*
 * The internal functions behind I/O (PDO, mysqli, pgsql, curl, files, Redis, commands, sleeps...): what kind of
 * event each one makes, where the event's text comes from, and how a call finds its entry. io.c wraps them and
 * turns their calls into events.
 */

enum io_kind { IO_SQL = 1, IO_HTTP = 2, IO_FILE = 3, IO_CACHE = 4, IO_QUEUE = 5, IO_EXEC = 6, IO_SLEEP = 7 };

/* Where the text of an event comes from. */
enum label_source {
    LABEL_NONE,
    LABEL_ARG,            /* argument number `arg` */
    LABEL_ARG_FROM_END,   /* argument number (count - 1 - arg), for an optional leading connection argument */
    LABEL_QUERY_STRING,   /* the statement's queryString property */
    LABEL_CURL_HANDLE,    /* curl_getinfo() of the handle in the first argument, once the call is over */
    LABEL_COMMAND,        /* the method in capitals, then argument `arg` when it is a string: "GET user:42" */
    LABEL_CALL,           /* the function and its first argument: "usleep(15000)" */
    LABEL_STATEMENT,      /* the SQL its mysqli statement was prepared with (see ROLE_PREPARE) */
};

/* What observing the function means. */
enum watch_role {
    ROLE_CALL,            /* one event per call, lasting the call */
    ROLE_TRANSFER_START,  /* curl_multi_add_handle: a transfer begins, its event ends when the handle is removed */
    ROLE_TRANSFER_END,    /* curl_multi_remove_handle */
    ROLE_PREPARE,         /* mysqli prepare: no event, the statement's SQL kept for its executions */
};

typedef struct {
    const char       *scope;     /* lowercase class name, NULL for a function */
    const char       *name;      /* lowercase */
    const char       *display;   /* name shown in call counts */
    uint8_t           kind;
    enum watch_role   role;
    enum label_source label;
    uint32_t          arg;
} watch;

#define NEBULA_WATCH_COUNT 231
extern const watch nebula_watches[NEBULA_WATCH_COUNT];

/* Longest text kept for an event: a statement or URL past this is cut. */
#define NEBULA_MAX_LABEL 4000

/* The entry of an internal function, by comparing names; NULL when it is not watched. */
const watch *nebula_watch_of(const zend_function *func);
/* The function a watch names, once every extension has started; NULL when its extension is not loaded. */
zend_internal_function *nebula_watch_find(const watch *w);

/* The event's text known when the call begins (the SQL, the path, the command), or NULL. */
zend_string *nebula_watch_label(zend_execute_data *ex, const watch *w);
/* URL and HTTP status of a curl handle, from curl_getinfo(). */
zend_string *nebula_curl_url(zval *handle, uint16_t *status);
bool nebula_is_http_url(const zend_string *s);

/*
 * The watch of a wrapped function, found on each of its calls, profiled or not: by the addresses of its name
 * and class in an open-addressing table built once, rather than by comparing names with the 231 watches. The
 * copy of a method in a PHP subclass keeps the interned name and the internal class of the original.
 */
#define NEBULA_WATCH_INDEX_SIZE 512 /* a power of two, over twice NEBULA_WATCH_COUNT */
typedef struct {
    const zend_string      *name;
    const zend_class_entry *scope;
    uint16_t                watch;  /* index in nebula_watches + 1, 0 for an empty slot */
} nebula_watch_slot;
extern nebula_watch_slot nebula_watch_index[NEBULA_WATCH_INDEX_SIZE];

static inline size_t nebula_watch_hash(const zend_string *name, const zend_class_entry *scope)
{
    uintptr_t h = ((uintptr_t)name >> 3) * 31 + ((uintptr_t)scope >> 3);
    return (size_t)(h ^ (h >> 9)) & (NEBULA_WATCH_INDEX_SIZE - 1);
}
/* Adds a wrapped function to the index; called once per function at startup. */
void nebula_watch_index_add(const zend_internal_function *fn, size_t watch);

static inline const watch *nebula_watch_lookup(const zend_function *func)
{
    const zend_string *name = func->common.function_name;
    const zend_class_entry *scope = func->common.scope;
    for (size_t i = nebula_watch_hash(name, scope); nebula_watch_index[i].watch != 0; i = (i + 1) & (NEBULA_WATCH_INDEX_SIZE - 1)) {
        if (nebula_watch_index[i].name == name && nebula_watch_index[i].scope == scope) {
            return &nebula_watches[nebula_watch_index[i].watch - 1];
        }
    }
    return nebula_watch_of(func);
}

#endif
