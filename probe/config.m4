PHP_ARG_ENABLE(nebula, whether to enable nebula,
[  --enable-nebula   Enable Nebula profiler])

if test "$PHP_NEBULA" != "no"; then
  PHP_NEW_EXTENSION(nebula,
    nebula.c sampler.c ringbuf.c stack.c observer.c callstats_shm.c,
    $ext_shared)
fi
