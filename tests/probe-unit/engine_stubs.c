/*
 * The PHP engine symbols watches.c refers to, for watches_test.c, which runs without the engine. The tests never
 * reach these: each function aborts if it is called. Declared without PHP's headers, as the linker only matches
 * names, so that the stubs do not depend on the engine's signatures of the version at hand.
 */
#include <stdlib.h>

#define NOT_IN_TESTS(name) void name(void); void name(void) { abort(); }
NOT_IN_TESTS(__zend_malloc)
NOT_IN_TESTS(_call_user_function_impl)
NOT_IN_TESTS(_efree)
NOT_IN_TESTS(_emalloc)
NOT_IN_TESTS(_femalloc)
NOT_IN_TESTS(zend_binary_strncasecmp)
NOT_IN_TESTS(zend_hash_str_find)
NOT_IN_TESTS(zend_read_property)
NOT_IN_TESTS(zend_strpprintf)
NOT_IN_TESTS(zval_ptr_dtor)

/* Larger than the engine's structures; only their addresses are taken. */
char compiler_globals[1 << 16];
char executor_globals[1 << 16];
