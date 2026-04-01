#include "sampler.h"
#include "ringbuf.h"
#include "stack.h"
#include "Zend/zend_execute.h"
#include <signal.h>
#include <sys/time.h>
#include <time.h>

static uint64_t now_ns()
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + ts.tv_nsec;
}

static void nebula_handler(int sig)
{
    if (!nebula_ring) return;

    zend_execute_data *ex = EG(current_execute_data);
    if (!ex) return;

    nebula_event_t ev;
    ev.ts = now_ns();
    ev.stack_hash = nebula_stack_hash(ex);

    nebula_ring_push(ev);
}

void nebula_sampler_start()
{
    nebula_ring_init();

    struct itimerval t;
    t.it_interval.tv_sec = 0;
    t.it_interval.tv_usec = 1000; // 1ms
    t.it_value = t.it_interval;

    signal(SIGPROF, nebula_handler);
    setitimer(ITIMER_PROF, &t, NULL);
}

void nebula_sampler_stop()
{
    struct itimerval t = {0};
    setitimer(ITIMER_PROF, &t, NULL);
}
