#include "io.h"
#include "sampler.h"
#include "stack.h"
#include "protocol.h"

#include <ctype.h>
#include <string.h>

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
};

/* What observing the function means. */
enum watch_role {
    ROLE_CALL,            /* one event per call, lasting the call */
    ROLE_TRANSFER_START,  /* curl_multi_add_handle: a transfer begins, its event ends when the handle is removed */
    ROLE_TRANSFER_END,    /* curl_multi_remove_handle */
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

static const watch watches[] = {
    {"pdo",          "exec",                     "PDO::exec",                   IO_SQL,  ROLE_CALL, LABEL_ARG, 0},
    {"pdo",          "query",                    "PDO::query",                  IO_SQL,  ROLE_CALL, LABEL_ARG, 0},
    {"pdostatement", "execute",                  "PDOStatement::execute",       IO_SQL,  ROLE_CALL, LABEL_QUERY_STRING, 0},
    {"mysqli",       "query",                    "mysqli::query",               IO_SQL,  ROLE_CALL, LABEL_ARG, 0},
    {"mysqli",       "real_query",               "mysqli::real_query",          IO_SQL,  ROLE_CALL, LABEL_ARG, 0},
    {"mysqli",       "multi_query",              "mysqli::multi_query",         IO_SQL,  ROLE_CALL, LABEL_ARG, 0},
    {"mysqli_stmt",  "execute",                  "mysqli_stmt::execute",        IO_SQL,  ROLE_CALL, LABEL_NONE, 0},
    {NULL,           "mysqli_query",             "mysqli_query",                IO_SQL,  ROLE_CALL, LABEL_ARG, 1},
    {NULL,           "mysqli_real_query",        "mysqli_real_query",           IO_SQL,  ROLE_CALL, LABEL_ARG, 1},
    {NULL,           "mysqli_stmt_execute",      "mysqli_stmt_execute",         IO_SQL,  ROLE_CALL, LABEL_NONE, 0},
    {NULL,           "pg_query",                 "pg_query",                    IO_SQL,  ROLE_CALL, LABEL_ARG_FROM_END, 0},
    {NULL,           "pg_query_params",          "pg_query_params",             IO_SQL,  ROLE_CALL, LABEL_ARG_FROM_END, 1},
    {NULL,           "pg_execute",               "pg_execute",                  IO_SQL,  ROLE_CALL, LABEL_ARG_FROM_END, 1},
    {NULL,           "curl_exec",                "curl_exec",                   IO_HTTP, ROLE_CALL, LABEL_CURL_HANDLE, 0},
    {NULL,           "curl_multi_add_handle",    "curl_multi_add_handle",       IO_HTTP, ROLE_TRANSFER_START, LABEL_NONE, 0},
    {NULL,           "curl_multi_remove_handle", "curl_multi_remove_handle",    IO_HTTP, ROLE_TRANSFER_END, LABEL_CURL_HANDLE, 1},
    {NULL,           "file_get_contents",        "file_get_contents",           IO_FILE, ROLE_CALL, LABEL_ARG, 0},
    {NULL,           "file_put_contents",        "file_put_contents",           IO_FILE, ROLE_CALL, LABEL_ARG, 0},
    /* phpredis and the memcached extension; Predis and other clients in PHP show as their socket calls. */
    {"redis",        "get", "Redis::get", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "set", "Redis::set", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "setex", "Redis::setex", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "psetex", "Redis::psetex", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "setnx", "Redis::setnx", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "getset", "Redis::getset", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "del", "Redis::del", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "unlink", "Redis::unlink", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "exists", "Redis::exists", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "expire", "Redis::expire", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "pexpire", "Redis::pexpire", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "expireat", "Redis::expireat", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "ttl", "Redis::ttl", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "pttl", "Redis::pttl", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "persist", "Redis::persist", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "incr", "Redis::incr", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "incrby", "Redis::incrby", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "incrbyfloat", "Redis::incrbyfloat", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "decr", "Redis::decr", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "decrby", "Redis::decrby", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "append", "Redis::append", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "strlen", "Redis::strlen", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "mget", "Redis::mget", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "mset", "Redis::mset", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "msetnx", "Redis::msetnx", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hget", "Redis::hget", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hset", "Redis::hset", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hsetnx", "Redis::hsetnx", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hmget", "Redis::hmget", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hmset", "Redis::hmset", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hgetall", "Redis::hgetall", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hdel", "Redis::hdel", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hexists", "Redis::hexists", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hincrby", "Redis::hincrby", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hkeys", "Redis::hkeys", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hvals", "Redis::hvals", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hlen", "Redis::hlen", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "lpush", "Redis::lpush", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "rpush", "Redis::rpush", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "lpop", "Redis::lpop", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "rpop", "Redis::rpop", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "blpop", "Redis::blpop", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "brpop", "Redis::brpop", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "llen", "Redis::llen", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "lrange", "Redis::lrange", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "lindex", "Redis::lindex", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "lrem", "Redis::lrem", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "ltrim", "Redis::ltrim", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "sadd", "Redis::sadd", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "srem", "Redis::srem", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "smembers", "Redis::smembers", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "sismember", "Redis::sismember", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "scard", "Redis::scard", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "spop", "Redis::spop", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "srandmember", "Redis::srandmember", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "sunion", "Redis::sunion", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "sinter", "Redis::sinter", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "sdiff", "Redis::sdiff", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zadd", "Redis::zadd", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zrem", "Redis::zrem", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zrange", "Redis::zrange", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zrevrange", "Redis::zrevrange", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zrangebyscore", "Redis::zrangebyscore", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zrevrangebyscore", "Redis::zrevrangebyscore", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zscore", "Redis::zscore", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zincrby", "Redis::zincrby", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zcard", "Redis::zcard", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zcount", "Redis::zcount", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zrank", "Redis::zrank", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "xadd", "Redis::xadd", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "xread", "Redis::xread", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "xreadgroup", "Redis::xreadgroup", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "xack", "Redis::xack", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "eval", "Redis::eval", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "evalsha", "Redis::evalsha", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "publish", "Redis::publish", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "keys", "Redis::keys", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "scan", "Redis::scan", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "hscan", "Redis::hscan", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "sscan", "Redis::sscan", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "zscan", "Redis::zscan", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "exec", "Redis::exec", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "flushdb", "Redis::flushdb", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "flushall", "Redis::flushall", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "info", "Redis::info", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"redis",        "ping", "Redis::ping", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "get", "Memcached::get", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "getmulti", "Memcached::getmulti", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "getbykey", "Memcached::getbykey", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "set", "Memcached::set", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "setmulti", "Memcached::setmulti", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "setbykey", "Memcached::setbykey", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "add", "Memcached::add", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "replace", "Memcached::replace", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "delete", "Memcached::delete", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "deletemulti", "Memcached::deletemulti", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "increment", "Memcached::increment", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "decrement", "Memcached::decrement", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "touch", "Memcached::touch", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "append", "Memcached::append", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "prepend", "Memcached::prepend", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "cas", "Memcached::cas", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "getdelayed", "Memcached::getdelayed", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "fetch", "Memcached::fetch", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "fetchall", "Memcached::fetchall", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"memcached",    "flush", "Memcached::flush", IO_CACHE, ROLE_CALL, LABEL_COMMAND, 0},
    {"amqpexchange", "publish", "AMQPExchange::publish", IO_QUEUE, ROLE_CALL, LABEL_COMMAND, 1},
    {"amqpqueue",    "get", "AMQPQueue::get", IO_QUEUE, ROLE_CALL, LABEL_COMMAND, 9},
    {"amqpqueue",    "consume", "AMQPQueue::consume", IO_QUEUE, ROLE_CALL, LABEL_COMMAND, 9},
    {"amqpqueue",    "ack", "AMQPQueue::ack", IO_QUEUE, ROLE_CALL, LABEL_COMMAND, 9},
    {"amqpqueue",    "nack", "AMQPQueue::nack", IO_QUEUE, ROLE_CALL, LABEL_COMMAND, 9},
    {NULL,           "proc_open", "proc_open", IO_EXEC, ROLE_CALL, LABEL_ARG, 0},
    {NULL,           "shell_exec", "shell_exec", IO_EXEC, ROLE_CALL, LABEL_ARG, 0},
    {NULL,           "exec", "exec", IO_EXEC, ROLE_CALL, LABEL_ARG, 0},
    {NULL,           "system", "system", IO_EXEC, ROLE_CALL, LABEL_ARG, 0},
    {NULL,           "passthru", "passthru", IO_EXEC, ROLE_CALL, LABEL_ARG, 0},
    {NULL,           "popen", "popen", IO_EXEC, ROLE_CALL, LABEL_ARG, 0},
    {NULL,           "sleep", "sleep", IO_SLEEP, ROLE_CALL, LABEL_CALL, 0},
    {NULL,           "usleep", "usleep", IO_SLEEP, ROLE_CALL, LABEL_CALL, 0},
    {NULL,           "time_nanosleep", "time_nanosleep", IO_SLEEP, ROLE_CALL, LABEL_CALL, 0},
    {NULL,           "time_sleep_until", "time_sleep_until", IO_SLEEP, ROLE_CALL, LABEL_CALL, 0},
};
#define WATCH_COUNT (sizeof(watches) / sizeof(watches[0]))

/* Events past this many in one request are only counted: a loop of a million queries must not flood the agent. */
#define MAX_EVENTS 10000
#define MAX_LABEL 4000
#define MAX_EVENT_FRAMES 48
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

ZEND_TLS bool        ready;
ZEND_TLS uint64_t    request_id;
ZEND_TLS watch_count counts[WATCH_COUNT];
ZEND_TLS pending     open_calls[MAX_OPEN];
ZEND_TLS int         open_depth;
ZEND_TLS HashTable   transfers;    /* curl handle object id -> pending, between add and remove */
ZEND_TLS HashTable   frame_ids;    /* zend_function pointer (+1 for the outermost script) -> frame id + 1 */
ZEND_TLS uint32_t    events;
ZEND_TLS uint32_t    events_dropped;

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
    nebula_put_u64(&frames_writer, request_id);
    frames_pending = 0;
}

static void start_events(void)
{
    nebula_writer_init(&events_writer, events_buf, sizeof(events_buf), NEBULA_MSG_EVENTS);
    nebula_put_u64(&events_writer, request_id);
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

static uint32_t frame_id(zend_execute_data *ex)
{
    bool outermost = nebula_is_outermost(ex);
    zend_ulong key = (zend_ulong)(uintptr_t)ex->func + (outermost ? 1 : 0);
    zval *known = zend_hash_index_find(&frame_ids, key);
    if (known) {
        return (uint32_t)Z_LVAL_P(known);
    }
    uint32_t id = zend_hash_num_elements(&frame_ids);
    zval value;
    ZVAL_LONG(&value, id);
    zend_hash_index_add_new(&frame_ids, key, &value);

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
 * without a hash lookup. A frame is the same when it sits at the same address and runs the same function.
 */
ZEND_TLS zend_execute_data   *last_frames[MAX_EVENT_FRAMES];
ZEND_TLS const zend_function *last_functions[MAX_EVENT_FRAMES];
ZEND_TLS uint32_t             last_ids[MAX_EVENT_FRAMES];
ZEND_TLS uint16_t             last_count;

/* The PHP code that made the call, innermost first: user functions only, the internal ones are the event. */
static uint16_t capture_frames(zend_execute_data *ex, uint32_t *out)
{
    uint16_t n = 0;
    for (zend_execute_data *frame = ex->prev_execute_data; frame && n < MAX_EVENT_FRAMES; frame = frame->prev_execute_data) {
        if (frame->func && ZEND_USER_CODE(frame->func->type)) {
            if (n < last_count && last_frames[n] == frame && last_functions[n] == frame->func) {
                out[n] = last_ids[n];
            } else {
                out[n] = frame_id(frame);
                last_frames[n] = frame;
                last_functions[n] = frame->func;
                last_ids[n] = out[n];
            }
            n++;
        }
    }
    last_count = n;
    return n;
}

static void emit(uint8_t kind, uint64_t start_ns, uint64_t duration_ns, uint16_t status, const char *label,
                 size_t label_len, const uint32_t *frames, uint16_t frame_count)
{
    if (events >= MAX_EVENTS) {
        events_dropped++;
        return;
    }
    events++;
    if (label_len > MAX_LABEL) {
        label_len = MAX_LABEL;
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

static bool name_is(const zend_string *s, const char *lowercase)
{
    size_t len = strlen(lowercase);
    return ZSTR_LEN(s) == len && zend_binary_strcasecmp(ZSTR_VAL(s), len, lowercase, len) == 0;
}

static const watch *watch_of(const zend_function *func)
{
    if (!func || func->type != ZEND_INTERNAL_FUNCTION || !func->common.function_name) {
        return NULL;
    }
    const zend_class_entry *scope = func->common.scope;
    for (size_t i = 0; i < WATCH_COUNT; i++) {
        const watch *w = &watches[i];
        if ((w->scope == NULL) != (scope == NULL)) {
            continue;
        }
        if (scope && !name_is(scope->name, w->scope)) {
            continue;
        }
        if (name_is(func->common.function_name, w->name)) {
            return w;
        }
    }
    return NULL;
}

static zend_string *string_arg(zend_execute_data *ex, uint32_t index)
{
    if (index >= ZEND_CALL_NUM_ARGS(ex)) {
        return NULL;
    }
    zval *arg = ZEND_CALL_ARG(ex, index + 1);
    ZVAL_DEREF(arg);
    if (Z_TYPE_P(arg) != IS_STRING) {
        return NULL;
    }
    size_t len = Z_STRLEN_P(arg) > MAX_LABEL ? MAX_LABEL : Z_STRLEN_P(arg);
    return zend_string_init(Z_STRVAL_P(arg), len, 0);
}

static zend_string *label_at_begin(zend_execute_data *ex, const watch *w)
{
    switch (w->label) {
    case LABEL_ARG:
        return string_arg(ex, w->arg);
    case LABEL_ARG_FROM_END: {
        uint32_t count = ZEND_CALL_NUM_ARGS(ex);
        return count > w->arg ? string_arg(ex, count - 1 - w->arg) : NULL;
    }
    case LABEL_QUERY_STRING: {
        if (Z_TYPE(ex->This) != IS_OBJECT) {
            return NULL;
        }
        zval rv;
        zval *query = zend_read_property(Z_OBJCE(ex->This), Z_OBJ(ex->This), "queryString", sizeof("queryString") - 1, 1, &rv);
        if (!query || Z_TYPE_P(query) != IS_STRING) {
            return NULL;
        }
        size_t len = Z_STRLEN_P(query) > MAX_LABEL ? MAX_LABEL : Z_STRLEN_P(query);
        return zend_string_init(Z_STRVAL_P(query), len, 0);
    }
    case LABEL_COMMAND: {
        char command[64];
        size_t len = 0;
        for (const char *c = w->name; *c && len < sizeof(command) - 1; c++) {
            command[len++] = (char)toupper((unsigned char)*c);
        }
        zend_string *key = string_arg(ex, w->arg);
        zend_string *label = zend_string_alloc(len + (key ? 1 + ZSTR_LEN(key) : 0), 0);
        memcpy(ZSTR_VAL(label), command, len);
        if (key) {
            ZSTR_VAL(label)[len] = ' ';
            memcpy(ZSTR_VAL(label) + len + 1, ZSTR_VAL(key), ZSTR_LEN(key));
            zend_string_release(key);
        }
        ZSTR_VAL(label)[ZSTR_LEN(label)] = '\0';
        return label;
    }
    case LABEL_CALL: {
        zval *arg = ZEND_CALL_NUM_ARGS(ex) > 0 ? ZEND_CALL_ARG(ex, 1) : NULL;
        if (arg && (Z_TYPE_P(arg) == IS_LONG || Z_TYPE_P(arg) == IS_DOUBLE)) {
            return Z_TYPE_P(arg) == IS_LONG ? zend_strpprintf(0, "%s(" ZEND_LONG_FMT ")", w->name, Z_LVAL_P(arg))
                                            : zend_strpprintf(0, "%s(%.3F)", w->name, Z_DVAL_P(arg));
        }
        return zend_string_init(w->name, strlen(w->name), 0);
    }
    default:
        return NULL;
    }
}

/* URL and HTTP status of a curl handle, from curl_getinfo(). */
static zend_string *curl_url(zval *handle, uint16_t *status)
{
    *status = 0;
    if (Z_TYPE_P(handle) != IS_OBJECT || EG(exception)) {
        return NULL;
    }
    zval function, info;
    ZVAL_STRINGL(&function, "curl_getinfo", sizeof("curl_getinfo") - 1);
    zend_string *url = NULL;
    if (call_user_function(NULL, NULL, &function, &info, 1, handle) == SUCCESS && Z_TYPE(info) == IS_ARRAY) {
        zval *value = zend_hash_str_find(Z_ARRVAL(info), "url", sizeof("url") - 1);
        if (value && Z_TYPE_P(value) == IS_STRING) {
            url = zend_string_copy(Z_STR_P(value));
        }
        value = zend_hash_str_find(Z_ARRVAL(info), "http_code", sizeof("http_code") - 1);
        if (value && Z_TYPE_P(value) == IS_LONG) {
            /* 0: no response at all (refused, timed out), reported like any failed call. */
            *status = Z_LVAL_P(value) > 0 ? (uint16_t)Z_LVAL_P(value) : 1;
        }
    }
    zval_ptr_dtor(&info);
    zval_ptr_dtor(&function);
    return url;
}

static bool is_http_url(const zend_string *s)
{
    return (ZSTR_LEN(s) >= 7 && zend_binary_strncasecmp(ZSTR_VAL(s), ZSTR_LEN(s), "http://", 7, 7) == 0) ||
           (ZSTR_LEN(s) >= 8 && zend_binary_strncasecmp(ZSTR_VAL(s), ZSTR_LEN(s), "https://", 8, 8) == 0);
}

static void count_call(const watch *w, uint64_t elapsed)
{
    watch_count *c = &counts[w - watches];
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
    zval *handle = first_object_arg(ex, 1);
    if (!handle) {
        return;
    }
    count_call(w, 0);
    pending *p = ecalloc(1, sizeof(*p));
    p->w = w;
    p->start_ns = nebula_mono_ns();
    ZVAL_UNDEF(&p->handle);
    p->frame_count = capture_frames(ex, p->frames);
    zend_hash_index_update_ptr(&transfers, Z_OBJ_HANDLE_P(handle), p);
}

static void transfer_end(zend_execute_data *ex, const watch *w)
{
    zval *handle = first_object_arg(ex, w->arg);
    if (!handle) {
        return;
    }
    pending *p = zend_hash_index_find_ptr(&transfers, Z_OBJ_HANDLE_P(handle));
    if (!p) {
        return;
    }
    uint64_t elapsed = nebula_mono_ns() - p->start_ns;
    uint16_t status = 0;
    zend_string *url = curl_url(handle, &status);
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
    if (open_depth >= MAX_OPEN) {
        return;  /* not tracked: its end finds no open slot */
    }
    pending *p = &open_calls[open_depth++];
    p->ex = ex;
    p->w = w;
    ZVAL_UNDEF(&p->handle);
    if (events >= MAX_EVENTS) {
        /* Past the limit the event is only counted: neither its text nor its frames are needed. */
        p->label = NULL;
        p->frame_count = 0;
        p->start_ns = nebula_mono_ns();
        return;
    }
    p->label = label_at_begin(ex, w);
    if (w->label == LABEL_CURL_HANDLE) {
        zval *handle = first_object_arg(ex, 0);
        if (handle) {
            ZVAL_COPY(&p->handle, handle);
        }
    }
    p->frame_count = capture_frames(ex, p->frames);
    p->start_ns = nebula_mono_ns();
}

static void call_end(zend_execute_data *ex, zval *return_value)
{
    if (!ready) {
        return;
    }
    int slot = open_depth - 1;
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

    if (events >= MAX_EVENTS) {
        if (nebula_request.active) {
            events_dropped++;
        }
        for (int i = slot; i < open_depth; i++) {
            pending_free(&open_calls[i]);
        }
        open_depth = slot;
        return;
    }
    uint8_t kind = p->w->kind;
    uint16_t status = 0;
    zend_string *label = p->label;
    p->label = NULL;
    if (p->w->label == LABEL_CURL_HANDLE) {
        label = curl_url(&p->handle, &status);
    } else {
        /* A cache miss returns false too: for caches, only an exception is a failure. */
        bool returned_false = return_value && Z_TYPE_P(return_value) == IS_FALSE && kind != IO_CACHE && kind != IO_QUEUE;
        bool failed = EG(exception) || returned_false;
        status = failed ? 1 : 0;
        if (kind == IO_FILE && label && is_http_url(label)) {
            kind = IO_HTTP;
        }
    }
    if (!label) {
        /* No text to show (a command given as an array, a prepared mysqli statement): the function names it. */
        label = zend_string_init(p->w->display, strlen(p->w->display), 0);
    }
    if (nebula_request.active) {
        emit(kind, p->start_ns, elapsed, status, label ? ZSTR_VAL(label) : "", label ? ZSTR_LEN(label) : 0,
             p->frames, p->frame_count);
    }
    if (label) {
        zend_string_release(label);
    }
    for (int i = slot; i < open_depth; i++) {
        pending_free(&open_calls[i]);
    }
    open_depth = slot;
}

/*
 * The functions are wrapped by replacing their handler, once every extension has started (mysqli or pgsql may
 * load after this one). The observer API would be simpler, but registering an observer makes every PHP
 * function call slower, observed or not (+30% on a call-heavy benchmark); a wrapped handler costs nothing to
 * the other functions, and to these only a test outside profiled requests.
 */
static zif_handler original_handlers[WATCH_COUNT];
static zend_internal_function *wrapped_functions[WATCH_COUNT];
static zend_result (*next_post_startup)(void);

/*
 * The watch of a wrapped function, found on each of its calls, profiled or not: by the addresses of its name
 * and class in an open-addressing table built once, rather than by comparing names with the 139 watches. The
 * copy of a method in a PHP subclass keeps the interned name and the internal class of the original.
 */
#define WATCH_INDEX_SIZE 512 /* a power of two, over twice WATCH_COUNT */
typedef struct {
    const zend_string      *name;
    const zend_class_entry *scope;
    uint16_t                watch;  /* index in watches + 1, 0 for an empty slot */
} watch_slot;
static watch_slot watch_index[WATCH_INDEX_SIZE];
_Static_assert(WATCH_COUNT * 2 <= WATCH_INDEX_SIZE, "watch_index must stay at most half full");

static size_t watch_hash(const zend_string *name, const zend_class_entry *scope)
{
    uintptr_t h = ((uintptr_t)name >> 3) * 31 + ((uintptr_t)scope >> 3);
    return (size_t)(h ^ (h >> 9)) & (WATCH_INDEX_SIZE - 1);
}

static void index_watch(const zend_internal_function *fn, size_t watch)
{
    size_t i = watch_hash(fn->function_name, fn->scope);
    while (watch_index[i].watch != 0) {
        i = (i + 1) & (WATCH_INDEX_SIZE - 1);
    }
    watch_index[i] = (watch_slot){fn->function_name, fn->scope, (uint16_t)(watch + 1)};
}

static const watch *indexed_watch(const zend_function *func)
{
    const zend_string *name = func->common.function_name;
    const zend_class_entry *scope = func->common.scope;
    for (size_t i = watch_hash(name, scope); watch_index[i].watch != 0; i = (i + 1) & (WATCH_INDEX_SIZE - 1)) {
        if (watch_index[i].name == name && watch_index[i].scope == scope) {
            return &watches[watch_index[i].watch - 1];
        }
    }
    return watch_of(func);
}

static ZEND_NAMED_FUNCTION(wrapped_handler)
{
    /* Only watched functions get this handler, so the lookup always succeeds. */
    const watch *w = indexed_watch(execute_data->func);
    zif_handler original = original_handlers[w - watches];
    if (!ready || !nebula_request.active) {
        original(INTERNAL_FUNCTION_PARAM_PASSTHRU);
        return;
    }
    call_begin(execute_data, w);
    original(INTERNAL_FUNCTION_PARAM_PASSTHRU);
    if (w->role == ROLE_CALL) {
        call_end(execute_data, return_value);
    }
}

static zend_internal_function *find_watched(const watch *w)
{
    HashTable *table = CG(function_table);
    if (w->scope) {
        zend_class_entry *ce = zend_hash_str_find_ptr(CG(class_table), w->scope, strlen(w->scope));
        if (!ce || ce->type != ZEND_INTERNAL_CLASS) {
            return NULL;
        }
        table = &ce->function_table;
    }
    zend_function *fn = zend_hash_str_find_ptr(table, w->name, strlen(w->name));
    return fn && fn->type == ZEND_INTERNAL_FUNCTION ? &fn->internal_function : NULL;
}

static zend_result wrap_functions(void)
{
    for (size_t i = 0; i < WATCH_COUNT; i++) {
        zend_internal_function *fn = find_watched(&watches[i]);
        if (fn && fn->handler != wrapped_handler) {
            original_handlers[i] = fn->handler;
            wrapped_functions[i] = fn;
            fn->handler = wrapped_handler;
            index_watch(fn, i);
        }
    }
    return next_post_startup ? next_post_startup() : SUCCESS;
}

void nebula_io_minit(void)
{
    next_post_startup = zend_post_startup_cb;
    zend_post_startup_cb = wrap_functions;
}

void nebula_io_mshutdown(void)
{
    for (size_t i = 0; i < WATCH_COUNT; i++) {
        if (wrapped_functions[i] && wrapped_functions[i]->handler == wrapped_handler) {
            wrapped_functions[i]->handler = original_handlers[i];
        }
        wrapped_functions[i] = NULL;
    }
}

void nebula_io_request_start(void)
{
    request_id = nebula_request.id;
    memset(counts, 0, sizeof(counts));
    open_depth = 0;
    events = 0;
    events_dropped = 0;
    zend_hash_init(&transfers, 8, NULL, transfer_dtor, 0);
    zend_hash_init(&frame_ids, 64, NULL, NULL, 0);
    last_count = 0;
    start_frames();
    start_events();
    ready = true;
}

static void send_counts(void)
{
    nebula_writer w;
    nebula_writer_init(&w, events_buf, sizeof(events_buf), NEBULA_MSG_CALL_STATS);
    nebula_put_u64(&w, request_id);
    bool any = false;
    for (size_t i = 0; i < WATCH_COUNT; i++) {
        if (counts[i].calls == 0) {
            continue;
        }
        size_t len = strlen(watches[i].display);
        nebula_put_str(&w, watches[i].display, len);
        nebula_put_u64(&w, counts[i].calls);
        nebula_put_u64(&w, counts[i].wall_ns);
        nebula_put_u64(&w, counts[i].wall_ns);  /* self: these functions call no PHP code */
        nebula_put_u64(&w, counts[i].max_ns);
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
    if (!ready) {
        return;
    }
    ready = false;
    flush_events();
    send_counts();
    if (events_dropped > 0) {
        /* An empty event of kind 0 carries the number of events left out, in its duration field. */
        start_events();
        nebula_put_u8(&events_writer, 0);
        nebula_put_u64(&events_writer, 0);
        nebula_put_u64(&events_writer, events_dropped);
        nebula_put_u16(&events_writer, 0);
        nebula_put_str(&events_writer, "", 0);
        nebula_put_u16(&events_writer, 0);
        events_pending = 1;
        nebula_transport_send_control(&events_writer);
    }
    for (int i = 0; i < open_depth; i++) {
        pending_free(&open_calls[i]);
    }
    open_depth = 0;
    zend_hash_destroy(&transfers);
    zend_hash_destroy(&frame_ids);
}
