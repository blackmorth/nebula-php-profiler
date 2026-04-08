//go:build linux

package main

import (
	"golang.org/x/sys/unix"
)

func setRecvBuf(fd uintptr, size int) {
	unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_RCVBUF, size)
}
