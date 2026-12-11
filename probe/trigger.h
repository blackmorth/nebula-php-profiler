#ifndef NEBULA_TRIGGER_H
#define NEBULA_TRIGGER_H

#include <stdbool.h>
#include <stddef.h>

/*
 * Whether a request asks to be profiled, from the values it carries: plain C, without PHP, so that it is tested
 * on its own (tests/probe-unit/trigger_test.c). request.c finds the values, whatever the SAPI.
 */

/* A flag is set when present, not empty and not "0". */
bool nebula_flag_set(const char *value);

/*
 * Whether the X-Nebula-Profile header or the nebula_profile cookie asks for a profile: when a trigger key is set,
 * the value must be that key; otherwise any set flag will do. value and key may be NULL.
 */
bool nebula_trigger_wanted(const char *value, const char *key);

/*
 * The value of the cookie `name` in a Cookie header ("a=1; nebula_profile=on"), or NULL; *len is its length. The
 * value points into cookies, unquoted and untrimmed, as the browser sent it.
 */
const char *nebula_cookie_value(const char *cookies, const char *name, size_t *len);

/*
 * Decodes the %XX escapes of a cookie value in place and returns its new length; '+' stays '+'. The bookmarklet
 * escapes the trigger key (encodeURIComponent), whose base64 characters (+ / =) would otherwise not match.
 */
size_t nebula_percent_decode(char *value, size_t len);

/*
 * Whether an X-Nebula-Parent header holds a profile id: 1 to 20 digits, as nebula_request_id() writes them. The
 * id names the profile of the request that made this one (nebula_propagation_headers()); anything else is dropped.
 */
bool nebula_parent_id_valid(const char *value);

#endif
