#include "trigger.h"

#include <string.h>

bool nebula_flag_set(const char *value)
{
    return value && value[0] && strcmp(value, "0") != 0;
}

/*
 * Compares in a time that depends on the lengths only: the trigger key keeps strangers from profiling a
 * production site, and the time a comparison takes must not tell them how much of it they guessed.
 */
static bool same_secret(const char *given, const char *secret)
{
    size_t given_len = strlen(given), secret_len = strlen(secret);
    unsigned char diff = given_len != secret_len;
    for (size_t i = 0; i < given_len; i++) {
        diff |= (unsigned char)given[i] ^ (unsigned char)secret[i % secret_len];
    }
    return diff == 0;
}

bool nebula_trigger_wanted(const char *value, const char *key)
{
    if (!value) {
        return false;
    }
    return key && key[0] ? same_secret(value, key) : nebula_flag_set(value);
}

const char *nebula_cookie_value(const char *cookies, const char *name, size_t *len)
{
    size_t name_len = strlen(name);
    for (const char *p = cookies; p && *p; ) {
        while (*p == ' ' || *p == ';') {
            p++;
        }
        const char *end = strchr(p, ';');
        size_t pair_len = end ? (size_t)(end - p) : strlen(p);
        if (pair_len > name_len && strncmp(p, name, name_len) == 0 && p[name_len] == '=') {
            *len = pair_len - name_len - 1;
            return p + name_len + 1;
        }
        p += pair_len;
    }
    return NULL;
}
