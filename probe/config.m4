PHP_ARG_ENABLE([nebula],
  [whether to enable the Nebula PHP Profiler],
  [AS_HELP_STRING([--enable-nebula], [Enable the Nebula PHP Profiler probe])],
  [no])

if test "$PHP_NEBULA" != "no"; then
  AC_SEARCH_LIBS([pthread_create], [pthread])
  PHP_NEW_EXTENSION(nebula,
    nebula.c protocol.c sampler.c stack.c callstats.c io.c watches.c request.c trigger.c metrics.c jit.c errors.c error_hooks.c,
    $ext_shared,, -Wall -Wextra -Wno-unused-parameter)
fi
