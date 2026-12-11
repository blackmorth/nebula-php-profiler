#include "trigger.h"

#include <string.h>

bool nebula_flag_set(const char *value)
{
    return value && value[0] && strcmp(value, "0") != 0;
}

bool nebula_parent_id_valid(const char *value)
{
    if (!value) {
        return false;
    }
    size_t len = 0;
    for (; value[len]; len++) {
        if (value[len] < '0' || value[len] > '9' || len == 20) {
            return false;
        }
    }
    return len > 0;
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

static int hex_digit(char c)
{
    if (c >= '0' && c <= '9') {
        return c - '0';
    }
    if (c >= 'a' && c <= 'f') {
        return c - 'a' + 10;
    }
    if (c >= 'A' && c <= 'F') {
        return c - 'A' + 10;
    }
    return -1;
}

size_t nebula_percent_decode(char *value, size_t len)
{
    size_t out = 0;
    for (size_t i = 0; i < len; i++) {
        int high = -1, low = -1;
        if (value[i] == '%' && i + 2 < len) {
            high = hex_digit(value[i + 1]);
            low = hex_digit(value[i + 2]);
        }
        if (high >= 0 && low >= 0) {
            value[out++] = (char)(high << 4 | low);
            i += 2;
        } else {
            value[out++] = value[i];
        }
    }
    return out;
}
