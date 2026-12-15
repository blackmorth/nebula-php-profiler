/*
 * Sampling without touching the hot path.
 *
 * A timer thread wakes every interval, counts a tick and raises the vm_interrupt flag of the profiled PHP
 * thread. The engine checks that flag at function entries and loop back-edges and then calls
 * zend_interrupt_function, which records the call stack with a weight equal to the ticks elapsed since the
 * previous sample. Time spent inside a blocking internal call (sleep, a database query) is therefore charged,
 * with its full weight, to the PHP function that made the call. When no request is profiled the thread does
 * not exist and PHP runs at full speed: nothing is hooked into function calls.
 *
 * The thread also sends a heartbeat every second, so that the agent can tell a request still running (maybe
 * blocked in a long call, when no sample can be taken) from one whose process died without its end message.
 *
 * Thread-safe PHP (ZTS: FrankenPHP, Apache worker MPM) runs several requests at once in one process: each PHP
 * thread has its own request and its own timer, kept in thread-local storage (ZEND_TLS, plain statics in
 * a non-thread-safe build). The timer thread has no executor globals of its own, so it is handed the address
 * of its PHP thread's vm_interrupt flag.
 */
#include "sampler.h"
#include "stack.h"
#include "protocol.h"

#include "Zend/zend_atomic.h"

#include <errno.h>
#include <stdlib.h>
#include <pthread.h>
#include <signal.h>
#include <stdatomic.h>
#include <time.h>

#define HEARTBEAT_NS 1000000000ULL

ZEND_EXT_TLS nebula_request_t nebula_request;

/*
 * One timer thread per PHP thread, made at its first profile and kept: between two profiles it waits on its
 * condition, without waking. Beginning and ending a profile only signal it, which costs far less than making a
 * thread and joining it for every request. The struct is on the heap, shared with the timer thread; a pthread key
 * destructor ends the timer when its PHP thread ends (the threads of a ZTS server).
 */
typedef struct {
    bool              started;      /* thread running */
    pthread_t         thread;
    pthread_mutex_t   mutex;
    pthread_cond_t    cond;
    bool              quit;         /* the timer thread is to end */
    bool              profiling;    /* a profile is running: tick */
    uint64_t          profile;      /* counts the profiles begun: the thread tells a new one even when it missed a stop */
    uint64_t          interval_ns;
    bool              interrupts;   /* raise vm_interrupt at each tick; off, the thread only sends heartbeats */
    uint64_t          request_id;
    zend_atomic_bool *vm_interrupt; /* of the profiled PHP thread */
    atomic_uint       pending_ticks;
} nebula_timer;

ZEND_TLS nebula_timer *timer;
static pthread_key_t timer_key;

static void (*previous_interrupt_function)(zend_execute_data *execute_data);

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

/* Runs on its own thread: touches only the nebula_timer it is given, never thread-local or executor state. */
static void *timer_main(void *arg)
{
    nebula_timer *t = arg;
    pthread_mutex_lock(&t->mutex);
    while (!t->quit) {
        if (!t->profiling) {
            pthread_cond_wait(&t->cond, &t->mutex);
            continue;
        }
        uint64_t profile = t->profile;
        struct timespec next;
        clock_gettime(CLOCK_MONOTONIC, &next);
        uint64_t next_heartbeat_ns = nebula_mono_ns() + HEARTBEAT_NS;
        for (;;) {
            add_ns(&next, t->interval_ns);
            int rc = 0;
            while (!t->quit && t->profiling && t->profile == profile && rc != ETIMEDOUT) {
                rc = pthread_cond_timedwait(&t->cond, &t->mutex, &next);
            }
            if (t->quit || !t->profiling || t->profile != profile) {
                break;
            }
            if (t->interrupts) {
                atomic_fetch_add_explicit(&t->pending_ticks, 1, memory_order_relaxed);
                zend_atomic_bool_store_ex(t->vm_interrupt, true);
            }

            uint64_t now = nebula_mono_ns();
            if (now >= next_heartbeat_ns) {
                send_heartbeat(t->request_id);
                next_heartbeat_ns = now + HEARTBEAT_NS;
            }
        }
    }
    pthread_mutex_unlock(&t->mutex);
    return NULL;
}

/* Ends the timer thread of a PHP thread and frees it; the destructor of timer_key. */
static void timer_end(void *arg)
{
    nebula_timer *t = arg;
    if (!t) {
        return;
    }
    if (t->started) {
        pthread_mutex_lock(&t->mutex);
        t->quit = true;
        pthread_cond_signal(&t->cond);
        pthread_mutex_unlock(&t->mutex);
        pthread_join(t->thread, NULL);
    }
    pthread_cond_destroy(&t->cond);
    pthread_mutex_destroy(&t->mutex);
    free(t);
}

static void nebula_interrupt(zend_execute_data *execute_data)
{
    unsigned ticks = timer ? atomic_exchange_explicit(&timer->pending_ticks, 0, memory_order_relaxed) : 0;
    if (ticks > 0 && nebula_request.active && execute_data) {
        if (nebula_send_sample(execute_data, ticks)) {
            nebula_request.samples++;
        } else {
            nebula_request.dropped++;
        }
        nebula_samples_flush_if_due();
    }
    if (previous_interrupt_function) {
        previous_interrupt_function(execute_data);
    }
}

static void init_timer_sync(nebula_timer *t)
{
    pthread_condattr_t attr;
    pthread_condattr_init(&attr);
    pthread_condattr_setclock(&attr, CLOCK_MONOTONIC);
    pthread_cond_init(&t->cond, &attr);
    pthread_condattr_destroy(&attr);
    pthread_mutex_init(&t->mutex, NULL);
}

/*
 * In a child of pcntl_fork() the timer thread does not exist: the child does not carry on the parent's
 * profile (same request id, no ticks), and makes its own timer thread at its first profile. The mutex and
 * condition are copied in the state the thread left them, a waiter included, which would make
 * pthread_cond_destroy() block: they are made anew.
 */
static void forget_profile_in_child(void)
{
    nebula_request.active = false;
    nebula_samples_discard();
    if (timer) {
        timer->started = false;
        timer->profiling = false;
        timer->quit = false;
        init_timer_sync(timer);
    }
}

void nebula_sampler_minit(void)
{
    pthread_key_create(&timer_key, timer_end);
    pthread_atfork(NULL, NULL, forget_profile_in_child);
    previous_interrupt_function = zend_interrupt_function;
    zend_interrupt_function = nebula_interrupt;
}

void nebula_sampler_mshutdown(void)
{
    nebula_sampler_stop();
    /* This thread's timer; those of other threads ended with them. */
    if (timer) {
        pthread_setspecific(timer_key, NULL);
        timer_end(timer);
        timer = NULL;
    }
    zend_interrupt_function = previous_interrupt_function;
}

/*
 * The timer thread takes no signal (it inherits the mask set here): the kernel would hand it those the PHP thread
 * blocks, and a script that blocks one to wait for it (pcntl_sigprocmask, then pcntl_sigtimedwait) would see its
 * handler run at once and the wait fail.
 */
static void start_timer_thread(nebula_timer *t)
{
    sigset_t all, previous;
    sigfillset(&all);
    pthread_sigmask(SIG_SETMASK, &all, &previous);
    t->started = pthread_create(&t->thread, NULL, timer_main, t) == 0;
    pthread_sigmask(SIG_SETMASK, &previous, NULL);
}

void nebula_sampler_start(uint64_t interval_ns, bool interrupts)
{
    if (!timer) {
        timer = calloc(1, sizeof(*timer));
        if (!timer) {
            return;
        }
        init_timer_sync(timer);
        pthread_setspecific(timer_key, timer);
    }
    pthread_mutex_lock(&timer->mutex);
    atomic_store(&timer->pending_ticks, 0);
    /* Without samples the thread only keeps the request alive for the agent: it wakes once per heartbeat. */
    timer->interval_ns = interrupts ? interval_ns : HEARTBEAT_NS;
    timer->interrupts = interrupts;
    timer->request_id = nebula_request.id;
    timer->vm_interrupt = &EG(vm_interrupt);
    timer->profile++;
    timer->profiling = true;
    pthread_cond_signal(&timer->cond);
    pthread_mutex_unlock(&timer->mutex);
    if (!timer->started) {
        start_timer_thread(timer);
    }
}

void nebula_sampler_stop(void)
{
    if (!timer || !timer->profiling) {
        return;
    }
    /* Holding the mutex, the timer thread is waiting: once this returns, it counts no tick for this profile. */
    pthread_mutex_lock(&timer->mutex);
    timer->profiling = false;
    pthread_cond_signal(&timer->cond);
    pthread_mutex_unlock(&timer->mutex);
}
