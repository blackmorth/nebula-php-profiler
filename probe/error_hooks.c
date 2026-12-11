/* PHP's errors and exceptions in a profiled unit, see error_hooks.h. */
#include "php.h"
#include "zend_exceptions.h"
#include "zend_observer.h"

#include "error_hooks.h"
#include "errors.h"
#include "io.h"
#include "protocol.h"
#include "sampler.h"

#include <stdio.h>

/* Thread-local and not emalloc'ed, so that a profiled request's memory and its memory_limit are left as they are. */
ZEND_TLS nebula_error_site sites[NEBULA_MAX_ERROR_SITES];
ZEND_TLS nebula_errors     errors;
ZEND_TLS bool              recording;

static void (*next_throw_hook)(zend_object *ex);

static void record(uint8_t kind, uint16_t type, const char *file, size_t file_len, uint32_t line,
                   const char *message, size_t message_len)
{
    uint64_t offset = nebula_mono_ns() - nebula_request.start_mono_ns;
    nebula_error_site *site = nebula_errors_add(&errors, kind, type, file, file_len, line, message, message_len, offset);
    if (site) {
        site->frame_count = nebula_io_capture_frames(EG(current_execute_data), site->frames);
    }
}

/* The signature of PHP's error observer. */
// cppcheck-suppress constParameterCallback
static void on_error(int type, zend_string *file, uint32_t line, zend_string *message)
{
    if (!recording) {
        return;
    }
    record(NEBULA_ERROR_PHP, (uint16_t)(type & E_ALL), file ? ZSTR_VAL(file) : "", file ? ZSTR_LEN(file) : 0, line,
           ZSTR_VAL(message), ZSTR_LEN(message));
}

/*
 * A property of Exception or Error read from its slot: through the object handlers, an exception class with
 * __get could run PHP code inside the throw.
 */
static zval *exception_property(zend_object *ex, zend_string *name)
{
    zend_property_info *info = zend_hash_find_ptr(&zend_get_exception_base(ex)->properties_info, name);
    if (!info || (info->flags & ZEND_ACC_STATIC)) {
        return NULL;
    }
    zval *value = OBJ_PROP(ex, info->offset);
    ZVAL_DEREF(value);
    return value;
}

static void on_throw(zend_object *ex)
{
    if (recording) {
        zval *message = exception_property(ex, ZSTR_KNOWN(ZEND_STR_MESSAGE));
        zval *file = exception_property(ex, ZSTR_KNOWN(ZEND_STR_FILE));
        zval *line = exception_property(ex, ZSTR_KNOWN(ZEND_STR_LINE));
        bool has_message = message && Z_TYPE_P(message) == IS_STRING && Z_STRLEN_P(message) > 0;
        char label[NEBULA_MAX_ERROR_MESSAGE];
        int len = snprintf(label, sizeof(label), "%s%s%.*s", ZSTR_VAL(ex->ce->name), has_message ? ": " : "",
                           has_message ? (int)MIN(Z_STRLEN_P(message), sizeof(label)) : 0,
                           has_message ? Z_STRVAL_P(message) : "");
        bool has_file = file && Z_TYPE_P(file) == IS_STRING;
        record(NEBULA_ERROR_EXCEPTION, 0, has_file ? Z_STRVAL_P(file) : "", has_file ? Z_STRLEN_P(file) : 0,
               line && Z_TYPE_P(line) == IS_LONG ? (uint32_t)Z_LVAL_P(line) : 0, label,
               len < 0 ? 0 : MIN((size_t)len, sizeof(label) - 1));
    }
    if (next_throw_hook) {
        next_throw_hook(ex);
    }
}

void nebula_error_hooks_minit(void)
{
    zend_observer_error_register(on_error);
    next_throw_hook = zend_throw_exception_hook;
    zend_throw_exception_hook = on_throw;
}

void nebula_error_hooks_mshutdown(void)
{
    if (zend_throw_exception_hook == on_throw) {
        zend_throw_exception_hook = next_throw_hook;
    }
}

void nebula_error_hooks_request_start(void)
{
    nebula_errors_reset(&errors, sites, NEBULA_MAX_ERROR_SITES);
    recording = true;
}

ZEND_TLS uint8_t errors_buf[NEBULA_DGRAM_MAX];

void nebula_error_hooks_request_end(void)
{
    if (!recording) {
        return;
    }
    recording = false;
    if (errors.count == 0 && errors.left_out == 0) {
        return;
    }
    nebula_writer w;
    uint32_t next = 0;
    bool done = false;
    while (!done) {
        nebula_writer_init(&w, errors_buf, sizeof(errors_buf), NEBULA_MSG_ERRORS);
        nebula_put_u64(&w, nebula_request.id);
        size_t empty = w.len;
        done = nebula_errors_write(&errors, &w, &next);
        if (w.len == empty) {
            break; /* cannot happen, a site is far smaller than a datagram: never loop on one */
        }
        nebula_transport_send_control(&w);
    }
}
