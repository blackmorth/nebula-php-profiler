/*
 * Sampling without touching the hot path.
 *
 * A timer thread wakes every interval, counts a tick and raises EG(vm_interrupt). The engine checks that
 * flag at function entries and loop back-edges and then calls zend_interrupt_function, which records the
 * call stack with a weight equal to the ticks elapsed since the previous sample. Time spent inside a
 * blocking internal call (sleep, a database query) is therefore charged, with its full weight, to the PHP
 * function that made the call. When no request is profiled the thread does not exist and PHP runs at full
 * speed: nothing is hooked into function calls.
 *
 * The thread also sends a heartbeat every second, so that the agent can tell a request still running (maybe
 * blocked in a long call, when no sample can be taken) from one whose process died without its end message.
 */
#include "sampler.h"
#include "stack.h"
#include "protocol.h"

#include "Zend/zend_atomic.h"

#define HEARTBEAT_NS 1000000000ULL
#include <errno.h>
#include <pthread.h>
#include <stdatomic.h>
#include <time.h>

nebula_request_t nebula_request;

static void (*previous_interrupt_function)(zend_execute_data *execute_data);

static pthread_t       timer_thread;
static bool            timer_started;
static pthread_mutex_t timer_mutex = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t  timer_cond;
static bool            timer_stop_requested;
static uint64_t        timer_interval_ns;
static atomic_uint     pending_ticks;

static uint64_t clock_ns(clockid_t clock)
{
    struct timespec ts;
    clock_gettime(clock, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + (uint64_t)ts.tv_nsec;
}

uint64_t nebula_mono_ns(void) { return clock_ns(CLOCK_MONOTONIC); }
uint64_t nebula_cpu_ns(void)  { return clock_ns(CLOCK_THREAD_CPUTIME_ID); }
uint64_t nebula_wall_ns(void) { return clock_ns(CLOCK_REALTIME); }

static void add_ns(struct timespec *ts, uint64_t ns)
{
    uint64_t total = (uint64_t)ts->tv_nsec + ns;
    ts->tv_sec += (time_t)(total / 1000000000ULL);
    ts->tv_nsec = (long)(total % 1000000000ULL);
}

static void send_heartbeat(uint64_t request_id)
{
    uint8_t buf[16];
    nebula_writer w;
    nebula_writer_init(&w, buf, sizeof(buf), NEBULA_MSG_HEARTBEAT);
    nebula_put_u64(&w, request_id);
    nebula_transport_send(&w);
}

static void *timer_main(void *arg)
{
    (void)arg;
    /* Written before the thread was created and not changed while it runs. */
    uint64_t request_id = nebula_request.id;
    struct timespec next;
    clock_gettime(CLOCK_MONOTONIC, &next);
    uint64_t next_heartbeat_ns = nebula_mono_ns() + HEARTBEAT_NS;

    pthread_mutex_lock(&timer_mutex);
    while (!timer_stop_requested) {
        add_ns(&next, timer_interval_ns);
        int rc = 0;
        while (!timer_stop_requested && rc != ETIMEDOUT) {
            rc = pthread_cond_timedwait(&timer_cond, &timer_mutex, &next);
        }
        if (timer_stop_requested) {
            break;
        }
        atomic_fetch_add_explicit(&pending_ticks, 1, memory_order_relaxed);
        zend_atomic_bool_store_ex(&EG(vm_interrupt), true);

        uint64_t now = nebula_mono_ns();
        if (now >= next_heartbeat_ns) {
            send_heartbeat(request_id);
            next_heartbeat_ns = now + HEARTBEAT_NS;
        }
    }
    pthread_mutex_unlock(&timer_mutex);
    return NULL;
}

static void nebula_interrupt(zend_execute_data *execute_data)
{
    unsigned ticks = atomic_exchange_explicit(&pending_ticks, 0, memory_order_relaxed);
    if (ticks > 0 && nebula_request.active && execute_data) {
        if (nebula_send_sample(execute_data, ticks)) {
            nebula_request.samples++;
        } else {
            nebula_request.dropped++;
        }
    }
    if (previous_interrupt_function) {
        previous_interrupt_function(execute_data);
    }
}

static void init_timer_cond(void)
{
    pthread_condattr_t attr;
    pthread_condattr_init(&attr);
    pthread_condattr_setclock(&attr, CLOCK_MONOTONIC);
    pthread_cond_init(&timer_cond, &attr);
    pthread_condattr_destroy(&attr);
}

/*
 * In a child of pcntl_fork() the timer thread does not exist: the child does not carry on the parent's
 * profile (same request id, no ticks), and must not wait for that thread at the end of the script. The mutex
 * and condition are copied in the state the thread left them, a waiter included, which would make
 * pthread_cond_destroy() block: they are made anew.
 */
static void forget_profile_in_child(void)
{
    timer_started = false;
    nebula_request.active = false;
    pthread_mutex_init(&timer_mutex, NULL);
    init_timer_cond();
}

void nebula_sampler_minit(void)
{
    pthread_atfork(NULL, NULL, forget_profile_in_child);
    init_timer_cond();

    previous_interrupt_function = zend_interrupt_function;
    zend_interrupt_function = nebula_interrupt;
}

void nebula_sampler_mshutdown(void)
{
    nebula_sampler_stop();
    zend_interrupt_function = previous_interrupt_function;
    pthread_cond_destroy(&timer_cond);
}

void nebula_sampler_start(uint64_t interval_ns)
{
    if (timer_started) {
        return;
    }
    atomic_store(&pending_ticks, 0);
    timer_interval_ns = interval_ns;
    timer_stop_requested = false;
    timer_started = pthread_create(&timer_thread, NULL, timer_main, NULL) == 0;
}

void nebula_sampler_stop(void)
{
    if (!timer_started) {
        return;
    }
    pthread_mutex_lock(&timer_mutex);
    timer_stop_requested = true;
    pthread_cond_signal(&timer_cond);
    pthread_mutex_unlock(&timer_mutex);
    pthread_join(timer_thread, NULL);
    timer_started = false;
}
