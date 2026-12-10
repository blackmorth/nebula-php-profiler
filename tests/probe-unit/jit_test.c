/*
 * Unit tests of probe/jit.c: the JIT modes under which the probe may raise engine interrupts.
 * Plain C, built natively under AddressSanitizer and UBSan. Usage: make probe-test
 */
#include "../../probe/jit.h"

#include <stdio.h>

static int failures;

#define CHECK(cond)                                                                                \
    do {                                                                                           \
        if (!(cond)) {                                                                             \
            fprintf(stderr, "%s:%d: %s: expected %s\n", __FILE__, __LINE__, __func__, #cond);      \
            failures++;                                                                            \
        }                                                                                          \
    } while (0)

static void test_tracing_is_safe(void)
{
    CHECK(nebula_jit_mode_of("tracing", "64M") == NEBULA_JIT_TRACING);
    CHECK(nebula_jit_mode_of("on", "64M") == NEBULA_JIT_TRACING);
    CHECK(nebula_jit_mode_of("1254", "128M") == NEBULA_JIT_TRACING);
    CHECK(nebula_jit_mode_of("1255", "1G") == NEBULA_JIT_TRACING);
}

static void test_other_modes_are_not(void)
{
    CHECK(nebula_jit_mode_of("function", "64M") == NEBULA_JIT_UNSAFE);
    CHECK(nebula_jit_mode_of("1205", "64M") == NEBULA_JIT_UNSAFE);
    CHECK(nebula_jit_mode_of("1235", "64M") == NEBULA_JIT_UNSAFE);
    CHECK(nebula_jit_mode_of("1215", "64M") == NEBULA_JIT_UNSAFE);
    CHECK(nebula_jit_mode_of("something new", "64M") == NEBULA_JIT_UNSAFE);
}

static void test_no_jit(void)
{
    CHECK(nebula_jit_mode_of("disable", "64M") == NEBULA_JIT_OFF);
    CHECK(nebula_jit_mode_of("off", "64M") == NEBULA_JIT_OFF);
    CHECK(nebula_jit_mode_of("0", "64M") == NEBULA_JIT_OFF);
    CHECK(nebula_jit_mode_of("", "64M") == NEBULA_JIT_OFF);
    CHECK(nebula_jit_mode_of(NULL, "64M") == NEBULA_JIT_OFF);
    CHECK(nebula_jit_mode_of("1250", "64M") == NEBULA_JIT_OFF);
    /* No buffer, no JIT, whatever the mode. */
    CHECK(nebula_jit_mode_of("function", "0") == NEBULA_JIT_OFF);
    CHECK(nebula_jit_mode_of("function", "0M") == NEBULA_JIT_OFF);
    CHECK(nebula_jit_mode_of("function", "") == NEBULA_JIT_OFF);
    CHECK(nebula_jit_mode_of("function", NULL) == NEBULA_JIT_OFF);
}

int main(void)
{
    test_tracing_is_safe();
    test_other_modes_are_not();
    test_no_jit();
    if (failures) {
        fprintf(stderr, "jit_test: %d failure(s)\n", failures);
        return 1;
    }
    puts("jit_test: ok");
    return 0;
}
