/*
 * Nebula PHP Profiler: the probe.
 *
 * A request is profiled when it carries the X-Nebula-Profile header (equal to nebula.trigger_key when one
 * is set), when NEBULA_PROFILE is set in the environment, or when it is drawn by nebula.sample_rate.
 * Profiled requests stream their samples to the agent over a Unix datagram socket; the others cost nothing.
 */
#ifdef HAVE_CONFIG_H
#include "config.h"
#endif

#include "php.h"
#include "php_ini.h"
#include "SAPI.h"
#include "ext/standard/info.h"
#include "php_nebula.h"
#include "zend_extensions.h"
#include <inttypes.h>
#include "protocol.h"
#include "sampler.h"
#include "callstats.h"
#include "stack.h"
#include "io.h"

#include <stdlib.h>
#include <string.h>
#include <unistd.h>

ZEND_DECLARE_MODULE_GLOBALS(nebula)

static ZEND_INI_MH(OnUpdateSampleRate)
{
    double rate = zend_strtod(ZSTR_VAL(new_value), NULL);
    if (rate < 0 || rate > 1) {
        return FAILURE;
    }
    NEBULA_G(sample_rate) = rate;
    return SUCCESS;
}

PHP_INI_BEGIN()
    STD_PHP_INI_BOOLEAN("nebula.enabled", "1", PHP_INI_SYSTEM, OnUpdateBool,
        enabled, zend_nebula_globals, nebula_globals)
    STD_PHP_INI_ENTRY("nebula.sample_interval_us", "1000", PHP_INI_SYSTEM, OnUpdateLong,
        sample_interval_us, zend_nebula_globals, nebula_globals)
    STD_PHP_INI_ENTRY("nebula.socket_path", "/run/nebula/nebula.sock", PHP_INI_SYSTEM, OnUpdateString,
        socket_path, zend_nebula_globals, nebula_globals)
    STD_PHP_INI_ENTRY("nebula.trigger_key", "", PHP_INI_SYSTEM, OnUpdateString,
        trigger_key, zend_nebula_globals, nebula_globals)
    PHP_INI_ENTRY("nebula.sample_rate", "0", PHP_INI_SYSTEM, OnUpdateSampleRate)
    STD_PHP_INI_BOOLEAN("nebula.call_stats", "0", PHP_INI_SYSTEM, OnUpdateBool,
        call_stats, zend_nebula_globals, nebula_globals)
    STD_PHP_INI_BOOLEAN("nebula.io_events", "1", PHP_INI_SYSTEM, OnUpdateBool,
        io_events, zend_nebula_globals, nebula_globals)
PHP_INI_END()

/* Per PHP thread, like the request itself (see sampler.c). */
ZEND_TLS uint32_t request_counter;
ZEND_TLS uint64_t random_state;
ZEND_TLS uint8_t  dgram[NEBULA_DGRAM_MAX];

/* Identifies the PHP thread: the process id without ZTS, where the main thread's id is the pid. */
static uint32_t thread_id(void)
{
    return (uint32_t)gettid();
}

static PHP_GINIT_FUNCTION(nebula)
{
#if defined(COMPILE_DL_NEBULA) && defined(ZTS)
    ZEND_TSRMLS_CACHE_UPDATE();
#endif
    memset(nebula_globals, 0, sizeof(*nebula_globals));
}

/* xorshift64*: enough to draw requests for nebula.sample_rate, and independent of the PHP random API. */
static uint64_t next_random_bits(void)
{
    if (random_state == 0) {
        random_state = nebula_mono_ns() ^ nebula_wall_ns() ^ ((uint64_t)thread_id() << 32) ^ 0x9E3779B97F4A7C15ULL;
    }
    random_state ^= random_state >> 12;
    random_state ^= random_state << 25;
    random_state ^= random_state >> 27;
    return random_state * 0x2545F4914F6CDD1DULL;
}

static double next_random(void)
{
    return (double)(next_random_bits() >> 11) / 9007199254740992.0;
}

static bool flag_set(const char *value)
{
    return value && value[0] && strcmp(value, "0") != 0;
}

static bool is_frankenphp(void)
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
        zend_string *key;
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
    if (is_frankenphp()) {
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
    char *found = NULL;
    static const char name[] = "nebula_profile=";
    for (char *p = cookies; *p && !found; ) {
        while (*p == ' ' || *p == ';') {
            p++;
        }
        char *end = strchr(p, ';');
        size_t len = end ? (size_t)(end - p) : strlen(p);
        if (len >= sizeof(name) - 1 && strncmp(p, name, sizeof(name) - 1) == 0) {
            found = estrndup(p + sizeof(name) - 1, len - (sizeof(name) - 1));
        }
        p += len;
    }
    efree(cookies);
    return found;
}

static bool trigger_matches(char *value)
{
    if (!value) {
        return false;
    }
    const char *key = NEBULA_G(trigger_key);
    bool wanted = (key && key[0]) ? strcmp(value, key) == 0 : flag_set(value);
    efree(value);
    return wanted;
}

static bool request_wants_profile(void)
{
    if (!NEBULA_G(enabled)) {
        return false;
    }
    if (flag_set(getenv("NEBULA_PROFILE"))) {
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

/* The URI the client asked for (efree it), or the script path in the CLI. */
static char *request_label(void)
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

/* label: the name given to nebula_start(), or NULL for the request itself. */
static void send_request_begin(const char *unit_label)
{
    const char *method = "";
    char *label;
    if (unit_label) {
        label = estrdup(unit_label);
    } else {
        method = SG(request_info).request_method ? SG(request_info).request_method : "";
        label = request_label();
    }

    nebula_writer w;
    nebula_writer_init(&w, dgram, sizeof(dgram), NEBULA_MSG_REQUEST_BEGIN);
    nebula_put_u64(&w, nebula_request.id);
    nebula_put_u32(&w, thread_id());
    nebula_put_u64(&w, nebula_request.interval_ns);
    nebula_put_u64(&w, nebula_wall_ns());
    nebula_put_str(&w, sapi_module.name, strlen(sapi_module.name));
    nebula_put_str(&w, method, strlen(method));
    nebula_put_str(&w, label, strlen(label));
    efree(label);
    nebula_transport_send_control(&w);
}

static void put_fact(nebula_writer *w, const char *key, const char *value)
{
    if (value) {
        nebula_put_str(w, key, strlen(key));
        nebula_put_str(w, value, strlen(value));
    }
}

static const char *ini_value(const char *name)
{
    return zend_ini_string_ex((char *)name, strlen(name), 0, NULL);
}

/* An environment variable of the request (FPM passes them as FastCGI parameters), else of the process; efree it. */
static char *request_env(const char *name)
{
    char *value = sapi_module.getenv ? sapi_getenv((char *)name, strlen(name)) : NULL;
    if (!value && getenv(name)) {
        value = estrdup(getenv(name));
    }
    return value;
}

/*
 * The settings the agent's recommendations look at: whether OPcache runs and checks files for changes, Xdebug,
 * the application environment. Sent once per profiled unit.
 */
static void send_facts(void)
{
    nebula_writer w;
    nebula_writer_init(&w, dgram, sizeof(dgram), NEBULA_MSG_FACTS);
    nebula_put_u64(&w, nebula_request.id);
    put_fact(&w, "php.version", PHP_VERSION);
    bool cli = strcmp(sapi_module.name, "cli") == 0 || strcmp(sapi_module.name, "phpdbg") == 0;
    if (!zend_get_extension("Zend OPcache")) {
        put_fact(&w, "opcache", "missing");
    } else {
        const char *enable = ini_value(cli ? "opcache.enable_cli" : "opcache.enable");
        put_fact(&w, "opcache", enable && (strcmp(enable, "1") == 0 || strcasecmp(enable, "on") == 0) ? "on" : "off");
        put_fact(&w, "opcache.validate_timestamps", ini_value("opcache.validate_timestamps"));
        put_fact(&w, "opcache.revalidate_freq", ini_value("opcache.revalidate_freq"));
        put_fact(&w, "opcache.jit", ini_value("opcache.jit"));
        put_fact(&w, "opcache.jit_buffer_size", ini_value("opcache.jit_buffer_size"));
    }
    if (zend_get_extension("Xdebug") || zend_hash_str_exists(&module_registry, "xdebug", sizeof("xdebug") - 1)) {
        const char *mode = ini_value("xdebug.mode");
        put_fact(&w, "xdebug.mode", mode && mode[0] ? mode : "develop");
    }
    static const char *env_names[] = {"APP_ENV", "APP_DEBUG"};
    for (size_t i = 0; i < sizeof(env_names) / sizeof(env_names[0]); i++) {
        char *value = request_env(env_names[i]);
        if (value) {
            put_fact(&w, env_names[i], value);
            efree(value);
        }
    }
    nebula_transport_send_control(&w);
}

static void send_request_end(void)
{
    nebula_writer w;
    nebula_writer_init(&w, dgram, sizeof(dgram), NEBULA_MSG_REQUEST_END);
    nebula_put_u64(&w, nebula_request.id);
    nebula_put_u64(&w, nebula_mono_ns() - nebula_request.start_mono_ns);
    nebula_put_u64(&w, nebula_cpu_ns() - nebula_request.start_cpu_ns);
    nebula_put_u64(&w, (uint64_t)zend_memory_peak_usage(0));
    nebula_put_u32(&w, nebula_request.samples);
    nebula_put_u32(&w, nebula_request.dropped);
    nebula_put_u16(&w, (uint16_t)SG(sapi_headers).http_response_code);
    nebula_transport_send_control(&w);
}

/*
 * FrankenPHP's worker mode serves request after request in one run of the worker script, without RINIT and
 * RSHUTDOWN in between; around each request it calls the SAPI activate and deactivate hooks, which it names
 * as the place for extensions to hook (see MODULES_TO_RELOAD in frankenphp.c). In classic mode the same hooks
 * frame RINIT and RSHUTDOWN, and the unit begun here is simply carried on.
 */
static void unit_begin(const char *unit_label);
static void unit_end(void);

static int (*frankenphp_activate_next)(void);
static int (*frankenphp_deactivate_next)(void);

static int frankenphp_activate(void)
{
    int result = frankenphp_activate_next ? frankenphp_activate_next() : SUCCESS;
    if (NEBULA_G(enabled)) {
        unit_end(); /* the worker script's own start, when it was profiled */
        if (request_wants_profile()) {
            unit_begin(NULL);
        }
    }
    return result;
}

static int frankenphp_deactivate(void)
{
    unit_end();
    return frankenphp_deactivate_next ? frankenphp_deactivate_next() : SUCCESS;
}

/*
 * A command-line PHP profiles only when NEBULA_PROFILE is set or nebula.sample_rate draws it: it has no request
 * headers nor cookies. Without either at startup, a script (composer, a console command) never profiles, and
 * call_stats does not register its observer, which slows every function call. (A script that sets
 * NEBULA_PROFILE itself before nebula_start() gets profiles without call counts.)
 */
static bool profiles_possible(void)
{
    bool cli = strcmp(sapi_module.name, "cli") == 0 || strcmp(sapi_module.name, "phpdbg") == 0;
    return !cli || flag_set(getenv("NEBULA_PROFILE")) || NEBULA_G(sample_rate) > 0;
}

static PHP_MINIT_FUNCTION(nebula)
{
    REGISTER_INI_ENTRIES();
    nebula_sampler_minit();
    if (is_frankenphp()) {
        frankenphp_activate_next = sapi_module.activate;
        frankenphp_deactivate_next = sapi_module.deactivate;
        sapi_module.activate = frankenphp_activate;
        sapi_module.deactivate = frankenphp_deactivate;
    }
    if (NEBULA_G(enabled) && NEBULA_G(call_stats) && profiles_possible()) {
        nebula_callstats_minit();
    }
    if (NEBULA_G(enabled) && NEBULA_G(io_events)) {
        nebula_io_minit();
    }
    return SUCCESS;
}

static PHP_MSHUTDOWN_FUNCTION(nebula)
{
    if (is_frankenphp()) {
        sapi_module.activate = frankenphp_activate_next;
        sapi_module.deactivate = frankenphp_deactivate_next;
    }
    if (NEBULA_G(enabled) && NEBULA_G(io_events)) {
        nebula_io_mshutdown();
    }
    nebula_sampler_mshutdown();
    nebula_transport_close();
    UNREGISTER_INI_ENTRIES();
    return SUCCESS;
}

/*
 * A profiled web request answers with its id: nebula curl finds its profile with it, and so can a debug toolbar
 * (or call nebula_request_id()).
 */
static void expose_request_id(void)
{
    if (!SG(request_info).request_method || SG(headers_sent)) {
        return;
    }
    char line[64];
    int len = snprintf(line, sizeof(line), "X-Nebula-Request: %" PRIu64, nebula_request.id);
    sapi_header_line header = {0};
    header.line = line;
    header.line_len = (size_t)len;
    sapi_header_op(SAPI_HEADER_REPLACE, &header);
}

/* A profiled unit is a request, or a job of a long-running script delimited by nebula_start(). */
static void unit_begin(const char *unit_label)
{
    const char *env_socket = getenv("NEBULA_SOCKET");
    nebula_transport_open(flag_set(env_socket) ? env_socket : NEBULA_G(socket_path));

    zend_long interval_us = NEBULA_G(sample_interval_us);
    if (interval_us < 100) {
        interval_us = 100;
    }
    /* Request ids are unique across the workers of a pool and the threads of a process: thread id in the high half. */
    /*
     * The counter starts at a random value: a restarted PHP reuses thread ids (all the more in a container), and
     * the agent may still hold, or have saved on disk, the requests of the previous process.
     */
    if (request_counter == 0) {
        request_counter = (uint32_t)next_random_bits();
    }
    if (++request_counter == 0) {
        request_counter = 1;
    }
    nebula_request.id = ((uint64_t)thread_id() << 32) | request_counter;
    nebula_request.interval_ns = (uint64_t)interval_us * 1000;
    nebula_request.samples = 0;
    nebula_request.dropped = 0;
    nebula_request.start_mono_ns = nebula_mono_ns();
    nebula_request.start_cpu_ns = nebula_cpu_ns();
    nebula_request.active = true;

    send_request_begin(unit_label);
    send_facts();
    if (!unit_label) {
        expose_request_id();
    }
    if (NEBULA_G(call_stats)) {
        nebula_callstats_request_start();
    }
    if (NEBULA_G(io_events)) {
        nebula_io_request_start();
    }
    nebula_sampler_start(nebula_request.interval_ns);
}

static void unit_end(void)
{
    if (!nebula_request.active) {
        return;
    }
    nebula_sampler_stop();
    nebula_samples_flush(true);
    nebula_request.active = false;
    if (NEBULA_G(call_stats)) {
        nebula_callstats_request_end(nebula_request.id);
    }
    if (NEBULA_G(io_events)) {
        nebula_io_request_end(nebula_request.id);
    }
    send_request_end();
}

static PHP_RINIT_FUNCTION(nebula)
{
#if defined(COMPILE_DL_NEBULA) && defined(ZTS)
    ZEND_TSRMLS_CACHE_UPDATE();
#endif
    /* Already active when FrankenPHP's activate hook, called just before, began it. */
    if (!nebula_request.active && request_wants_profile()) {
        unit_begin(NULL);
    }
    return SUCCESS;
}

static PHP_RSHUTDOWN_FUNCTION(nebula)
{
    unit_end();
    return SUCCESS;
}

/*
 * nebula_start(string $label): bool
 * Ends the profile in progress, if any, and starts one named $label when this unit of work is to be
 * profiled: same decision as for a request (NEBULA_PROFILE, trigger header, nebula.sample_rate).
 * Meant for workers and other long-running scripts, which would otherwise make a single profile.
 */
PHP_FUNCTION(nebula_start)
{
    zend_string *label;
    ZEND_PARSE_PARAMETERS_START(1, 1)
        Z_PARAM_STR(label)
    ZEND_PARSE_PARAMETERS_END();

    unit_end();
    if (!request_wants_profile()) {
        RETURN_FALSE;
    }
    unit_begin(ZSTR_VAL(label));
    RETURN_TRUE;
}

/* nebula_stop(): void, ends the profile in progress, if any. */
PHP_FUNCTION(nebula_request_id)
{
    ZEND_PARSE_PARAMETERS_NONE();
    if (!nebula_request.active) {
        RETURN_NULL();
    }
    char id[24];
    int len = snprintf(id, sizeof(id), "%" PRIu64, nebula_request.id);
    RETURN_STRINGL(id, len);
}

PHP_FUNCTION(nebula_stop)
{
    ZEND_PARSE_PARAMETERS_NONE();
    unit_end();
}

ZEND_BEGIN_ARG_WITH_RETURN_TYPE_INFO_EX(arginfo_nebula_start, 0, 1, _IS_BOOL, 0)
    ZEND_ARG_TYPE_INFO(0, label, IS_STRING, 0)
ZEND_END_ARG_INFO()

ZEND_BEGIN_ARG_WITH_RETURN_TYPE_INFO_EX(arginfo_nebula_request_id, 0, 0, IS_STRING, 1)
ZEND_END_ARG_INFO()

ZEND_BEGIN_ARG_WITH_RETURN_TYPE_INFO_EX(arginfo_nebula_stop, 0, 0, IS_VOID, 0)
ZEND_END_ARG_INFO()

static const zend_function_entry nebula_functions[] = {
    PHP_FE(nebula_start, arginfo_nebula_start)
    PHP_FE(nebula_stop, arginfo_nebula_stop)
    PHP_FE(nebula_request_id, arginfo_nebula_request_id)
    PHP_FE_END
};

static PHP_MINFO_FUNCTION(nebula)
{
    php_info_print_table_start();
    php_info_print_table_row(2, "Nebula PHP Profiler", "enabled");
    php_info_print_table_row(2, "Version", PHP_NEBULA_VERSION);
    php_info_print_table_end();
    DISPLAY_INI_ENTRIES();
}

zend_module_entry nebula_module_entry = {
    STANDARD_MODULE_HEADER,
    "nebula",
    nebula_functions,
    PHP_MINIT(nebula),
    PHP_MSHUTDOWN(nebula),
    PHP_RINIT(nebula),
    PHP_RSHUTDOWN(nebula),
    PHP_MINFO(nebula),
    PHP_NEBULA_VERSION,
    PHP_MODULE_GLOBALS(nebula),
    PHP_GINIT(nebula),
    NULL,
    NULL,
    STANDARD_MODULE_PROPERTIES_EX
};

#ifdef COMPILE_DL_NEBULA
# ifdef ZTS
ZEND_TSRMLS_CACHE_DEFINE()
# endif
ZEND_GET_MODULE(nebula)
#endif
