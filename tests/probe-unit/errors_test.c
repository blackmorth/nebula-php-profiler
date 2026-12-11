/*
 * Unit tests of probe/errors.c: the PHP errors and exceptions of a unit, gathered by site, and how they are sent.
 * Plain C, built natively under AddressSanitizer and UBSan. Usage: make probe-test
 */
#include "../../probe/errors.h"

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

#define E_WARNING    2
#define E_DEPRECATED 8192

static nebula_error_site storage[NEBULA_MAX_ERROR_SITES];
static nebula_errors table;

static nebula_error_site *add(uint8_t kind, uint16_t type, const char *file, uint32_t line, const char *message)
{
    return nebula_errors_add(&table, kind, type, file, strlen(file), line, message, strlen(message), 1000);
}

static void test_errors_of_one_site_are_counted_once(void)
{
    nebula_errors_reset(&table, storage, NEBULA_MAX_ERROR_SITES);
    CHECK(add(NEBULA_ERROR_PHP, E_DEPRECATED, "/app/a.php", 12, "Creation of dynamic property $x") != NULL);
    /* The same site with another message (another property): counted, the first message kept. */
    CHECK(add(NEBULA_ERROR_PHP, E_DEPRECATED, "/app/a.php", 12, "Creation of dynamic property $y") == NULL);
    CHECK(add(NEBULA_ERROR_PHP, E_DEPRECATED, "/app/a.php", 12, "Creation of dynamic property $x") == NULL);
    CHECK(table.count == 1);
    CHECK(table.sites[0].count == 3);
    CHECK(memcmp(table.sites[0].message, "Creation of dynamic property $x", table.sites[0].message_len) == 0);
}

static void test_another_line_type_kind_or_file_is_another_site(void)
{
    nebula_errors_reset(&table, storage, NEBULA_MAX_ERROR_SITES);
    add(NEBULA_ERROR_PHP, E_WARNING, "/app/a.php", 12, "m");
    add(NEBULA_ERROR_PHP, E_WARNING, "/app/a.php", 13, "m");
    add(NEBULA_ERROR_PHP, E_DEPRECATED, "/app/a.php", 12, "m");
    add(NEBULA_ERROR_EXCEPTION, 0, "/app/a.php", 12, "RuntimeException: m");
    add(NEBULA_ERROR_PHP, E_WARNING, "/app/b.php", 12, "m");
    /* A file whose name starts like another is another file. */
    add(NEBULA_ERROR_PHP, E_WARNING, "/app/a.php.dist", 12, "m");
    CHECK(table.count == 6);
}

static void test_long_messages_and_files_are_cut(void)
{
    nebula_errors_reset(&table, storage, NEBULA_MAX_ERROR_SITES);
    static char message[NEBULA_MAX_ERROR_MESSAGE + 50];
    static char file[NEBULA_MAX_ERROR_FILE + 50];
    memset(message, 'm', sizeof(message));
    memset(file, 'f', sizeof(file));
    nebula_error_site *s = nebula_errors_add(&table, NEBULA_ERROR_PHP, E_WARNING, file, sizeof(file), 1, message,
                                             sizeof(message), 0);
    CHECK(s != NULL && s->message_len == NEBULA_MAX_ERROR_MESSAGE && s->file_len == NEBULA_MAX_ERROR_FILE);
    /* The same long file, cut the same way, is the same site. */
    CHECK(nebula_errors_add(&table, NEBULA_ERROR_PHP, E_WARNING, file, sizeof(file), 1, "", 0, 0) == NULL);
    CHECK(table.count == 1 && table.sites[0].count == 2);
}

static void test_a_full_table_counts_known_sites_and_the_rest_as_left_out(void)
{
    nebula_errors_reset(&table, storage, 2);
    add(NEBULA_ERROR_PHP, E_WARNING, "/a", 1, "m");
    add(NEBULA_ERROR_PHP, E_WARNING, "/a", 2, "m");
    CHECK(add(NEBULA_ERROR_PHP, E_WARNING, "/a", 3, "m") == NULL);
    CHECK(add(NEBULA_ERROR_PHP, E_WARNING, "/a", 4, "m") == NULL);
    add(NEBULA_ERROR_PHP, E_WARNING, "/a", 1, "m");
    CHECK(table.count == 2 && table.left_out == 2 && table.sites[0].count == 2);
}

static void test_no_storage_counts_everything_as_left_out(void)
{
    nebula_errors_reset(&table, NULL, NEBULA_MAX_ERROR_SITES);
    CHECK(add(NEBULA_ERROR_PHP, E_WARNING, "/a", 1, "m") == NULL);
    CHECK(table.left_out == 1);
}

static void test_written_field_by_field(void)
{
    nebula_errors_reset(&table, storage, NEBULA_MAX_ERROR_SITES);
    nebula_error_site *s = add(NEBULA_ERROR_PHP, E_WARNING, "/f", 7, "ab");
    s->frames[0] = 0x0A0B;
    s->frame_count = 1;
    add(NEBULA_ERROR_PHP, E_WARNING, "/f", 7, "ab");
    uint8_t buf[128];
    nebula_writer w;
    nebula_writer_init(&w, buf, sizeof(buf), NEBULA_MSG_ERRORS);
    uint32_t next = 0;
    CHECK(nebula_errors_write(&table, &w, &next));
    const uint8_t want[] = {
        NEBULA_ERROR_PHP, E_WARNING, 0,      /* kind, type */
        2, 0, 0, 0,                          /* count */
        0xE8, 0x03, 0, 0, 0, 0, 0, 0,        /* first offset: 1000 ns */
        2, 0, 'a', 'b',                      /* message */
        2, 0, '/', 'f',                      /* file */
        7, 0, 0, 0,                          /* line */
        1, 0, 0x0B, 0x0A, 0, 0,              /* frames */
    };
    CHECK(buf[3] == NEBULA_MSG_ERRORS);
    CHECK(w.len == 4 + sizeof(want));
    CHECK(memcmp(buf + 4, want, sizeof(want)) == 0);
}

/* Sites that do not fit one datagram go on in the next, and the left-out entry comes last. */
static void test_written_across_datagrams(void)
{
    nebula_errors_reset(&table, storage, NEBULA_MAX_ERROR_SITES);
    static char message[NEBULA_MAX_ERROR_MESSAGE];
    memset(message, 'm', sizeof(message));
    for (uint32_t line = 1; line <= NEBULA_MAX_ERROR_SITES; line++) {
        nebula_errors_add(&table, NEBULA_ERROR_PHP, E_WARNING, "/f", 2, line, message, sizeof(message), 0);
    }
    add(NEBULA_ERROR_PHP, E_WARNING, "/f", 1000, "m");
    static uint8_t buf[NEBULA_DGRAM_MAX];
    nebula_writer w;
    uint32_t next = 0;
    int datagrams = 0;
    bool done = false;
    while (!done && datagrams < 10) {
        nebula_writer_init(&w, buf, sizeof(buf), NEBULA_MSG_ERRORS);
        done = nebula_errors_write(&table, &w, &next);
        CHECK(!w.overflow);
        datagrams++;
    }
    CHECK(done);
    CHECK(datagrams == 2);
    CHECK(next == NEBULA_MAX_ERROR_SITES);
    /* The left-out entry ends the last datagram: kind 0, count 1, then empty strings and no frames. */
    const uint8_t left_out[] = {0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0};
    CHECK(memcmp(buf + w.len - sizeof(left_out), left_out, sizeof(left_out)) == 0);
}

int main(void)
{
    test_errors_of_one_site_are_counted_once();
    test_another_line_type_kind_or_file_is_another_site();
    test_long_messages_and_files_are_cut();
    test_a_full_table_counts_known_sites_and_the_rest_as_left_out();
    test_no_storage_counts_everything_as_left_out();
    test_written_field_by_field();
    test_written_across_datagrams();
    if (failures) {
        fprintf(stderr, "errors_test: %d failure(s)\n", failures);
        return 1;
    }
    puts("errors_test: ok");
    return 0;
}
