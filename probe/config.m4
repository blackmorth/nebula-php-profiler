PHP_ARG_ENABLE([nebula],
  [whether to enable the Nebula PHP Profiler],
  [AS_HELP_STRING([--enable-nebula], [Enable the Nebula PHP Profiler probe])],
  [no])

if test "$PHP_NEBULA" != "no"; then
  if test "$PHP_THREAD_SAFETY" = "yes"; then
    AC_MSG_ERROR([Nebula supports non-thread-safe PHP only (PHP-FPM, CLI, Apache prefork)])
  fi
  AC_SEARCH_LIBS([pthread_create], [pthread])
  PHP_NEW_EXTENSION(nebula,
    nebula.c protocol.c sampler.c stack.c callstats.c,
    $ext_shared,, -Wall -Wextra -Wno-unused-parameter)
fi
