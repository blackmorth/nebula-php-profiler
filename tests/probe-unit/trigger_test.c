/*
 * Unit tests of probe/trigger.c: when a request's header, cookie or environment asks for a profile.
 * Plain C, built natively under AddressSanitizer and UBSan. Usage: make probe-test
 */
#include "../../probe/trigger.h"

#include <stdio.h>
#include <string.h>

static int failures;

#define CHECK(cond)                                                                                \
    do {                                                                                           \
        if (!(cond)) {                                                                             \
            fprintf(stderr, "%s:%d: %s: expected %s\n", __FILE__, __LINE__, __func__, #cond);      \
            failures++;                                                                            \
        }                                                                                          \
    } while (0)

static void test_flags(void)
{
    CHECK(nebula_flag_set("1"));
    CHECK(nebula_flag_set("yes"));
    CHECK(!nebula_flag_set("0"));
    CHECK(!nebula_flag_set(""));
    CHECK(!nebula_flag_set(NULL));
}

static void test_without_a_key_any_set_flag_profiles(void)
{
    CHECK(nebula_trigger_wanted("1", NULL));
    CHECK(nebula_trigger_wanted("on", ""));
    CHECK(!nebula_trigger_wanted("0", NULL));
    CHECK(!nebula_trigger_wanted("", ""));
    CHECK(!nebula_trigger_wanted(NULL, NULL));
}

static void test_with_a_key_only_the_key_profiles(void)
{
    CHECK(nebula_trigger_wanted("s3cret", "s3cret"));
    CHECK(!nebula_trigger_wanted("1", "s3cret"));
    CHECK(!nebula_trigger_wanted("s3cre", "s3cret"));   /* a prefix */
    CHECK(!nebula_trigger_wanted("s3crets", "s3cret")); /* longer */
    CHECK(!nebula_trigger_wanted("S3CRET", "s3cret"));  /* the case counts */
    CHECK(!nebula_trigger_wanted("", "s3cret"));
    CHECK(!nebula_trigger_wanted(NULL, "s3cret"));
    /* The key repeated: compared byte for byte over its length, not modulo it. */
    CHECK(!nebula_trigger_wanted("abab", "ab"));
}

static void check_cookie(const char *cookies, const char *want)
{
    size_t len = 0;
    const char *value = nebula_cookie_value(cookies, "nebula_profile", &len);
    if (want == NULL) {
        if (value != NULL) {
            fprintf(stderr, "%s: cookie in \"%s\": expected none, got \"%.*s\"\n", __func__, cookies, (int)len, value);
            failures++;
        }
        return;
    }
    if (value == NULL || len != strlen(want) || memcmp(value, want, len) != 0) {
        fprintf(stderr, "%s: cookie in \"%s\": expected \"%s\", got \"%.*s\"\n", __func__, cookies, want,
                value ? (int)len : 4, value ? value : "none");
        failures++;
    }
}

static void test_cookie_header(void)
{
    check_cookie("nebula_profile=1", "1");
    check_cookie("a=1; nebula_profile=key; b=2", "key");
    check_cookie("a=1;nebula_profile=key", "key");      /* no space after ; */
    check_cookie("a=1;  ;nebula_profile=on;", "on");    /* empty pairs */
    check_cookie("nebula_profile=", "");               /* present, empty: not set, nebula_flag_set says */
    check_cookie("nebula_profile=a=b", "a=b");          /* the value may hold = */
    check_cookie("nebula_profile=x; nebula_profile=y", "x"); /* the first one */
    check_cookie("", NULL);
    check_cookie("a=1; b=2", NULL);
    check_cookie("xnebula_profile=1", NULL);            /* another cookie whose name ends the same */
    check_cookie("nebula_profile_old=1", NULL);         /* another cookie whose name starts the same */
    check_cookie("nebula_profile", NULL);               /* no value at all */
    check_cookie("a=nebula_profile=1", NULL);           /* inside another cookie's value */
    size_t len;
    CHECK(nebula_cookie_value(NULL, "nebula_profile", &len) == NULL);
}

static size_t decode(char *buf, const char *text)
{
    strcpy(buf, text);
    size_t len = nebula_percent_decode(buf, strlen(buf));
    buf[len] = '\0';
    return len;
}

/* The bookmarklet escapes the key: a base64 key must match once decoded, a raw one must stay as it is. */
static void test_cookie_values_are_percent_decoded(void)
{
    char buf[64];
    CHECK(decode(buf, "k%2By%2F9%3D") == 6 && strcmp(buf, "k+y/9=") == 0);
    CHECK(decode(buf, "k+y/9=") == 6 && strcmp(buf, "k+y/9=") == 0);
    CHECK(decode(buf, "%41%62c") == 3 && strcmp(buf, "Abc") == 0);
    /* Not an escape: kept. */
    CHECK(decode(buf, "100%") == 4 && strcmp(buf, "100%") == 0);
    CHECK(decode(buf, "a%4") == 3 && strcmp(buf, "a%4") == 0);
    CHECK(decode(buf, "%zz") == 3 && strcmp(buf, "%zz") == 0);
    CHECK(decode(buf, "") == 0);
}

static void test_parent_ids_are_digits_only(void)
{
    CHECK(nebula_parent_id_valid("7533852034"));
    CHECK(nebula_parent_id_valid("18446744073709551615"));
    CHECK(!nebula_parent_id_valid("184467440737095516150"));
    CHECK(!nebula_parent_id_valid(""));
    CHECK(!nebula_parent_id_valid(NULL));
    CHECK(!nebula_parent_id_valid("12a"));
    CHECK(!nebula_parent_id_valid("-1"));
    CHECK(!nebula_parent_id_valid("1 "));
}

int main(void)
{
    test_parent_ids_are_digits_only();
    test_cookie_values_are_percent_decoded();
    test_flags();
    test_without_a_key_any_set_flag_profiles();
    test_with_a_key_only_the_key_profiles();
    test_cookie_header();
    if (failures > 0) {
        fprintf(stderr, "%d failure(s)\n", failures);
        return 1;
    }
    printf("trigger: ok\n");
    return 0;
}
