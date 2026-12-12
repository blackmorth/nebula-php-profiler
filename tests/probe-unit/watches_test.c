/*
 * Unit tests of probe/watches.c: the table of watched functions is consistent, and a call finds its entry
 * through the index. Built against PHP's headers in a PHP container, without the PHP runtime: the engine
 * symbols watches.c refers to are stubs (engine_stubs.c), but for the one the lookup needs, defined below.
 * Usage: make probe-test
 */
#include "../../probe/watches.h"

#include <ctype.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>

/* PHP's headers point snprintf at the engine's; the C library's will do here. */
#undef snprintf

static int failures;

#define CHECK(cond, ...)                                                                           \
    do {                                                                                           \
        if (!(cond)) {                                                                             \
            fprintf(stderr, "%s:%d: %s: ", __FILE__, __LINE__, __func__);                          \
            fprintf(stderr, __VA_ARGS__);                                                          \
            fputc('\n', stderr);                                                                   \
            failures++;                                                                            \
        }                                                                                          \
    } while (0)

/* The engine's case-insensitive comparison, as nebula_watch_of() uses it. */
ZEND_API int ZEND_FASTCALL zend_binary_strcasecmp(const char *s1, size_t len1, const char *s2, size_t len2)
{
    size_t len = len1 < len2 ? len1 : len2;
    int c = strncasecmp(s1, s2, len);
    return c != 0 ? c : (int)(len1 - len2);
}

static zend_string *name(const char *text)
{
    size_t len = strlen(text);
    zend_string *s = calloc(1, _ZSTR_STRUCT_SIZE(len));
    ZSTR_LEN(s) = len;
    memcpy(ZSTR_VAL(s), text, len + 1);
    return s;
}

static bool lowercase(const char *s)
{
    for (; *s; s++) {
        if (isupper((unsigned char)*s)) {
            return false;
        }
    }
    return true;
}

static void test_table_is_consistent(void)
{
    for (size_t i = 0; i < NEBULA_WATCH_COUNT; i++) {
        const watch *w = &nebula_watches[i];
        CHECK(w->name && w->name[0] && lowercase(w->name), "entry %zu: name must be lowercase", i);
        CHECK(!w->scope || (w->scope[0] && lowercase(w->scope)), "%s: class must be lowercase", w->name);
        CHECK(w->display && w->display[0], "%s: no display name", w->name);
        CHECK(strcasecmp(strrchr(w->display, ':') ? strrchr(w->display, ':') + 1 : w->display, w->name) == 0,
              "%s: display name %s names another function", w->name, w->display);
        CHECK(w->kind >= IO_SQL && w->kind <= IO_SLEEP, "%s: unknown kind %d", w->name, w->kind);
        CHECK(w->label != LABEL_CURL_HANDLE || w->kind == IO_HTTP, "%s: a curl handle makes HTTP events", w->name);
        CHECK(w->role == ROLE_CALL || w->kind == IO_HTTP || (w->role == ROLE_PREPARE && w->kind == IO_SQL),
              "%s: only curl transfers span calls, and only SQL is prepared", w->name);
        CHECK(w->role != ROLE_PREPARE || w->label == LABEL_ARG, "%s: a prepare keeps the SQL of an argument", w->name);
        for (size_t j = 0; j < i; j++) {
            const watch *o = &nebula_watches[j];
            bool same_scope = (w->scope == NULL && o->scope == NULL) ||
                              (w->scope && o->scope && strcmp(w->scope, o->scope) == 0);
            CHECK(!(same_scope && strcmp(w->name, o->name) == 0), "%s%s%s is listed twice",
                  w->scope ? w->scope : "", w->scope ? "::" : "", w->name);
        }
    }
}

/*
 * Functions as the engine would register them. The index keys on the addresses of the name and class, so these
 * get names no watch has: only the index can find them, the fallback on names cannot.
 */
static void test_every_wrapped_function_finds_its_entry_through_the_index(void)
{
    static zend_internal_function functions[NEBULA_WATCH_COUNT];
    static zend_class_entry classes[NEBULA_WATCH_COUNT];
    for (size_t i = 0; i < NEBULA_WATCH_COUNT; i++) {
        char text[32];
        snprintf(text, sizeof(text), "indexed_%zu", i);
        functions[i].type = ZEND_INTERNAL_FUNCTION;
        functions[i].function_name = name(text);
        if (nebula_watches[i].scope) {
            classes[i].name = name("indexed_class");
            functions[i].scope = &classes[i];
        }
        nebula_watch_index_add(&functions[i], i);
    }
    for (size_t i = 0; i < NEBULA_WATCH_COUNT; i++) {
        const watch *found = nebula_watch_lookup((zend_function *)&functions[i]);
        CHECK(found == &nebula_watches[i], "%s: found %s", nebula_watches[i].display, found ? found->display : "nothing");
    }
}

/* A PHP subclass's copy of a method has another address: the lookup falls back on the names, in any case. */
static void test_an_unindexed_copy_is_found_by_name(void)
{
    zend_internal_function fn;
    memset(&fn, 0, sizeof(fn));
    fn.type = ZEND_INTERNAL_FUNCTION;
    zend_string *names[] = {name("Execute"), name("PDOStatement"), name("strlen"), name("exec")};
    fn.function_name = names[0];
    zend_class_entry ce;
    memset(&ce, 0, sizeof(ce));
    ce.name = names[1];
    fn.scope = &ce;
    const watch *found = nebula_watch_lookup((zend_function *)&fn);
    CHECK(found && strcmp(found->display, "PDOStatement::execute") == 0, "found %s", found ? found->display : "nothing");

    fn.function_name = names[2];
    fn.scope = NULL;
    CHECK(nebula_watch_lookup((zend_function *)&fn) == NULL, "strlen is not watched");
    fn.function_name = names[3];
    found = nebula_watch_lookup((zend_function *)&fn);
    CHECK(found && found->kind == IO_EXEC, "the function exec is not PDO::exec");
    for (size_t i = 0; i < sizeof(names) / sizeof(names[0]); i++) {
        free(names[i]);
    }
}

int main(void)
{
    test_table_is_consistent();
    test_every_wrapped_function_finds_its_entry_through_the_index();
    test_an_unindexed_copy_is_found_by_name();
    if (failures > 0) {
        fprintf(stderr, "%d failure(s)\n", failures);
        return 1;
    }
    printf("watches: ok (%d functions)\n", NEBULA_WATCH_COUNT);
    return 0;
}
