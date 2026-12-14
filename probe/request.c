#ifdef HAVE_CONFIG_H
#include "config.h"
#endif

#include "request.h"
#include "trigger.h"
#include "php_nebula.h"
#include "sampler.h"
#include "SAPI.h"

#include <stdlib.h>
#include <string.h>
#include <unistd.h>

/* Per PHP thread, like the request itself (see sampler.c). */
ZEND_TLS uint64_t random_state;

/* xorshift64*: enough to draw requests for nebula.sample_rate, and independent of the PHP random API. */
uint64_t nebula_random_bits(void)
{
    if (random_state == 0) {
        random_state = nebula_mono_ns() ^ nebula_wall_ns() ^ ((uint64_t)gettid() << 32) ^ 0x9E3779B97F4A7C15ULL;
    }
    random_state ^= random_state >> 12;
    random_state ^= random_state << 25;
    random_state ^= random_state >> 27;
    return random_state * 0x2545F4914F6CDD1DULL;
}

static double next_random(void)
{
    return (double)(nebula_random_bits() >> 11) / 9007199254740992.0;
}

bool nebula_is_frankenphp(void)
{
    return strcmp(sapi_module.name, "frankenphp") == 0;
}

/*
 * FrankenPHP's getenv reads the process environment only, and in worker mode $_SERVER is filled after the
 * request has started: frankenphp_request_headers() gives the headers of the request being served.
 */
static char *frankenphp_header(const char *header_name)
{
    static const char function_name[] = "frankenphp_request_headers";
    if (!SG(request_info).request_method
        || !zend_hash_str_exists(CG(function_table), function_name, sizeof(function_name) - 1)) {
        return NULL;
    }
    zval function, headers;
    ZVAL_STRINGL(&function, function_name, sizeof(function_name) - 1);
    ZVAL_UNDEF(&headers);
    char *found = NULL;
    if (call_user_function(NULL, NULL, &function, &headers, 0, NULL) == SUCCESS && Z_TYPE(headers) == IS_ARRAY) {
        const zend_string *key;
        zval *value;
        ZEND_HASH_FOREACH_STR_KEY_VAL(Z_ARRVAL(headers), key, value) {
            if (key && Z_TYPE_P(value) == IS_STRING && ZSTR_LEN(key) == strlen(header_name)
                && zend_binary_strcasecmp(ZSTR_VAL(key), ZSTR_LEN(key), header_name, ZSTR_LEN(key)) == 0) {
                found = estrndup(Z_STRVAL_P(value), Z_STRLEN_P(value));
                break;
            }
        } ZEND_HASH_FOREACH_END();
    }
    zval_ptr_dtor(&headers);
    zval_ptr_dtor(&function);
    return found;
}

/* A header of the request (header_name "X-Nebula-Profile", cgi_name "HTTP_X_NEBULA_PROFILE"), or NULL; efree it. */
static char *request_header(const char *header_name, const char *cgi_name)
{
    size_t name_len = strlen(cgi_name);
    if (nebula_is_frankenphp()) {
        return frankenphp_header(header_name);
    }
    /* PHP-FPM and Apache answer from their request environment, without building $_SERVER. */
    if (sapi_module.getenv) {
        return sapi_getenv((char *)cgi_name, name_len);
    }
    /* Other SAPIs (the built-in web server) only expose headers through $_SERVER. */
    if (!SG(request_info).request_method || !zend_is_auto_global_str(ZEND_STRL("_SERVER"))) {
        return NULL;
    }
    zval *server = zend_hash_str_find(&EG(symbol_table), ZEND_STRL("_SERVER"));
    if (!server || Z_TYPE_P(server) != IS_ARRAY) {
        return NULL;
    }
    zval *value = zend_hash_str_find(Z_ARRVAL_P(server), cgi_name, name_len);
    if (!value || Z_TYPE_P(value) != IS_STRING) {
        return NULL;
    }
    return estrndup(Z_STRVAL_P(value), Z_STRLEN_P(value));
}

/*
 * The nebula_profile cookie, set by the bookmarklet of the agent's interface: a browser can then ask for profiles
 * without an extension to add headers. Returns its value (efree it) or NULL.
 */
static char *trigger_cookie(void)
{
    char *cookies = SG(request_info).cookie_data ? estrdup(SG(request_info).cookie_data) : NULL;
    if (!cookies) {
        cookies = request_header("Cookie", "HTTP_COOKIE");
    }
    if (!cookies) {
        return NULL;
    }
    size_t len;
    const char *value = nebula_cookie_value(cookies, "nebula_profile", &len);
    char *found = NULL;
    if (value) {
        found = estrndup(value, len);
        found[nebula_percent_decode(found, len)] = '\0';
    }
    efree(cookies);
    return found;
}

static bool trigger_matches(char *value)
{
    if (!value) {
        return false;
    }
    bool wanted = nebula_trigger_wanted(value, NEBULA_G(trigger_key));
    efree(value);
    return wanted;
}

bool nebula_request_wants_profile(void)
{
    if (!NEBULA_G(enabled)) {
        return false;
    }
    if (nebula_flag_set(getenv("NEBULA_PROFILE"))) {
        return true;
    }

    if (trigger_matches(request_header("X-Nebula-Profile", "HTTP_X_NEBULA_PROFILE"))) {
        return true;
    }
    if (SG(request_info).request_method && trigger_matches(trigger_cookie())) {
        return true;
    }
    return NEBULA_G(sample_rate) > 0 && next_random() < NEBULA_G(sample_rate);
}

char *nebula_request_parent(void)
{
    char *value = request_header("X-Nebula-Parent", "HTTP_X_NEBULA_PARENT");
    if (value && !nebula_parent_id_valid(value)) {
        efree(value);
        return NULL;
    }
    return value;
}

char *nebula_request_label(void)
{
    /* Behind a front controller, PHP-FPM's request_uri is the script name; REQUEST_URI is the real one. */
    if (sapi_module.getenv) {
        char *uri = sapi_getenv("REQUEST_URI", sizeof("REQUEST_URI") - 1);
        if (uri) {
            return uri;
        }
    }
    if (SG(request_info).request_uri) {
        return estrdup(SG(request_info).request_uri);
    }
    if (SG(request_info).path_translated) {
        return estrdup(SG(request_info).path_translated);
    }
    return estrdup("");
}

char *nebula_request_site(void)
{
    const char *configured = NEBULA_G(site);
    if (configured && configured[0]) {
        return estrdup(configured);
    }
    return request_header("Host", "HTTP_HOST");
}

char *nebula_request_env(const char *name)
{
    char *value = sapi_module.getenv ? sapi_getenv((char *)name, strlen(name)) : NULL;
    if (!value && getenv(name)) {
        value = estrdup(getenv(name));
    }
    return value;
}
