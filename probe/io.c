#include "io.h"
#include "watches.h"
#include "sampler.h"
#include "stack.h"
#include "protocol.h"
#include "errors.h"

#include <string.h>

/* Events past this many in one request are only counted: a loop of a million queries must not flood the agent. */
#define MAX_EVENTS 10000
#define MAX_EVENT_FRAMES 48
_Static_assert(NEBULA_MAX_ERROR_FRAMES >= MAX_EVENT_FRAMES, "an error site holds the frames io.c captures");
#define MAX_OPEN 32

typedef struct {
    uint64_t calls;
    uint64_t wall_ns;
    uint64_t max_ns;
} watch_count;

/* A call or a transfer under way. */
typedef struct {
    zend_execute_data *ex;
    const watch       *w;
    uint64_t           start_ns;
    zend_string       *label;
    zval               handle;   /* the curl handle, for LABEL_CURL_HANDLE */
    uint32_t           frames[MAX_EVENT_FRAMES];
    uint16_t           frame_count;
} pending;

/* The request's events and counts; nebula_io_request_start() zeroes all of it at once. */
typedef struct {
    bool        ready;
    uint64_t    request_id;
    uint32_t    events;          /* sent, up to MAX_EVENTS */
    uint32_t    events_dropped;  /* past MAX_EVENTS: only counted */
    int         open_depth;      /* calls under way in open_calls */
    uint16_t    last_count;      /* frames of the previous event, see last_frames */
    watch_count counts[NEBULA_WATCH_COUNT];
} io_request;
ZEND_TLS io_request current;

ZEND_TLS pending     open_calls[MAX_OPEN];  /* those below current.open_depth are under way */
ZEND_TLS HashTable   transfers;    /* curl handle object id -> pending, between add and remove */
/* mysqli statement object id -> the SQL it was prepared with: mysqli_stmt has no property that holds it. */
ZEND_TLS HashTable   statements;
ZEND_TLS HashTable   frame_ids;    /* frame_identity, as bytes -> known_frame */

/*
 * Frame names travel once per request in FRAMES messages; events refer to them by id. A FRAMES datagram is
 * always sent before the EVENTS datagram that first uses its ids.
 */
ZEND_TLS uint8_t       frames_buf[NEBULA_DGRAM_MAX];
ZEND_TLS nebula_writer frames_writer;
ZEND_TLS uint32_t      frames_pending;
ZEND_TLS uint8_t       events_buf[NEBULA_DGRAM_MAX];
ZEND_TLS nebula_writer events_writer;
ZEND_TLS uint32_t      events_pending;

static void start_frames(void)
{
    nebula_writer_init(&frames_writer, frames_buf, sizeof(frames_buf), NEBULA_MSG_FRAMES);
    nebula_put_u64(&frames_writer, current.request_id);
    frames_pending = 0;
}

static void start_events(void)
{
    nebula_writer_init(&events_writer, events_buf, sizeof(events_buf), NEBULA_MSG_EVENTS);
    nebula_put_u64(&events_writer, current.request_id);
    events_pending = 0;
}

static void flush_frames(void)
{
    if (frames_pending > 0) {
        nebula_transport_send_control(&frames_writer);
        start_frames();
    }
}

static void flush_events(void)
{
    flush_frames();
    if (events_pending > 0) {
        nebula_transport_send_control(&events_writer);
        start_events();
    }
}

/*
 * What the name of a frame depends on. The address of its zend_function would not do: that of a closure or of an
 * included file is freed when it ends, and the next one often gets the same address, hence the wrong name. The
 * string, on the other hand, is kept until the end of the request (see frame_id), so that its address stays its own.
 */
typedef struct {
    zend_string            *name;   /* the function, or the included file; NULL for eval(), one name for all */
    const zend_class_entry *scope;
} code_identity;

typedef struct {
    code_identity code;
    uintptr_t     outermost;  /* as wide as the pointers: the struct is hashed as bytes and must have no padding */
} frame_identity;

static code_identity code_of(const zend_function *func)
{
    if (func->common.function_name) {
        return (code_identity){func->common.function_name, func->common.scope};
    }
    return (code_identity){func->type == ZEND_USER_FUNCTION ? func->op_array.filename : NULL, NULL};
}

static bool same_code(code_identity a, code_identity b)
{
    return a.name == b.name && a.scope == b.scope;
}

typedef struct {
    uint32_t     id;
    zend_string *name;  /* held, see code_identity */
} known_frame;

static void known_frame_dtor(zval *zv)
{
    known_frame *frame = Z_PTR_P(zv);
    if (frame->name) {
        zend_string_release(frame->name);
    }
    efree(frame);
}

static uint32_t frame_id(zend_execute_data *ex)
{
    bool outermost = nebula_is_outermost(ex);
    frame_identity key;
    key.code = code_of(ex->func);
    key.outermost = outermost;
    const known_frame *known = zend_hash_str_find_ptr(&frame_ids, (const char *)&key, sizeof(key));
    if (known) {
        return known->id;
    }
    uint32_t id = zend_hash_num_elements(&frame_ids);
    known_frame frame = {id, key.code.name ? zend_string_copy(key.code.name) : NULL};
    zend_hash_str_add_mem(&frame_ids, (const char *)&key, sizeof(key), &frame, sizeof(frame));

    char name[NEBULA_MAX_FRAME_NAME];
    size_t len = nebula_frame_name(ex, outermost, name, sizeof(name));
    if (nebula_writer_room(&frames_writer) < 4 + 2 + len) {
        flush_frames();
    }
    nebula_put_u32(&frames_writer, id);
    nebula_put_str(&frames_writer, name, len);
    frames_pending++;
    return id;
}

/*
 * The frames of the previous event: the calls of a loop come from the same frames, whose ids are then reused
 * without a hash lookup. A frame is the same when it sits at the same address and runs the same code.
 */
ZEND_TLS zend_execute_data   *last_frames[MAX_EVENT_FRAMES];
ZEND_TLS code_identity        last_codes[MAX_EVENT_FRAMES];
ZEND_TLS uint32_t             last_ids[MAX_EVENT_FRAMES];

/* The PHP code from a frame outwards, innermost first: user functions only, the internal ones are the event. */
static uint16_t capture_frames(zend_execute_data *from, uint32_t *out)
{
    uint16_t n = 0;
    for (zend_execute_data *frame = from; frame && n < MAX_EVENT_FRAMES; frame = frame->prev_execute_data) {
        if (frame->func && ZEND_USER_CODE(frame->func->type)) {
            code_identity code = code_of(frame->func);
            if (n < current.last_count && last_frames[n] == frame && same_code(last_codes[n], code)) {
                out[n] = last_ids[n];
            } else {
                out[n] = frame_id(frame);
                last_frames[n] = frame;
                last_codes[n] = code;
                last_ids[n] = out[n];
            }
            n++;
        }
    }
    current.last_count = n;
    return n;
}

static void emit(uint8_t kind, uint64_t start_ns, uint64_t duration_ns, uint16_t status, const char *label,
                 size_t label_len, const uint32_t *frames, uint16_t frame_count)
{
    if (current.events >= MAX_EVENTS) {
        current.events_dropped++;
        return;
    }
    current.events++;
    if (label_len > NEBULA_MAX_LABEL) {
        label_len = NEBULA_MAX_LABEL;
    }
    size_t need = 1 + 8 + 8 + 2 + 2 + label_len + 2 + 4 * (size_t)frame_count;
    if (nebula_writer_room(&events_writer) < need) {
        flush_events();
    }
    nebula_put_u8(&events_writer, kind);
    nebula_put_u64(&events_writer, start_ns - nebula_request.start_mono_ns);
    nebula_put_u64(&events_writer, duration_ns);
    nebula_put_u16(&events_writer, status);
    nebula_put_str(&events_writer, label, label_len);
    nebula_put_u16(&events_writer, frame_count);
    nebula_put_u32_array(&events_writer, frames, frame_count);
    events_pending++;
}

static void count_call(const watch *w, uint64_t elapsed)
{
    watch_count *c = &current.counts[w - nebula_watches];
    c->calls++;
    c->wall_ns += elapsed;
    if (elapsed > c->max_ns) {
        c->max_ns = elapsed;
    }
}

static zval *first_object_arg(zend_execute_data *ex, uint32_t index)
{
    if (index >= ZEND_CALL_NUM_ARGS(ex)) {
        return NULL;
    }
    zval *arg = ZEND_CALL_ARG(ex, index + 1);
    ZVAL_DEREF(arg);
    return Z_TYPE_P(arg) == IS_OBJECT ? arg : NULL;
}

/* The statement object of a mysqli call: $stmt->execute(), or mysqli_stmt_execute($stmt). */
static zval *statement_object(zend_execute_data *ex)
{
    return Z_TYPE(ex->This) == IS_OBJECT ? &ex->This : first_object_arg(ex, 0);
}

/* Keeps the SQL of a statement mysqli has just prepared: the one returned by mysqli::prepare(), or the one
   mysqli_stmt::prepare() was called on when it returned true. */
static void remember_statement(zend_execute_data *ex, const watch *w, const zval *return_value)
{
    const zval *stmt = NULL;
    if (return_value && Z_TYPE_P(return_value) == IS_OBJECT) {
        stmt = return_value;
    } else if (return_value && Z_TYPE_P(return_value) == IS_TRUE) {
        stmt = statement_object(ex);
    }
    zend_string *sql = stmt ? nebula_watch_label(ex, w) : NULL;
    if (sql) {
        zval text;
        ZVAL_STR(&text, sql);
        zend_hash_index_update(&statements, Z_OBJ_HANDLE_P(stmt), &text);
    }
}

/* The SQL of the statement being executed, or NULL when it was prepared before the request was profiled. */
static zend_string *statement_text(zend_execute_data *ex)
{
    const zval *stmt = statement_object(ex);
    const zval *sql = stmt ? zend_hash_index_find(&statements, Z_OBJ_HANDLE_P(stmt)) : NULL;
    return sql ? zend_string_copy(Z_STR_P(sql)) : NULL;
}

static void pending_free(pending *p)
{
    if (p->label) {
        zend_string_release(p->label);
        p->label = NULL;
    }
    zval_ptr_dtor(&p->handle);
    ZVAL_UNDEF(&p->handle);
}

static void transfer_dtor(zval *zv)
{
    pending *p = Z_PTR_P(zv);
    pending_free(p);
    efree(p);
}

static void transfer_start(zend_execute_data *ex, const watch *w)
{
    const zval *handle = first_object_arg(ex, 1);
    if (!handle) {
        return;
    }
    count_call(w, 0);
    pending *p = ecalloc(1, sizeof(*p));
    p->w = w;
    p->start_ns = nebula_mono_ns();
    ZVAL_UNDEF(&p->handle);
    p->frame_count = capture_frames(ex->prev_execute_data, p->frames);
    zend_hash_index_update_ptr(&transfers, Z_OBJ_HANDLE_P(handle), p);
}

static void transfer_end(zend_execute_data *ex, const watch *w)
{
    zval *handle = first_object_arg(ex, w->arg);
    if (!handle) {
        return;
    }
    const pending *p = zend_hash_index_find_ptr(&transfers, Z_OBJ_HANDLE_P(handle));
    if (!p) {
        return;
    }
    uint64_t elapsed = nebula_mono_ns() - p->start_ns;
    uint16_t status = 0;
    zend_string *url = nebula_curl_url(handle, &status);
    emit(IO_HTTP, p->start_ns, elapsed, status, url ? ZSTR_VAL(url) : "", url ? ZSTR_LEN(url) : 0, p->frames, p->frame_count);
    if (url) {
        zend_string_release(url);
    }
    zend_hash_index_del(&transfers, Z_OBJ_HANDLE_P(handle));
}

static void call_begin(zend_execute_data *ex, const watch *w)
{
    if (w->role == ROLE_TRANSFER_START) {
        transfer_start(ex, w);
        return;
    }
    if (w->role == ROLE_TRANSFER_END) {
        transfer_end(ex, w);
        return;
    }
    if (current.open_depth >= MAX_OPEN) {
        return;  /* not tracked: its end finds no open slot */
    }
    pending *p = &open_calls[current.open_depth++];
    p->ex = ex;
    p->w = w;
    ZVAL_UNDEF(&p->handle);
    if (current.events >= MAX_EVENTS) {
        /* Past the limit the event is only counted: neither its text nor its frames are needed. */
        p->label = NULL;
        p->frame_count = 0;
        p->start_ns = nebula_mono_ns();
        return;
    }
    p->label = w->label == LABEL_STATEMENT ? statement_text(ex) : nebula_watch_label(ex, w);
    if (w->label == LABEL_CURL_HANDLE) {
        zval *handle = first_object_arg(ex, 0);
        if (handle) {
            ZVAL_COPY(&p->handle, handle);
        }
    }
    p->frame_count = capture_frames(ex->prev_execute_data, p->frames);
    p->start_ns = nebula_mono_ns();
}

static void call_end(const zend_execute_data *ex, zval *return_value)
{
    if (!current.ready) {
        return;
    }
    int slot = current.open_depth - 1;
    while (slot >= 0 && open_calls[slot].ex != ex) {
        slot--;
    }
    if (slot < 0) {
        return;
    }
    uint64_t now = nebula_mono_ns();
    pending *p = &open_calls[slot];
    uint64_t elapsed = now - p->start_ns;
    count_call(p->w, elapsed);

    if (current.events >= MAX_EVENTS) {
        if (nebula_request.active) {
            current.events_dropped++;
        }
        for (int i = slot; i < current.open_depth; i++) {
            pending_free(&open_calls[i]);
        }
        current.open_depth = slot;
        return;
    }
    uint8_t kind = p->w->kind;
    uint16_t status = 0;
    zend_string *label = p->label;
    p->label = NULL;
    if (p->w->label == LABEL_CURL_HANDLE) {
        label = nebula_curl_url(&p->handle, &status);
    } else {
        /* A cache miss returns false too: for caches, only an exception is a failure. */
        bool returned_false = return_value && Z_TYPE_P(return_value) == IS_FALSE && kind != IO_CACHE && kind != IO_QUEUE;
        bool failed = EG(exception) || returned_false;
        status = failed ? 1 : 0;
        if (kind == IO_FILE && label && nebula_is_http_url(label)) {
            kind = IO_HTTP;
        }
    }
    if (!label) {
        /* No text to show (a command given as an array, a mysqli statement prepared before the request was
           profiled): the function names it. */
        label = zend_string_init(p->w->display, strlen(p->w->display), 0);
    }
    if (nebula_request.active) {
        emit(kind, p->start_ns, elapsed, status, label ? ZSTR_VAL(label) : "", label ? ZSTR_LEN(label) : 0,
             p->frames, p->frame_count);
    }
    if (label) {
        zend_string_release(label);
    }
    for (int i = slot; i < current.open_depth; i++) {
        pending_free(&open_calls[i]);
    }
    current.open_depth = slot;
}

/*
 * The functions are wrapped by replacing their handler, once every extension has started (mysqli or pgsql may
 * load after this one). The observer API would be simpler, but registering an observer makes every PHP
 * function call slower, observed or not (+30% on a call-heavy benchmark); a wrapped handler costs nothing to
 * the other functions, and to these only a test outside profiled requests.
 */
static zif_handler original_handlers[NEBULA_WATCH_COUNT];
static zend_internal_function *wrapped_functions[NEBULA_WATCH_COUNT];
static zend_result (*next_post_startup)(void);

/*
 * An internal subclass gets its own copy of each inherited method when its extension starts, before the
 * handlers are replaced: Pdo\Pgsql, Pdo\Sqlite (PHP 8.4+, what PDO::connect() returns) would keep calling the
 * original PDO::query. Those copies are wrapped too. A few PDO drivers times two methods: 64 is plenty, and a
 * copy past it is left unwrapped rather than overflowing.
 */
#define NEBULA_MAX_INHERITED 64
static struct {
    zend_internal_function *fn;
    size_t                  watch;
} inherited[NEBULA_MAX_INHERITED];
static size_t inherited_count;

static ZEND_NAMED_FUNCTION(wrapped_handler);

static void wrap_inherited(const zend_internal_function *fn, size_t watch)
{
    zend_class_entry *ce;
    ZEND_HASH_FOREACH_PTR(CG(class_table), ce) {
        if (ce == fn->scope || ce->type != ZEND_INTERNAL_CLASS || !instanceof_function(ce, fn->scope)) {
            continue;
        }
        zend_string *key = zend_string_tolower(fn->function_name);
        zend_function *copy = zend_hash_find_ptr(&ce->function_table, key);
        zend_string_release(key);
        /* A method the subclass defines itself has another handler: it is not the watched function. */
        if (!copy || copy->type != ZEND_INTERNAL_FUNCTION || copy->internal_function.handler != original_handlers[watch] ||
            inherited_count == NEBULA_MAX_INHERITED) {
            continue;
        }
        copy->internal_function.handler = wrapped_handler;
        inherited[inherited_count].fn = &copy->internal_function;
        inherited[inherited_count].watch = watch;
        inherited_count++;
    } ZEND_HASH_FOREACH_END();
}

static ZEND_NAMED_FUNCTION(wrapped_handler)
{
    /* Only watched functions get this handler, so the lookup always succeeds. */
    const watch *w = nebula_watch_lookup(execute_data->func);
    zif_handler original = original_handlers[w - nebula_watches];
    if (!current.ready || !nebula_request.active) {
        original(INTERNAL_FUNCTION_PARAM_PASSTHRU);
        return;
    }
    if (w->role == ROLE_PREPARE) {
        original(INTERNAL_FUNCTION_PARAM_PASSTHRU);
        remember_statement(execute_data, w, return_value);
        return;
    }
    call_begin(execute_data, w);
    original(INTERNAL_FUNCTION_PARAM_PASSTHRU);
    if (w->role == ROLE_CALL) {
        call_end(execute_data, return_value);
    }
}

static zend_result wrap_functions(void)
{
    for (size_t i = 0; i < NEBULA_WATCH_COUNT; i++) {
        zend_internal_function *fn = nebula_watch_find(&nebula_watches[i]);
        if (fn && fn->handler != wrapped_handler) {
            original_handlers[i] = fn->handler;
            wrapped_functions[i] = fn;
            fn->handler = wrapped_handler;
            nebula_watch_index_add(fn, i);
            if (fn->scope) {
                wrap_inherited(fn, i);
            }
        }
    }
    return next_post_startup ? next_post_startup() : SUCCESS;
}

uint16_t nebula_io_capture_frames(zend_execute_data *from, uint32_t *out)
{
    return current.ready ? capture_frames(from, out) : 0;
}

void nebula_io_minit(void)
{
    next_post_startup = zend_post_startup_cb;
    zend_post_startup_cb = wrap_functions;
}

void nebula_io_mshutdown(void)
{
    for (size_t i = 0; i < NEBULA_WATCH_COUNT; i++) {
        if (wrapped_functions[i] && wrapped_functions[i]->handler == wrapped_handler) {
            wrapped_functions[i]->handler = original_handlers[i];
        }
        wrapped_functions[i] = NULL;
    }
    for (size_t i = 0; i < inherited_count; i++) {
        if (inherited[i].fn->handler == wrapped_handler) {
            inherited[i].fn->handler = original_handlers[inherited[i].watch];
        }
    }
    inherited_count = 0;
}

void nebula_io_request_start(void)
{
    memset(&current, 0, sizeof(current));
    current.request_id = nebula_request.id;
    zend_hash_init(&transfers, 8, NULL, transfer_dtor, 0);
    zend_hash_init(&statements, 8, NULL, ZVAL_PTR_DTOR, 0);
    zend_hash_init(&frame_ids, 64, NULL, known_frame_dtor, 0);
    start_frames();
    start_events();
    current.ready = true;
}

static void send_counts(void)
{
    nebula_writer w;
    nebula_writer_init(&w, events_buf, sizeof(events_buf), NEBULA_MSG_CALL_STATS);
    nebula_put_u64(&w, current.request_id);
    bool any = false;
    for (size_t i = 0; i < NEBULA_WATCH_COUNT; i++) {
        if (current.counts[i].calls == 0) {
            continue;
        }
        size_t len = strlen(nebula_watches[i].display);
        nebula_put_str(&w, nebula_watches[i].display, len);
        nebula_put_u64(&w, current.counts[i].calls);
        nebula_put_u64(&w, current.counts[i].wall_ns);
        nebula_put_u64(&w, current.counts[i].wall_ns);  /* self: these functions call no PHP code */
        nebula_put_u64(&w, current.counts[i].max_ns);
        nebula_put_u64(&w, 0);                  /* memory: not measured */
        any = true;
    }
    if (any) {
        nebula_transport_send_control(&w);
    }
}

void nebula_io_request_end(uint64_t id)
{
    (void)id;
    if (!current.ready) {
        return;
    }
    current.ready = false;
    flush_events();
    send_counts();
    if (current.events_dropped > 0) {
        /* An empty event of kind 0 carries the number of events left out, in its duration field. */
        start_events();
        nebula_put_u8(&events_writer, 0);
        nebula_put_u64(&events_writer, 0);
        nebula_put_u64(&events_writer, current.events_dropped);
        nebula_put_u16(&events_writer, 0);
        nebula_put_str(&events_writer, "", 0);
        nebula_put_u16(&events_writer, 0);
        events_pending = 1;
        nebula_transport_send_control(&events_writer);
    }
    for (int i = 0; i < current.open_depth; i++) {
        pending_free(&open_calls[i]);
    }
    current.open_depth = 0;
    zend_hash_destroy(&transfers);
    zend_hash_destroy(&statements);
    zend_hash_destroy(&frame_ids);
}
