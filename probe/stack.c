#include "stack.h"
#include "sampler.h"
#include "protocol.h"

#include "Zend/zend_compile.h"
#include <string.h>
#include <sys/uio.h>
#include <errno.h>
#include <time.h>

static const char *basename_of(const char *path)
{
    const char *slash = strrchr(path, '/');
    return slash ? slash + 1 : path;
}

static size_t copy_name(char *out, size_t cap, const char *a, size_t a_len, const char *b, size_t b_len)
{
    size_t len = 0;
    if (a_len > cap) {
        a_len = cap;
    }
    memcpy(out, a, a_len);
    len = a_len;
    if (b && len < cap) {
        if (b_len > cap - len) {
            b_len = cap - len;
        }
        memcpy(out + len, b, b_len);
        len += b_len;
    }
    return len;
}

/*
 * Twig compiles each template to a class __TwigTemplate_<hash>, whose getTemplateName() returns the template's
 * name as a literal. It is read from the opcodes, without running PHP, so that a frame reads
 * "components/card.html.twig::block_body" instead of a hash.
 */
static zend_string *twig_template_name(zend_class_entry *ce)
{
    static const char prefix[] = "__TwigTemplate_";
    if (ZSTR_LEN(ce->name) < sizeof(prefix) - 1 || memcmp(ZSTR_VAL(ce->name), prefix, sizeof(prefix) - 1) != 0) {
        return NULL;
    }
    zend_function *fn = zend_hash_str_find_ptr(&ce->function_table, "gettemplatename", sizeof("gettemplatename") - 1);
    if (!fn || fn->type != ZEND_USER_FUNCTION) {
        return NULL;
    }
    const zend_op_array *op_array = &fn->op_array;
    for (uint32_t i = 0; i < op_array->last && i < 8; i++) {
        const zend_op *op = &op_array->opcodes[i];
        if (op->opcode == ZEND_RETURN && op->op1_type == IS_CONST) {
            zval *value = RT_CONSTANT(op, op->op1);
            return Z_TYPE_P(value) == IS_STRING ? Z_STR_P(value) : NULL;
        }
    }
    return NULL;
}

size_t nebula_frame_name(zend_execute_data *ex, bool outermost, char *out, size_t cap)
{
    zend_function *func = ex->func;
    if (!func) {
        return 0;
    }
    if (func->common.function_name) {
        const zend_string *fn = func->common.function_name;
        if (func->common.scope && func->common.scope->name) {
            const zend_string *cls = twig_template_name(func->common.scope);
            if (!cls) {
                cls = func->common.scope->name;
            }
            size_t len = copy_name(out, cap, ZSTR_VAL(cls), ZSTR_LEN(cls), "::", 2);
            return len + copy_name(out + len, cap - len, ZSTR_VAL(fn), ZSTR_LEN(fn), NULL, 0);
        }
        return copy_name(out, cap, ZSTR_VAL(fn), ZSTR_LEN(fn), NULL, 0);
    }
    /* Code of eval(), and of php -r, which runs it the same way with no script around it. */
    if (func->type == ZEND_EVAL_CODE) {
        return outermost ? copy_name(out, cap, "{main}", 6, NULL, 0) : copy_name(out, cap, "eval()", 6, NULL, 0);
    }
    if (func->type == ZEND_USER_FUNCTION && func->op_array.filename) {
        if (outermost) {
            return copy_name(out, cap, "{main}", 6, NULL, 0);
        }
        const char *file = basename_of(ZSTR_VAL(func->op_array.filename));
        return copy_name(out, cap, "include ", 8, file, strlen(file));
    }
    /* The bottom frame of a fiber: PHP runs the fiber's callable from an internal function with no name. */
    if (func->type == ZEND_INTERNAL_FUNCTION) {
        return copy_name(out, cap, "{fiber}", 7, NULL, 0);
    }
    return copy_name(out, cap, "{unknown}", 9, NULL, 0);
}

bool nebula_is_outermost(zend_execute_data *ex)
{
    for (zend_execute_data *prev = ex->prev_execute_data; prev; prev = prev->prev_execute_data) {
        if (prev->func) {
            return false;
        }
    }
    return true;
}

/*
 * Samples leave in batches of up to NEBULA_SEND_MANY_MAX datagrams, one system call each: waking the agent is
 * most of the cost of a send (some 17 us of 19 under a hypervisor), and a batch wakes it once. A batch also
 * leaves when its oldest sample is SAMPLE_BATCH_AGE_NS old, so that a running request stays visible, and at
 * the end of the profile. Each sample stays a datagram of its own: the protocol does not change.
 * Per PHP thread: threads of a ZTS build sample at the same time.
 */
#define SAMPLE_BATCH_AGE_NS 100000000ULL
typedef struct {
    uint8_t  bytes[NEBULA_DGRAM_MAX];  /* the datagrams, one after the other */
    size_t   used;
    unsigned count;
    size_t   lengths[NEBULA_SEND_MANY_MAX];
    uint64_t since_ns;                 /* when the oldest one was written */
} sample_batch;
ZEND_TLS sample_batch batch;
ZEND_TLS zend_execute_data *frames[NEBULA_MAX_FRAMES];

void nebula_samples_flush(bool wait_for_room)
{
    if (batch.count == 0) {
        return;
    }
    struct iovec datagrams[NEBULA_SEND_MANY_MAX];
    size_t offset = 0;
    for (unsigned i = 0; i < batch.count; i++) {
        datagrams[i].iov_base = batch.bytes + offset;
        datagrams[i].iov_len = batch.lengths[i];
        offset += batch.lengths[i];
    }
    unsigned sent = 0;
    for (int attempt = 0; sent < batch.count; attempt++) {
        errno = 0;
        int n = nebula_transport_send_many(datagrams + sent, batch.count - sent);
        if (n > 0) {
            sent += (unsigned)n;
            continue;
        }
        /* At the end of a profile, wait a little (2 ms at most) for room in the agent's socket rather than lose the
         * last samples; they would also push out the events and the end message that follow. */
        if (!wait_for_room || attempt >= 20 || (errno != EAGAIN && errno != EWOULDBLOCK)) {
            break;
        }
        struct timespec pause = {0, 100000};
        nanosleep(&pause, NULL);
    }
    unsigned lost = batch.count - sent;
    /* They were counted as sent when they joined the batch. */
    nebula_request.samples -= lost;
    nebula_request.dropped += lost;
    nebula_samples_discard();
}

void nebula_samples_discard(void)
{
    batch.count = 0;
    batch.used = 0;
}

/* Writes the sample at the end of the batch; false when it does not fit in the room left. */
static bool write_sample(uint32_t weight, uint32_t kept, bool truncated, uint64_t offset_ns)
{
    nebula_writer w;
    nebula_writer_init(&w, batch.bytes + batch.used, sizeof(batch.bytes) - batch.used, NEBULA_MSG_SAMPLE);
    nebula_put_u64(&w, nebula_request.id);
    nebula_put_u64(&w, offset_ns);
    nebula_put_u32(&w, weight);
    nebula_put_u64(&w, nebula_cpu_ns() - nebula_request.start_cpu_ns);
    nebula_put_u64(&w, (uint64_t)zend_memory_usage(0));
    nebula_put_u16(&w, (uint16_t)(kept + (truncated ? 1 : 0)));

    /* Frames go root first, as a flame graph reads them. */
    if (truncated) {
        nebula_put_str(&w, "[truncated]", 11);
    }
    char name[NEBULA_MAX_FRAME_NAME];
    for (int i = (int)kept - 1; i >= 0 && !w.overflow; i--) {
        bool outermost = !truncated && i == (int)kept - 1 && nebula_is_outermost(frames[i]);
        size_t len = nebula_frame_name(frames[i], outermost, name, sizeof(name));
        nebula_put_str(&w, name, len);
    }
    if (w.overflow) {
        return false;
    }
    batch.lengths[batch.count++] = w.len;
    batch.used += w.len;
    return true;
}

bool nebula_send_sample(zend_execute_data *ex, uint32_t weight)
{
    /* Walks from the leaf: a deeper stack keeps its NEBULA_MAX_FRAMES leaf-most frames. */
    uint32_t depth = 0;
    for (zend_execute_data *cur = ex; cur; cur = cur->prev_execute_data) {
        if (cur->func) {
            if (depth < NEBULA_MAX_FRAMES) {
                frames[depth] = cur;
            }
            depth++;
        }
    }
    bool truncated = depth > NEBULA_MAX_FRAMES;
    uint32_t kept = truncated ? NEBULA_MAX_FRAMES - 1 : depth;

    uint64_t now = nebula_mono_ns();
    uint64_t offset_ns = now - nebula_request.start_mono_ns;
    if (!write_sample(weight, kept, truncated, offset_ns)) {
        if (batch.count == 0) {
            return false; /* larger than a datagram */
        }
        nebula_samples_flush(false);
        if (!write_sample(weight, kept, truncated, offset_ns)) {
            return false;
        }
    }
    if (batch.count == 1) {
        batch.since_ns = now;
    }
    return true;
}

void nebula_samples_flush_if_due(void)
{
    if (batch.count == NEBULA_SEND_MANY_MAX ||
        (batch.count > 0 && nebula_mono_ns() - batch.since_ns >= SAMPLE_BATCH_AGE_NS)) {
        nebula_samples_flush(false);
    }
}
