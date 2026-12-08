package listener

import (
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

type recorder struct {
	mu        sync.Mutex
	messages  []any
	malformed int
}

func (r *recorder) Apply(msg any) { r.mu.Lock(); r.messages = append(r.messages, msg); r.mu.Unlock() }
func (r *recorder) Malformed()    { r.mu.Lock(); r.malformed++; r.mu.Unlock() }
func (r *recorder) counts() (int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.messages), r.malformed
}

func TestReceivesDatagrams(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run", "nebula.sock")
	l, err := Listen(path, 0o666)
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	done := make(chan error)
	go func() { done <- l.Serve(rec) }()

	conn, err := net.Dial("unixgram", path)
	if err != nil {
		t.Fatal(err)
	}
	conn.Write(protocol.Encode(&protocol.RequestBegin{RequestID: 1, URI: "/"}))
	conn.Write([]byte("garbage"))
	conn.Close()

	deadline := time.Now().Add(2 * time.Second)
	for {
		if got, bad := rec.counts(); got == 1 && bad == 1 {
			break
		}
		if time.Now().After(deadline) {
			got, bad := rec.counts()
			t.Fatalf("received %d messages and %d malformed", got, bad)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the socket file must be removed on close")
	}
}

func TestRefusesToReplaceARegularFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "important.txt")
	os.WriteFile(path, []byte("data"), 0o644)
	if _, err := Listen(path, 0o666); err == nil {
		t.Fatal("a regular file must not be replaced by the socket")
	}
	if data, _ := os.ReadFile(path); string(data) != "data" {
		t.Error("the file was modified")
	}
}
