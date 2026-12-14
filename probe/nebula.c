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
#include "request.h"
#include "metrics.h"
#include "jit.h"
#include "error_hooks.h"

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
    STD_PHP_INI_ENTRY("nebula.site", "", PHP_INI_SYSTEM, OnUpdateString,
        site, zend_nebula_globals, nebula_globals)
    PHP_INI_ENTRY("nebula.sample_rate", "0", PHP_INI_SYSTEM, OnUpdateSampleRate)
    STD_PHP_INI_BOOLEAN("nebula.call_stats", "0", PHP_INI_SYSTEM, OnUpdateBool,
        call_stats, zend_nebula_globals, nebula_globals)
    STD_PHP_INI_BOOLEAN("nebula.io_events", "1", PHP_INI_SYSTEM, OnUpdateBool,
        io_events, zend_nebula_globals, nebula_globals)
PHP_INI_END()

/* Per PHP thread, like the request itself (see sampler.c). */
ZEND_TLS uint32_t request_counter;
ZEND_TLS uint8_t  dgram[NEBULA_DGRAM_MAX];
/* The counters of nebula_count() for the profiled unit of this thread. */
ZEND_TLS nebula_metrics metrics;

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

/* label: the name given to nebula_start(), or NULL for the request itself. */
static void send_request_begin(const char *unit_label)
{
    const char *method = "";
    char *label;
    if (unit_label) {
        label = estrdup(unit_label);
    } else {
        method = SG(request_info).request_method ? SG(request_info).request_method : "";
        label = nebula_request_label();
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

/*
 * The settings the agent's recommendations look at: whether OPcache runs and checks files for changes, Xdebug,
 * the application environment. Sent once per profiled unit.
 */
static bool opcache_on(void)
{
    if (!zend_get_extension("Zend OPcache")) {
        return false;
    }
    bool cli = strcmp(sapi_module.name, "cli") == 0 || strcmp(sapi_module.name, "phpdbg") == 0;
    const char *enable = ini_value(cli ? "opcache.enable_cli" : "opcache.enable");
    return enable && (strcmp(enable, "1") == 0 || strcasecmp(enable, "on") == 0);
}

/* Whether the samples may raise engine interrupts under the JIT in use: see jit.h. Read for every unit, since
 * ini_set() may change opcache.jit. */
static bool sampling_safe(void)
{
    return !opcache_on()
        || nebula_jit_mode_of(ini_value("opcache.jit"), ini_value("opcache.jit_buffer_size")) != NEBULA_JIT_UNSAFE;
}

static void send_facts(bool sampling, const char *parent)
{
    nebula_writer w;
    nebula_writer_init(&w, dgram, sizeof(dgram), NEBULA_MSG_FACTS);
    nebula_put_u64(&w, nebula_request.id);
    put_fact(&w, "php.version", PHP_VERSION);
    if (!sampling) {
        put_fact(&w, "samples", "off: opcache.jit");
    }
    if (parent) {
        put_fact(&w, "parent", parent);
    }
    char *site = nebula_request_site();
    if (site) {
        put_fact(&w, "site", site);
        efree(site);
    }
    if (!zend_get_extension("Zend OPcache")) {
        put_fact(&w, "opcache", "missing");
    } else {
        put_fact(&w, "opcache", opcache_on() ? "on" : "off");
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
        char *value = nebula_request_env(env_names[i]);
        if (value) {
            put_fact(&w, env_names[i], value);
            efree(value);
        }
    }
    nebula_transport_send_control(&w);
}

/* The counters of nebula_count(), when the application counted something. */
static void send_metrics(void)
{
    if (metrics.count == 0) {
        return;
    }
    nebula_writer w;
    nebula_writer_init(&w, dgram, sizeof(dgram), NEBULA_MSG_METRICS);
    nebula_put_u64(&w, nebula_request.id);
    nebula_metrics_write(&metrics, &w);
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
        if (nebula_request_wants_profile()) {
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
    return !cli || nebula_flag_set(getenv("NEBULA_PROFILE")) || NEBULA_G(sample_rate) > 0;
}

static PHP_MINIT_FUNCTION(nebula)
{
    REGISTER_INI_ENTRIES();
    nebula_sampler_minit();
    if (nebula_is_frankenphp()) {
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
        nebula_error_hooks_minit();
    }
    return SUCCESS;
}

static PHP_MSHUTDOWN_FUNCTION(nebula)
{
    if (nebula_is_frankenphp()) {
        sapi_module.activate = frankenphp_activate_next;
        sapi_module.deactivate = frankenphp_deactivate_next;
    }
    if (NEBULA_G(enabled) && NEBULA_G(io_events)) {
        nebula_error_hooks_mshutdown();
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
    nebula_transport_open(nebula_flag_set(env_socket) ? env_socket : NEBULA_G(socket_path));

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
        request_counter = (uint32_t)nebula_random_bits();
    }
    /* The counter wraps after 2^32 units of one thread; 0 is not an id. */
    // cppcheck-suppress knownConditionTrueFalse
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
    nebula_metrics_reset(&metrics);

    bool sampling = sampling_safe();
    send_request_begin(unit_label);
    /* Only a web request is called by another: a job of nebula_start() runs in the process it was given. */
    char *parent = unit_label ? NULL : nebula_request_parent();
    send_facts(sampling, parent);
    if (parent) {
        efree(parent);
    }
    if (!unit_label) {
        expose_request_id();
    }
    if (NEBULA_G(call_stats)) {
        nebula_callstats_request_start();
    }
    if (NEBULA_G(io_events)) {
        nebula_io_request_start();
        nebula_error_hooks_request_start();
    }
    nebula_sampler_start(nebula_request.interval_ns, sampling);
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
        nebula_error_hooks_request_end();
    }
    send_metrics();
    send_request_end();
}

static PHP_RINIT_FUNCTION(nebula)
{
#if defined(COMPILE_DL_NEBULA) && defined(ZTS)
    ZEND_TSRMLS_CACHE_UPDATE();
#endif
    /* Already active when FrankenPHP's activate hook, called just before, began it. */
    if (!nebula_request.active && nebula_request_wants_profile()) {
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
    if (!nebula_request_wants_profile()) {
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

/*
 * nebula_propagation_headers(): array, the headers that make the services this request calls profile their part
 * too, linked to this profile. Empty when nothing is profiled. The application adds them to its calls to its own
 * services only: they carry nebula.trigger_key.
 */
PHP_FUNCTION(nebula_propagation_headers)
{
    ZEND_PARSE_PARAMETERS_NONE();
    /* The variable cppcheck sees is inside Zend's array_init() macro. */
    // cppcheck-suppress constVariablePointer
    array_init(return_value);
    if (!nebula_request.active) {
        return;
    }
    const char *key = NEBULA_G(trigger_key);
    add_assoc_string(return_value, "X-Nebula-Profile", key && key[0] ? key : "1");
    char id[24];
    int len = snprintf(id, sizeof(id), "%" PRIu64, nebula_request.id);
    add_assoc_stringl(return_value, "X-Nebula-Parent", id, (size_t)len);
}

/*
 * nebula_count(string $name, int $by = 1): bool, adds to a counter of the application (emails sent, products
 * loaded) in the profile in progress; false when nothing is profiled, or past NEBULA_MAX_METRICS names. Cheap
 * enough to leave in production code: without a profile it returns at once.
 */
PHP_FUNCTION(nebula_count)
{
    zend_string *name;
    zend_long by = 1;
    ZEND_PARSE_PARAMETERS_START(1, 2)
        Z_PARAM_STR(name)
        Z_PARAM_OPTIONAL
        Z_PARAM_LONG(by)
    ZEND_PARSE_PARAMETERS_END();

    /* Checked whether or not a profile runs: a mistake must show in development, not only in the requests that
     * nebula.sample_rate happens to draw in production. */
    if (ZSTR_LEN(name) == 0 || ZSTR_LEN(name) > NEBULA_MAX_METRIC_NAME) {
        zend_argument_value_error(1, "must be between 1 and %d bytes long", NEBULA_MAX_METRIC_NAME);
        RETURN_THROWS();
    }
    if (by < 0) {
        zend_argument_value_error(2, "must be greater than or equal to 0");
        RETURN_THROWS();
    }
    if (!nebula_request.active) {
        RETURN_FALSE;
    }
    RETURN_BOOL(nebula_metrics_add(&metrics, ZSTR_VAL(name), ZSTR_LEN(name), (uint64_t)by) == NEBULA_METRIC_ADDED);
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

ZEND_BEGIN_ARG_WITH_RETURN_TYPE_INFO_EX(arginfo_nebula_propagation_headers, 0, 0, IS_ARRAY, 0)
ZEND_END_ARG_INFO()

ZEND_BEGIN_ARG_WITH_RETURN_TYPE_INFO_EX(arginfo_nebula_count, 0, 1, _IS_BOOL, 0)
    ZEND_ARG_TYPE_INFO(0, name, IS_STRING, 0)
    ZEND_ARG_TYPE_INFO_WITH_DEFAULT_VALUE(0, by, IS_LONG, 0, "1")
ZEND_END_ARG_INFO()

static const zend_function_entry nebula_functions[] = {
    PHP_FE(nebula_start, arginfo_nebula_start)
    PHP_FE(nebula_stop, arginfo_nebula_stop)
    PHP_FE(nebula_request_id, arginfo_nebula_request_id)
    PHP_FE(nebula_count, arginfo_nebula_count)
    PHP_FE(nebula_propagation_headers, arginfo_nebula_propagation_headers)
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
