#ifndef NEBULA_REQUEST_H
#define NEBULA_REQUEST_H

#include "php.h"

/*
 * What the probe reads of the request being served, whatever the SAPI: whether it asks to be profiled (the
 * X-Nebula-Profile header or the nebula_profile cookie, matched against nebula.trigger_key; NEBULA_PROFILE;
 * the nebula.sample_rate draw), its URI, its environment. Strings returned are emalloc'ed: efree them.
 */
bool nebula_request_wants_profile(void);
/* The URI the client asked for, or the script path in the CLI. */
char *nebula_request_label(void);
/* An environment variable of the request (FPM passes them as FastCGI parameters), else of the process, or NULL. */
char *nebula_request_env(const char *name);

/* A flag is set when present, not empty and not "0". */
bool nebula_flag_set(const char *value);
bool nebula_is_frankenphp(void);
/* Random bits from a per-thread generator, independent of PHP's random API. */
uint64_t nebula_random_bits(void);

#endif
