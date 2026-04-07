package main

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func OpenSharedMemory(path string, size int) ([]byte, error) {
	fd, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	defer fd.Close()

	st, err := fd.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() == 0 {
		if err := fd.Truncate(int64(size)); err != nil {
			return nil, err
		}
	} else if st.Size() != int64(size) {
		return nil, fmt.Errorf("shared memory size mismatch: existing=%d expected=%d", st.Size(), size)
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
