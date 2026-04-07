#include "ringbuf.h"
#include <sys/mman.h>
#include <fcntl.h>
#include <unistd.h>
#include <string.h>

nebula_ring_t *nebula_ring = NULL;

int nebula_ring_init()
{
    int fd = shm_open("/nebula_shm", O_RDWR, 0600);
    int is_new = 0;

    if (fd < 0) {
        fd = shm_open("/nebula_shm", O_CREAT | O_RDWR, 0600);
        if (fd < 0) return -1;
        is_new = 1;
    }

    size_t size = sizeof(nebula_ring_t);

    if (is_new) {
        if (ftruncate(fd, size) != 0) {
            close(fd);
            return -2;
        }
    }

    nebula_ring = mmap(NULL, size, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
    close(fd);

    if (nebula_ring == MAP_FAILED) {
        nebula_ring = NULL;
        return -3;
    }

    if (is_new) {
        memset(nebula_ring, 0, size);
    }

    return 0;
}

int nebula_ring_push(nebula_event_t ev)
{
    if (!nebula_ring) return -1;
    uint64_t w, r;
    do {
        w = atomic_load_explicit(&nebula_ring->write_pos, memory_order_relaxed);
        r = atomic_load_explicit(&nebula_ring->read_pos, memory_order_acquire);

        if ((w - r) >= NEBULA_CAPACITY) {
            return 0; // drop : buffer plein
        }
    } while (!atomic_compare_exchange_weak_explicit(
                &nebula_ring->write_pos,
                &w, w + 1,
                memory_order_acq_rel,
                memory_order_relaxed));


    nebula_ring->buffer[w % NEBULA_CAPACITY] = ev;
    uint64_t expected_commit = w;
    while (!atomic_compare_exchange_weak_explicit(
                &nebula_ring->commit_pos,
                &expected_commit, w + 1,
                memory_order_release,
                memory_order_relaxed)) {
        expected_commit = w;
    }

    return 1;
}