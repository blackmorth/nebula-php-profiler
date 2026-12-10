#include "callstats.h"
#include "sampler.h"
#include "stack.h"
#include "protocol.h"

#include "Zend/zend_extensions.h"
#include "Zend/zend_observer.h"
#include "SAPI.h"

typedef struct {
    zend_string *name;
    uint64_t     calls;
    uint64_t     wall_ticks;  /* inclusive, in call_clock() units until the request ends */
    uint64_t     self_ticks;  /* minus the time of the observed calls it made */
    uint64_t     max_ticks;
    int64_t      memory;      /* net bytes allocated during the calls */
} call_stat;

typedef struct {
    zend_execute_data *ex;
    uint32_t           stat;  /* index in stats */
    uint64_t           start_ticks;
    uint64_t           children_ticks;
    size_t             start_memory;
} open_call;

#define MAX_OPEN_CALLS 1024

/*
 * Each function finds its entry through a slot of its runtime cache rather than a hash lookup, which counted
 * for a good part of the cost of a call. The slot holds the profile's generation in its high half and the entry
 * index + 1 in its low half: a slot left by an earlier profile of the same long-running script reads as empty.
 */
static int  stat_slot_handle = -1;
ZEND_TLS uint32_t   stats_generation;  /* outlives the profiles: see above */
ZEND_TLS open_call  open_calls[MAX_OPEN_CALLS];  /* those below counting.open_depth are under way */

/* One profile's counts; nebula_callstats_request_start() zeroes all of it at once. */
typedef struct {
    bool       ready;
    call_stat *stats;
    uint32_t   count;
    uint32_t   capacity;
    int        open_depth;
    int        skipped_depth;  /* calls past MAX_OPEN_CALLS, ignored */
    uint64_t   start_ticks;    /* the counter and the clock when the profile started, to convert ticks */
    uint64_t   start_ns;
} profile_counts;
ZEND_TLS profile_counts counting;

/*
 * Two clock reads per call are half the cost of observing it, and clock_gettime() costs several times a read of
 * the CPU's own counter. Calls are timed in counter ticks, turned into nanoseconds at the end of the request by
 * the ratio of the two clocks over the request itself: no calibration. The counter must tick at a constant rate
 * on every core (an "invariant" TSC on x86; always so for the generic timer of arm64), otherwise
 * clock_gettime() is used.
 */
#if defined(__x86_64__)
# include <cpuid.h>
# include <x86intrin.h>
# include <stdio.h>
static inline uint64_t cpu_counter(void) { return __rdtsc(); }
/* Hypervisors may hide the CPUID bit; the kernel's own choice of the TSC as its clock says as much. */
static bool kernel_clock_is_tsc(void)
{
    char name[64] = "";
    FILE *f = fopen("/sys/devices/system/clocksource/clocksource0/current_clocksource", "r");
    if (!f) {
        return false;
    }
    bool read = fgets(name, sizeof(name), f) != NULL;
    fclose(f);
    return read && (strcmp(name, "tsc\n") == 0 || strcmp(name, "hyperv_clocksource_tsc_page\n") == 0);
}
static bool cpu_counter_invariant(void)
{
    unsigned eax, ebx, ecx, edx;
    if (__get_cpuid(0x80000007, &eax, &ebx, &ecx, &edx) && (edx & (1u << 8))) {
        return true;
    }
    return kernel_clock_is_tsc();
}
#elif defined(__aarch64__)
static inline uint64_t cpu_counter(void)
{
    uint64_t value;
    __asm__ __volatile__("isb; mrs %0, cntvct_el0" : "=r"(value) : : "memory");
    return value;
}
static bool cpu_counter_invariant(void) { return true; }
#else
static inline uint64_t cpu_counter(void) { return 0; }
static bool cpu_counter_invariant(void) { return false; }
#endif

static bool use_cpu_counter;

static inline uint64_t call_clock(void)
{
    return EXPECTED(use_cpu_counter) ? cpu_counter() : nebula_mono_ns();
}

static uint32_t stat_for(zend_execute_data *ex)
{
    uintptr_t *slot = (uintptr_t *)&ZEND_OP_ARRAY_EXTENSION(&ex->func->op_array, stat_slot_handle);
    uintptr_t known = *slot;
    if (EXPECTED((uint32_t)(known >> 32) == stats_generation && (uint32_t)known != 0)) {
        return (uint32_t)known - 1;
    }
    if (counting.count == counting.capacity) {
        counting.capacity = counting.capacity ? counting.capacity * 2 : 256;
        counting.stats = safe_erealloc(counting.stats, counting.capacity, sizeof(*counting.stats), 0);
    }
    uint32_t index = counting.count++;
    call_stat *stat = &counting.stats[index];
    memset(stat, 0, sizeof(*stat));
    char name[NEBULA_MAX_FRAME_NAME];
    size_t len = nebula_frame_name(ex, nebula_is_outermost(ex), name, sizeof(name));
    stat->name = zend_string_init(name, len, 0);
    *slot = ((uintptr_t)stats_generation << 32) | (index + 1);
    return index;
}

static void observer_begin(zend_execute_data *ex)
{
    if (!nebula_request.active || !counting.ready) {
        return;
    }
    if (counting.open_depth >= MAX_OPEN_CALLS) {
        counting.skipped_depth++;
        return;
    }
    open_call *call = &open_calls[counting.open_depth++];
    call->ex = ex;
    call->stat = stat_for(ex);
    call->children_ticks = 0;
    call->start_memory = zend_memory_usage(0);
    call->start_ticks = call_clock();
}

/* The engine's end handler type takes ex as non-const. */
// cppcheck-suppress constParameterPointer
static void observer_end(zend_execute_data *ex, zval *return_value)
{
    (void)return_value;
    if (!nebula_request.active || !counting.ready) {
        return;
    }
    if (counting.skipped_depth > 0) {
        counting.skipped_depth--;
        return;
    }
    /* Usually the top call; generators and fibers can end calls out of order. */
    int slot = counting.open_depth - 1;
    while (slot >= 0 && open_calls[slot].ex != ex) {
        slot--;
    }
    if (slot < 0) {
        return;
    }
    uint64_t now = call_clock();
    open_call *call = &open_calls[slot];
    /* A counter read on another core can be a hair behind. */
    uint64_t elapsed = now > call->start_ticks ? now - call->start_ticks : 0;
    call_stat *stat = &counting.stats[call->stat];
    stat->calls++;
    stat->wall_ticks += elapsed;
    stat->self_ticks += elapsed > call->children_ticks ? elapsed - call->children_ticks : 0;
    if (elapsed > stat->max_ticks) {
        stat->max_ticks = elapsed;
    }
    stat->memory += (int64_t)zend_memory_usage(0) - (int64_t)call->start_memory;

    counting.open_depth = slot;
    if (slot > 0) {
        open_calls[slot - 1].children_ticks += elapsed;
    }
}

/*
 * The engine asks once per function and request whether to observe it, at its first call, and keeps the answer
 * in the request's runtime cache. Under a SAPI that starts every request with a fresh cache (PHP-FPM, Apache,
 * CGI, the built-in server), a function first called while no profile runs is left unobserved: requests that
 * are not profiled pay almost nothing. Elsewhere (CLI scripts, FrankenPHP workers) the cache outlives the
 * profiles started by nebula_start(), so every function is observed for the case a profile starts later.
 */
static bool observe_lazily;

// cppcheck-suppress constParameterCallback
static zend_observer_fcall_handlers observer_init(zend_execute_data *ex)
{
    /* Internal functions are seen by sampling; observing them would cost far more. */
    if (!ex->func || ex->func->type != ZEND_USER_FUNCTION) {
        return (zend_observer_fcall_handlers){NULL, NULL};
    }
    if (observe_lazily && !(nebula_request.active && counting.ready)) {
        return (zend_observer_fcall_handlers){NULL, NULL};
    }
    return (zend_observer_fcall_handlers){observer_begin, observer_end};
}

static bool sapi_resets_runtime_cache(void)
{
    static const char *const per_request[] = {"fpm-fcgi", "apache2handler", "cgi-fcgi", "cli-server", "litespeed"};
    for (size_t i = 0; i < sizeof(per_request) / sizeof(per_request[0]); i++) {
        if (strcmp(sapi_module.name, per_request[i]) == 0) {
            return true;
        }
    }
    return false;
}

void nebula_callstats_minit(void)
{
    observe_lazily = sapi_resets_runtime_cache();
    use_cpu_counter = cpu_counter_invariant();
    stat_slot_handle = zend_get_op_array_extension_handle("nebula");
    zend_observer_fcall_register(observer_init);
}

void nebula_callstats_request_start(void)
{
    memset(&counting, 0, sizeof(counting));
    /* 0 never names a profile, so that a slot still zero reads as empty; the counter wraps after 2^32 profiles. */
    // cppcheck-suppress knownConditionTrueFalse
    if (++stats_generation == 0) {
        stats_generation = 1;
    }
    counting.start_ns = nebula_mono_ns();
    counting.start_ticks = call_clock();
    counting.ready = true;
}

ZEND_TLS uint8_t dgram[NEBULA_DGRAM_MAX];

static void start_message(nebula_writer *w, uint64_t request_id)
{
    nebula_writer_init(w, dgram, sizeof(dgram), NEBULA_MSG_CALL_STATS);
    nebula_put_u64(w, request_id);
}

void nebula_callstats_request_end(uint64_t request_id)
{
    if (!counting.ready) {
        return;
    }
    uint64_t elapsed_ticks = call_clock() - counting.start_ticks;
    uint64_t elapsed_ns = nebula_mono_ns() - counting.start_ns;
    double ns_per_tick = use_cpu_counter && elapsed_ticks > 0 ? (double)elapsed_ns / (double)elapsed_ticks : 1.0;

    /* Entries are spread over as many datagrams as needed; each one stands alone. */
    nebula_writer w;
    start_message(&w, request_id);
    size_t entries = 0;
    for (uint32_t i = 0; i < counting.count; i++) {
        call_stat *stat = &counting.stats[i];
        if (stat->calls > 0) {
            size_t need = 2 + ZSTR_LEN(stat->name) + 5 * 8;
            if (nebula_writer_room(&w) < need && entries > 0) {
                nebula_transport_send_control(&w);
                start_message(&w, request_id);
                entries = 0;
            }
            nebula_put_str(&w, ZSTR_VAL(stat->name), ZSTR_LEN(stat->name));
            nebula_put_u64(&w, stat->calls);
            nebula_put_u64(&w, (uint64_t)((double)stat->wall_ticks * ns_per_tick));
            nebula_put_u64(&w, (uint64_t)((double)stat->self_ticks * ns_per_tick));
            nebula_put_u64(&w, (uint64_t)((double)stat->max_ticks * ns_per_tick));
            nebula_put_u64(&w, (uint64_t)stat->memory);
            entries++;
        }
        zend_string_release(stat->name);
    }
    if (entries > 0) {
        nebula_transport_send_control(&w);
    }
    if (counting.stats) {
        efree(counting.stats);
        counting.stats = NULL;
    }
    counting.ready = false;
}
