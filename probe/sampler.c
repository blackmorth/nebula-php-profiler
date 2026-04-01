#include "sampler.h"
#include <signal.h>
#include <sys/time.h>

static void nebula_handler(int sig)
{
    // TODO: capture stack
}

void nebula_sampler_start()
{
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
