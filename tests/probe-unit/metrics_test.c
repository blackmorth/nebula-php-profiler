/*
 * Unit tests of probe/metrics.c: the application's counters, nebula_count(), and how they are sent.
 * Plain C, built natively under AddressSanitizer and UBSan. Usage: make probe-test
 */
#include "../../probe/metrics.h"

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

static nebula_metrics table;

static void test_counts_add_up_per_name(void)
{
    nebula_metrics_reset(&table);
    CHECK(nebula_metrics_add(&table, "emails.sent", 11, 1) == NEBULA_METRIC_ADDED);
    CHECK(nebula_metrics_add(&table, "products", 8, 40) == NEBULA_METRIC_ADDED);
    CHECK(nebula_metrics_add(&table, "emails.sent", 11, 2) == NEBULA_METRIC_ADDED);
    /* A prefix of another name is another counter. */
    CHECK(nebula_metrics_add(&table, "emails", 6, 5) == NEBULA_METRIC_ADDED);
    CHECK(table.count == 3);
    CHECK(table.entries[0].value == 3);
    CHECK(table.entries[1].value == 40);
    CHECK(table.entries[2].value == 5);
}

static void test_bad_names_are_refused(void)
{
    nebula_metrics_reset(&table);
    char long_name[NEBULA_MAX_METRIC_NAME + 1];
    memset(long_name, 'n', sizeof(long_name));
    CHECK(nebula_metrics_add(&table, "", 0, 1) == NEBULA_METRIC_BAD_NAME);
    CHECK(nebula_metrics_add(&table, long_name, sizeof(long_name), 1) == NEBULA_METRIC_BAD_NAME);
    CHECK(nebula_metrics_add(&table, long_name, NEBULA_MAX_METRIC_NAME, 1) == NEBULA_METRIC_ADDED);
    CHECK(table.count == 1);
}

static void test_a_full_table_still_counts_known_names(void)
{
    nebula_metrics_reset(&table);
    char name[8];
    for (int i = 0; i < NEBULA_MAX_METRICS; i++) {
        int len = snprintf(name, sizeof(name), "m%d", i);
        CHECK(nebula_metrics_add(&table, name, (size_t)len, 1) == NEBULA_METRIC_ADDED);
    }
    CHECK(nebula_metrics_add(&table, "new", 3, 1) == NEBULA_METRIC_FULL);
    CHECK(nebula_metrics_add(&table, "m0", 2, 1) == NEBULA_METRIC_ADDED);
    CHECK(table.entries[0].value == 2);
}

static void test_a_counter_stops_at_its_maximum(void)
{
    nebula_metrics_reset(&table);
    nebula_metrics_add(&table, "bytes", 5, UINT64_MAX - 1);
    nebula_metrics_add(&table, "bytes", 5, 5);
    CHECK(table.entries[0].value == UINT64_MAX);
}

static void test_written_as_name_and_value(void)
{
    nebula_metrics_reset(&table);
    nebula_metrics_add(&table, "ab", 2, 0x0102);
    uint8_t buf[64];
    nebula_writer w;
    nebula_writer_init(&w, buf, sizeof(buf), NEBULA_MSG_METRICS);
    nebula_metrics_write(&table, &w);
    const uint8_t want[] = {2, 0, 'a', 'b', 0x02, 0x01, 0, 0, 0, 0, 0, 0};
    CHECK(buf[3] == NEBULA_MSG_METRICS);
    CHECK(w.len == 4 + sizeof(want));
    CHECK(memcmp(buf + 4, want, sizeof(want)) == 0);
}

/* The whole table fits one datagram: the probe sends it in one message. */
static void test_a_full_table_fits_a_datagram(void)
{
    nebula_metrics_reset(&table);
    char name[NEBULA_MAX_METRIC_NAME];
    for (int i = 0; i < NEBULA_MAX_METRICS; i++) {
        memset(name, 'a' + i % 26, sizeof(name));
        name[0] = (char)('0' + i % 10);
        name[1] = (char)('0' + i / 10);
        nebula_metrics_add(&table, name, sizeof(name), 1);
    }
    static uint8_t buf[NEBULA_DGRAM_MAX];
    nebula_writer w;
    nebula_writer_init(&w, buf, sizeof(buf), NEBULA_MSG_METRICS);
    nebula_put_u64(&w, 1);
    nebula_metrics_write(&table, &w);
    CHECK(table.count == NEBULA_MAX_METRICS);
    CHECK(!w.overflow);
}

int main(void)
{
    test_counts_add_up_per_name();
    test_bad_names_are_refused();
    test_a_full_table_still_counts_known_names();
    test_a_counter_stops_at_its_maximum();
    test_written_as_name_and_value();
    test_a_full_table_fits_a_datagram();
    if (failures) {
        fprintf(stderr, "metrics_test: %d failure(s)\n", failures);
        return 1;
    }
    puts("metrics_test: ok");
    return 0;
}
