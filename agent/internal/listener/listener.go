// Package listener receives the probe datagrams on a Unix socket.
package listener

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

// Sink receives decoded messages and counts the datagrams that could not be decoded.
type Sink interface {
	Apply(msg any)
	Malformed()
}

// Listener owns the socket file for as long as it runs.
type Listener struct {
	conn *net.UnixConn
	path string
}

// Listen creates the socket at path, replacing a stale one, with the given permissions so that the PHP
// workers' user can write to it.
func Listen(path string, mode os.FileMode) (*Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if err := removeStaleSocket(path); err != nil {
		return nil, err
	}
	conn, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: path, Net: "unixgram"})
	if err != nil {
		return nil, err
	}
	// A large receive buffer absorbs bursts while the store is busy.
	if raw, err := conn.SyscallConn(); err == nil {
		_ = raw.Control(func(fd uintptr) {
			_ = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, 8<<20)
		})
	}
	if err := os.Chmod(path, mode); err != nil {
		conn.Close()
		return nil, err
	}
	return &Listener{conn: conn, path: path}, nil
}

// removeStaleSocket deletes a socket left by a previous agent, but never a regular file.
func removeStaleSocket(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("%s exists and is not a socket", path)
	}
	return os.Remove(path)
}

// queued is how many datagrams wait between the socket and the store. The kernel keeps only a few in the socket
// (net.unix.max_dgram_qlen, 10 by default) and the probes drop what does not fit, so the socket is read without
// waiting for the store.
const queued = 8192

// Serve reads datagrams until Close.
func (l *Listener) Serve(sink Sink) error {
	datagrams := make(chan []byte, queued)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for d := range datagrams {
			msg, err := protocol.Decode(d)
			if errors.Is(err, protocol.ErrUnknownType) {
				continue
			}
			if err != nil {
				sink.Malformed()
				continue
			}
			sink.Apply(msg)
		}
	}()
	defer func() { close(datagrams); <-done }()

	buf := make([]byte, 1<<16)
	for {
		n, _, err := l.conn.ReadFromUnix(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		datagrams <- append([]byte(nil), buf[:n]...)
	}
}

// Close stops Serve and removes the socket file.
func (l *Listener) Close() error {
	err := l.conn.Close()
	os.Remove(l.path)
	return err
}
