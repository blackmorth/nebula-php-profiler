/*
 * Unit tests of probe/stack.c: how frames are named, and samples from a call stack to the datagrams the agent
 * receives (root first, truncated past NEBULA_MAX_FRAMES, sent in batches). Built against PHP's headers in a PHP
 * container, without the PHP runtime: call stacks are made by hand, and the few engine and sampler functions
 * stack.c calls are defined below, the clock among them so that batches age when the test says.
 * Usage: make probe-test
 */
#ifndef _GNU_SOURCE
# define _GNU_SOURCE
#endif
#include "../../probe/stack.h"
#include "../../probe/sampler.h"
#include "../../probe/protocol.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <unistd.h>

/* PHP's headers point snprintf at the engine's; the C library's will do here. */
#undef snprintf

static int failures;

#define CHECK(cond, ...)                                                                           \
    do {                                                                                           \
        if (!(cond)) {                                                                             \
            fprintf(stderr, "%s:%d: %s: ", __FILE__, __LINE__, __func__);                          \
            fprintf(stderr, __VA_ARGS__);                                                          \
            fputc('\n', stderr);                                                                   \
            failures++;                                                                            \
        }                                                                                          \
    } while (0)

/* ── what stack.c needs from the sampler and the engine ──────────────────── */

ZEND_EXT_TLS nebula_request_t nebula_request;
static uint64_t clock_ns = 1000000000ULL;
uint64_t nebula_mono_ns(void) { return clock_ns; }
uint64_t nebula_cpu_ns(void) { return 0; }
ZEND_API size_t zend_memory_usage(bool real_usage) { return 4096; }

/* The class table lookup of Twig's getTemplateName(), for the one fake template class of the tests. */
static HashTable *template_methods;
static zval template_method;
ZEND_API zval *ZEND_FASTCALL zend_hash_str_find(const HashTable *ht, const char *key, size_t len)
{
    return ht == template_methods && len == strlen("gettemplatename") && memcmp(key, "gettemplatename", len) == 0
        ? &template_method : NULL;
}

/* ── call stacks made by hand ────────────────────────────────────────────── */

/* Every fake structure comes from here, and is freed at the end of the tests. */
static void *made[4096];
static size_t made_count;
static void *make(size_t size)
{
    void *p = calloc(1, size);
    if (!p || made_count == sizeof(made) / sizeof(made[0])) {
        abort();
    }
    return made[made_count++] = p;
}

static void free_made(void)
{
    while (made_count > 0) {
        free(made[--made_count]);
    }
}

static zend_string *name(const char *text)
{
    size_t len = strlen(text);
    zend_string *s = make(_ZSTR_STRUCT_SIZE(len));
    ZSTR_LEN(s) = len;
    memcpy(ZSTR_VAL(s), text, len + 1);
    return s;
}

static zend_function *function(const char *function_name, zend_class_entry *scope)
{
    zend_function *f = make(sizeof(zend_function));
    f->type = ZEND_USER_FUNCTION;
    f->common.function_name = name(function_name);
    f->common.scope = scope;
    return f;
}

static zend_function *script(const char *filename, uint8_t type)
{
    zend_function *f = make(sizeof(zend_function));
    f->type = type;
    f->op_array.filename = name(filename);
    return f;
}

static zend_class_entry *class_named(const char *class_name)
{
    zend_class_entry *ce = make(sizeof(zend_class_entry));
    ce->name = name(class_name);
    return ce;
}

/* frames[0] is the leaf; the last one is the script PHP started with. */
static zend_execute_data *stack_of(zend_function **functions, size_t count)
{
    zend_execute_data *frames = make(count * sizeof(zend_execute_data));
    for (size_t i = 0; i < count; i++) {
        frames[i].func = functions[i];
        frames[i].prev_execute_data = i + 1 < count ? &frames[i + 1] : NULL;
    }
    return frames;
}

static void check_name(zend_execute_data *ex, bool outermost, const char *want)
{
    char out[NEBULA_MAX_FRAME_NAME];
    size_t len = nebula_frame_name(ex, outermost, out, sizeof(out));
    CHECK(len == strlen(want) && memcmp(out, want, len) == 0, "expected \"%s\", got \"%.*s\"", want, (int)len, out);
}

static void test_frame_names(void)
{
    zend_execute_data ex;
    memset(&ex, 0, sizeof(ex));
    ex.func = function("index", class_named("App\\Controller\\BlogController"));
    check_name(&ex, false, "App\\Controller\\BlogController::index");
    ex.func = function("str_contains", NULL);
    check_name(&ex, false, "str_contains");
    ex.func = function("{closure}", NULL);
    check_name(&ex, false, "{closure}");
    ex.func = script("/var/www/public/index.php", ZEND_USER_FUNCTION);
    check_name(&ex, true, "{main}");
    check_name(&ex, false, "include index.php");
    ex.func = script("/var/www/x.php(3) : eval()'d code", ZEND_EVAL_CODE);
    check_name(&ex, true, "{main}"); /* php -r */
    check_name(&ex, false, "eval()");
    ex.func = make(sizeof(zend_function));
    ex.func->type = ZEND_INTERNAL_FUNCTION;
    check_name(&ex, false, "{fiber}"); /* the internal function, without a name, that runs a fiber */
    ex.func = make(sizeof(zend_function));
    ex.func->type = ZEND_USER_FUNCTION;
    check_name(&ex, false, "{unknown}"); /* code without a name or a file */
    ex.func = NULL;
    char out[8];
    CHECK(nebula_frame_name(&ex, false, out, sizeof(out)) == 0, "a frame without function has no name");
}

/* A name longer than the room left is cut, never written past it (AddressSanitizer would say). */
static void test_long_names_are_cut_to_the_room(void)
{
    char long_class[400];
    memset(long_class, 'C', sizeof(long_class) - 1);
    long_class[sizeof(long_class) - 1] = '\0';
    zend_execute_data ex;
    memset(&ex, 0, sizeof(ex));
    ex.func = function("method", class_named(long_class));
    char *out = malloc(NEBULA_MAX_FRAME_NAME);
    CHECK(nebula_frame_name(&ex, false, out, NEBULA_MAX_FRAME_NAME) == NEBULA_MAX_FRAME_NAME, "cut to the room");
    free(out);
    ex.func = function("abcdef", class_named("Klass"));
    out = malloc(9);
    size_t len = nebula_frame_name(&ex, false, out, 9);
    CHECK(len == 9 && memcmp(out, "Klass::ab", 9) == 0, "got \"%.*s\"", (int)len, out);
    free(out);
}

/* Twig's compiled templates are named after the template, read from getTemplateName()'s opcodes. */
static void test_twig_templates_are_named_after_their_file(void)
{
    zend_class_entry *ce = class_named("__TwigTemplate_6a1f0c");
    template_methods = &ce->function_table;

    /* getTemplateName() { return "blog/show.html.twig"; }: one ZEND_RETURN of a literal placed after it. */
    struct {
        zend_op opcodes[1];
        zval    literal;
    } *code = make(sizeof(*code));
    code->opcodes[0].opcode = ZEND_RETURN;
    code->opcodes[0].op1_type = IS_CONST;
    ZVAL_STR(&code->literal, name("blog/show.html.twig"));
#if ZEND_USE_ABS_CONST_ADDR
    code->opcodes[0].op1.zv = &code->literal;
#else
    code->opcodes[0].op1.constant = (uint32_t)((char *)&code->literal - (char *)&code->opcodes[0]);
#endif
    zend_function *get_template_name = make(sizeof(zend_function));
    get_template_name->type = ZEND_USER_FUNCTION;
    get_template_name->op_array.opcodes = code->opcodes;
    get_template_name->op_array.last = 1;
    ZVAL_PTR(&template_method, get_template_name);

    zend_execute_data ex;
    memset(&ex, 0, sizeof(ex));
    ex.func = function("block_body", ce);
    check_name(&ex, false, "blog/show.html.twig::block_body");

    /* Another class with the prefix but no such method keeps its own name. */
    ex.func = function("doDisplay", class_named("__TwigTemplate_without_method"));
    check_name(&ex, false, "__TwigTemplate_without_method::doDisplay");
    template_methods = NULL;
}

/* ── samples, as the agent receives them ─────────────────────────────────── */

static char socket_path[108];
static int agent = -1;

static void agent_listen(void)
{
    unlink(socket_path);
    agent = socket(AF_UNIX, SOCK_DGRAM | SOCK_CLOEXEC, 0);
    struct sockaddr_un addr = {.sun_family = AF_UNIX};
    strcpy(addr.sun_path, socket_path);
    if (agent < 0 || bind(agent, (struct sockaddr *)&addr, sizeof(addr)) != 0) {
        perror("agent socket");
        exit(2);
    }
}

typedef struct {
    uint64_t request_id;
    uint32_t weight;
    uint16_t frame_count;
    char     frames[NEBULA_MAX_FRAMES][NEBULA_MAX_FRAME_NAME + 1];
} sample;

static uint64_t get_le(const uint8_t *p, int bytes)
{
    uint64_t v = 0;
    for (int i = bytes - 1; i >= 0; i--) {
        v = v << 8 | p[i];
    }
    return v;
}

/* Receives one datagram, if one is waiting, and decodes the sample in it (docs/protocol.md). */
static bool receive_sample(sample *s)
{
    static uint8_t buf[NEBULA_DGRAM_MAX];
    ssize_t n = recv(agent, buf, sizeof(buf), MSG_DONTWAIT);
    if (n < 0) {
        return false;
    }
    CHECK(n >= 4 + 38 && buf[0] == 'N' && buf[1] == 'B' && buf[3] == NEBULA_MSG_SAMPLE, "not a sample");
    const uint8_t *p = buf + 4;
    s->request_id = get_le(p, 8);
    s->weight = (uint32_t)get_le(p + 16, 4);
    s->frame_count = (uint16_t)get_le(p + 36, 2);
    p += 38;
    for (uint16_t i = 0; i < s->frame_count && i < NEBULA_MAX_FRAMES; i++) {
        size_t len = get_le(p, 2);
        memcpy(s->frames[i], p + 2, len);
        s->frames[i][len] = '\0';
        p += 2 + len;
    }
    CHECK(p == buf + n, "the datagram holds %zd bytes, the sample %td", n, p - buf);
    return true;
}

static size_t pending_datagrams(void)
{
    size_t n = 0;
    sample s;
    while (receive_sample(&s)) {
        n++;
    }
    return n;
}

static void start_request(uint64_t id)
{
    memset(&nebula_request, 0, sizeof(nebula_request));
    nebula_request.active = true;
    nebula_request.id = id;
    nebula_request.start_mono_ns = clock_ns;
}

/* The sampler's side: a sample counts as sent once in the batch. */
static void take_sample(zend_execute_data *leaf, uint32_t weight)
{
    if (nebula_send_sample(leaf, weight)) {
        nebula_request.samples++;
    }
    nebula_samples_flush_if_due();
}

static zend_execute_data *blog_stack(void)
{
    zend_function *functions[] = {
        function("execute", class_named("PDOStatement")),
        function("index", class_named("App\\Controller\\BlogController")),
        script("/var/www/public/index.php", ZEND_USER_FUNCTION),
    };
    return stack_of(functions, 3);
}

static void test_a_sample_goes_root_first(void)
{
    start_request(42);
    take_sample(blog_stack(), 3);
    nebula_samples_flush(false);
    sample s;
    CHECK(receive_sample(&s), "the sample did not arrive");
    CHECK(s.request_id == 42 && s.weight == 3, "request %llu weight %u", (unsigned long long)s.request_id, s.weight);
    CHECK(s.frame_count == 3, "%u frames", s.frame_count);
    CHECK(strcmp(s.frames[0], "{main}") == 0, "root %s", s.frames[0]);
    CHECK(strcmp(s.frames[1], "App\\Controller\\BlogController::index") == 0, "%s", s.frames[1]);
    CHECK(strcmp(s.frames[2], "PDOStatement::execute") == 0, "leaf %s", s.frames[2]);
}

/* Deeper than NEBULA_MAX_FRAMES: the leaf-most frames stay, under a "[truncated]" root. */
static void test_a_deep_stack_keeps_its_leaf_most_frames(void)
{
    enum { DEPTH = NEBULA_MAX_FRAMES + 72 };
    zend_function *functions[DEPTH];
    for (int i = 0; i < DEPTH - 1; i++) {
        char text[32];
        snprintf(text, sizeof(text), "f%d", i);
        functions[i] = function(text, NULL);
    }
    functions[DEPTH - 1] = script("/app/run.php", ZEND_USER_FUNCTION);
    start_request(43);
    take_sample(stack_of(functions, DEPTH), 1);
    nebula_samples_flush(false);
    sample s;
    CHECK(receive_sample(&s), "the sample did not arrive");
    CHECK(s.frame_count == NEBULA_MAX_FRAMES, "%u frames", s.frame_count);
    CHECK(strcmp(s.frames[0], "[truncated]") == 0, "root %s", s.frames[0]);
    char want[32];
    snprintf(want, sizeof(want), "f%d", NEBULA_MAX_FRAMES - 2);
    CHECK(strcmp(s.frames[1], want) == 0, "first kept %s, expected %s", s.frames[1], want);
    CHECK(strcmp(s.frames[NEBULA_MAX_FRAMES - 1], "f0") == 0, "leaf %s", s.frames[NEBULA_MAX_FRAMES - 1]);
}

/* Samples wait for a full batch or for the oldest to be SAMPLE_BATCH_AGE_NS (100 ms) old. */
static void test_samples_leave_in_batches(void)
{
    start_request(44);
    zend_execute_data *stack = blog_stack();
    for (int i = 0; i < NEBULA_SEND_MANY_MAX - 1; i++) {
        take_sample(stack, 1);
        clock_ns += 1000000;
    }
    CHECK(pending_datagrams() == 0, "a batch left before it was full or old");
    take_sample(stack, 1);
    CHECK(pending_datagrams() == NEBULA_SEND_MANY_MAX, "a full batch did not leave");

    take_sample(stack, 1);
    clock_ns += 99000000;
    nebula_samples_flush_if_due();
    CHECK(pending_datagrams() == 0, "a batch left at 99 ms");
    clock_ns += 1000000;
    nebula_samples_flush_if_due();
    CHECK(pending_datagrams() == 1, "a batch 100 ms old did not leave");
    CHECK(nebula_request.samples == NEBULA_SEND_MANY_MAX + 1 && nebula_request.dropped == 0,
          "samples %u dropped %u", nebula_request.samples, nebula_request.dropped);
}

/* With nobody to receive them, the samples of a batch move from sent to dropped. */
static void test_lost_samples_are_counted_as_dropped(void)
{
    close(agent);
    unlink(socket_path);
    start_request(45);
    zend_execute_data *stack = blog_stack();
    take_sample(stack, 1);
    take_sample(stack, 1);
    CHECK(nebula_request.samples == 2, "%u in the batch", nebula_request.samples);
    nebula_samples_flush(false);
    CHECK(nebula_request.samples == 0 && nebula_request.dropped == 2,
          "samples %u dropped %u", nebula_request.samples, nebula_request.dropped);
    agent_listen();
}

/* A forked child forgets its parent's batch. */
static void test_a_discarded_batch_is_not_sent(void)
{
    start_request(46);
    take_sample(blog_stack(), 1);
    nebula_samples_discard();
    nebula_samples_flush(false);
    CHECK(pending_datagrams() == 0, "a discarded sample was sent");
}

int main(void)
{
    snprintf(socket_path, sizeof(socket_path), "/tmp/nebula-stack-test-%d.sock", (int)getpid());
    test_frame_names();
    test_long_names_are_cut_to_the_room();
    test_twig_templates_are_named_after_their_file();
    agent_listen();
    nebula_transport_open(socket_path);
    test_a_sample_goes_root_first();
    test_a_deep_stack_keeps_its_leaf_most_frames();
    test_samples_leave_in_batches();
    test_lost_samples_are_counted_as_dropped();
    test_a_discarded_batch_is_not_sent();
    nebula_transport_close();
    close(agent);
    unlink(socket_path);
    free_made();
    if (failures > 0) {
        fprintf(stderr, "%d failure(s)\n", failures);
        return 1;
    }
    printf("stack: ok\n");
    return 0;
}
