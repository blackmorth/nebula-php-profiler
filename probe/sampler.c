#include "sampler.h"
#include "stack.h"
#include "ringbuf.h"
#include <pthread.h>
#include <time.h>
#include <unistd.h>

_Atomic int nebula_tick = 0;

static pthread_t sampler_thread;
static int running = 0;

static uint64_t now_ns()
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + ts.tv_nsec;
}

static void *nebula_thread_fn(void *arg)
{
    struct timespec ts;
    ts.tv_sec = 0;
    ts.tv_nsec = 1 * 1000 * 1000; // 1ms

    while (running) {
        nanosleep(&ts, NULL);
        atomic_store(&nebula_tick, 1);
    }
    return NULL;
}

void nebula_sample_now(zend_execute_data *ex)
{
    if (!ex || !nebula_ring) return;

    nebula_event_t ev;
    ev.ts = now_ns();
    ev.stack_hash = nebula_stack_hash(ex);

    nebula_ring_push(ev);
}

void nebula_sampler_start()
{
    running = 1;
    pthread_create(&sampler_thread, NULL, nebula_thread_fn, NULL);
}

void nebula_sampler_stop()
{
    running = 0;
    pthread_join(sampler_thread, NULL);
}
