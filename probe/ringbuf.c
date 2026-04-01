#include "ringbuf.h"
#include <sys/mman.h>
#include <fcntl.h>
#include <unistd.h>
#include <string.h>

nebula_ring_t *nebula_ring = NULL;

int nebula_ring_init()
{
    int fd = shm_open("/nebula_shm", O_CREAT | O_RDWR, 0600);
    if (fd < 0) return -1;

    size_t size = sizeof(nebula_ring_t);
    if (ftruncate(fd, size) != 0) return -2;

    nebula_ring = mmap(NULL, size, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
    if (nebula_ring == MAP_FAILED) return -3;

    memset(nebula_ring, 0, size);
    return 0;
}

int nebula_ring_push(nebula_event_t ev)
{
    uint64_t w = atomic_load_explicit(&nebula_ring->write_pos, memory_order_relaxed);
    uint64_t r = atomic_load_explicit(&nebula_ring->read_pos, memory_order_acquire);

    if ((w - r) >= NEBULA_CAPACITY) {
        return 0; // drop
    }

    nebula_ring->buffer[w % NEBULA_CAPACITY] = ev;
    atomic_store_explicit(&nebula_ring->write_pos, w + 1, memory_order_release);
    return 1;
}
