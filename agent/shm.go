package main

import (
    "golang.org/x/sys/unix"
    "os"
)

func OpenSharedMemory(path string, size int) ([]byte, error) {
    fd, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
    if err != nil {
        return nil, err
    }
    defer fd.Close()

    if err := fd.Truncate(int64(size)); err != nil {
        return nil, err
    }

    data, err := unix.Mmap(
        int(fd.Fd()),
        0,
        size,
        unix.PROT_READ|unix.PROT_WRITE,
        unix.MAP_SHARED,
    )
    if err != nil {
        return nil, err
    }

    return data, nil
}
