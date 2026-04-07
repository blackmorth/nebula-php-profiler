package main

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func OpenSharedMemory(path string, size int) ([]byte, error) {
	fd, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, fmt.Errorf("shm open %s: %w", path, err)
	}
	defer fd.Close()

	// FIX: ne tronquer que si la taille actuelle est différente.
	// Un Truncate inconditionnel sur un shm existant peut corrompre les données
	// non encore lues si l'agent redémarre pendant que la probe écrit,
	// ou si Capacity a changé entre deux déploiements.
	info, err := fd.Stat()
	if err != nil {
		return nil, fmt.Errorf("shm stat: %w", err)
	}

	if info.Size() != int64(size) {
		if info.Size() != 0 {
			// Taille incohérente : avertir plutôt que corrompre silencieusement.
			fmt.Printf("[nebula] WARNING: shm size mismatch (have %d, want %d) — reinitializing\n",
				info.Size(), size)
		}
		if err := fd.Truncate(int64(size)); err != nil {
			return nil, fmt.Errorf("shm truncate: %w", err)
		}
	}

	data, err := unix.Mmap(
		int(fd.Fd()),
		0,
		size,
		unix.PROT_READ|unix.PROT_WRITE,
		unix.MAP_SHARED,
	)
	if err != nil {
		return nil, fmt.Errorf("shm mmap: %w", err)
	}

	return data, nil
}
