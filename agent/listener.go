package main

import (
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"unsafe"
)

/*
 * Listener UDS SOCK_DGRAM côté agent.
 *
 * Reçoit les datagrams envoyés par les workers PHP.
 * Chaque datagram commence par un header de 4 bytes :
 *   [0]   msg_type   : 0x01=sample, 0x02=callstats, 0x03=reset
 *   [1]   version    : 1
 *   [2-3] payload_len: taille du payload en bytes (little-endian)
 *
 * Suivi du payload correspondant.
 *
 * Avantages vs shm pré-alloué :
 *   - Zéro allocation permanente
 *   - Backpressure : si l'agent est lent, le kernel droppe côté PHP
 *     (EAGAIN) plutôt que de bloquer le worker
 *   - Fonctionne avec N workers PHP sans coordination entre eux
 *   - Le socket n'existe que quand l'agent tourne
 */

const (
	MsgTypeSample    = 0x01
	MsgTypeCallStats = 0x02
	MsgTypeReset     = 0x03

	// Buffer de réception : assez grand pour absorber les bursts.
	// Le kernel bufferise les datagrams en attente jusqu'à SO_RCVBUF.
	recvBufSize = 8 * 1024 * 1024 // 8MB kernel recv buffer

	// Taille max d'un datagram qu'on accepte de lire.
	// events: ~700 bytes, callstats: jusqu'à 200KB
	maxDatagramSize = 256 * 1024
)

// headerSize doit correspondre à sizeof(nebula_datagram_header_t) en C
// packed: uint8 + uint8 + uint16 = 4 bytes
const headerSize = 4

type Listener struct {
	conn    *net.UnixConn
	path    string
	onEvent func(NebulaEvent)
	onCalls func(requestID uint64, stats []CallStatSnapshot)
	onReset func()
	drops   uint64
}

func NewListener(socketPath string) (*Listener, error) {
	// Créer le répertoire si nécessaire
	dir := filepath.Dir(socketPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("mkdir %s: %w", dir, err)
	}

	// Supprimer le socket existant (arrêt propre précédent ou crash)
	os.Remove(socketPath)

	addr := &net.UnixAddr{Name: socketPath, Net: "unixgram"}
	conn, err := net.ListenUnixgram("unixgram", addr)
	if err != nil {
		return nil, fmt.Errorf("listen unixgram %s: %w", socketPath, err)
	}

	// Agrandir le buffer de réception kernel
	rawConn, _ := conn.SyscallConn()
	if rawConn != nil {
		rawConn.Control(func(fd uintptr) {
			// setsockopt SO_RCVBUF
			// On utilise le syscall indirectement via le fd
			setRecvBuf(fd, recvBufSize)
		})
	}

	// Permissions : www-data doit pouvoir écrire dans le socket
	os.Chmod(socketPath, 0666)

	return &Listener{conn: conn, path: socketPath}, nil
}

func (l *Listener) Close() {
	if l.conn != nil {
		l.conn.Close()
	}
	os.Remove(l.path)
}

func (l *Listener) DroppedCount() uint64 {
	return l.drops
}

// Run démarre la boucle de réception dans la goroutine appelante.
// Bloquant — à lancer dans une goroutine dédiée.
func (l *Listener) Run(agg *Aggregator, callStore *CallStatsStore) {
	buf := make([]byte, maxDatagramSize)

	for {
		n, _, err := l.conn.ReadFromUnix(buf)
		if err != nil {
			// Socket fermé = arrêt propre
			if isClosedErr(err) {
				return
			}
			fmt.Printf("[listener] read error: %v\n", err)
			continue
		}
		if n < headerSize {
			continue
		}

		msgType := buf[0]
		// version := buf[1]  // réservé pour évolutions futures
		payloadLen := int(binary.LittleEndian.Uint16(buf[2:4]))

		if headerSize+payloadLen > n {
			// Datagram tronqué ou incohérent
			continue
		}
		payload := buf[headerSize : headerSize+payloadLen]

		switch msgType {

		case MsgTypeSample:
			if len(payload) < EventSize {
				continue
			}
			ev := *(*NebulaEvent)(unsafe.Pointer(&payload[0]))
			agg.Add(ev)

		case MsgTypeCallStats:
			// payload = tableau de nebula_call_entry_t précédé du request_id (8 bytes)
			if len(payload) < 8 {
				continue
			}
			requestID := binary.LittleEndian.Uint64(payload[0:8])
			stats := parseCallStats(payload[8:])
			if len(stats) > 0 {
				callStore.Add(requestID, stats)
				agg.FinalizeRequest(requestID)
			}

		case MsgTypeReset:
			agg.Reset()
			fmt.Println("[nebula] reset reçu depuis la probe")
		}
	}
}

// parseCallStats désérialise un tableau de nebula_call_entry_t depuis bytes.
func parseCallStats(data []byte) []CallStatSnapshot {
	// Layout de nebula_call_entry_t (packed, doit correspondre au C) :
	//   name[96]           = 96 bytes
	//   call_count         = 8
	//   total_wall_ns      = 8
	//   total_cpu_ns       = 8
	//   min_wall_ns        = 8
	//   max_wall_ns        = 8
	//   total_mem_delta    = 8 (int64)
	//   total              = 144 bytes
	const entrySize = callEntrySize
	if len(data) < entrySize {
		return nil
	}

	count := len(data) / entrySize
	out := make([]CallStatSnapshot, 0, count)

	for i := 0; i < count; i++ {
		offset := i * entrySize
		if offset+entrySize > len(data) {
			break
		}
		entry := *(*CallEntry)(unsafe.Pointer(&data[offset]))

		nameLen := 0
		for nameLen < callsKeySize && entry.Name[nameLen] != 0 {
			nameLen++
		}
		name := string(entry.Name[:nameLen])
		if name == "" || entry.CallCount == 0 {
			continue
		}

		avg := float64(0)
		if entry.CallCount > 0 {
			avg = float64(entry.TotalWallNs) / float64(entry.CallCount) / 1e6
		}
		ratio := float64(0)
		if entry.TotalWallNs > 0 {
			ratio = float64(entry.TotalCpuNs) / float64(entry.TotalWallNs)
			if ratio > 1 {
				ratio = 1
			}
		}

		out = append(out, CallStatSnapshot{
			Name:         name,
			CallCount:    entry.CallCount,
			TotalWallMs:  float64(entry.TotalWallNs) / 1e6,
			TotalCpuMs:   float64(entry.TotalCpuNs) / 1e6,
			AvgWallMs:    avg,
			MinWallMs:    float64(entry.MinWallNs) / 1e6,
			MaxWallMs:    float64(entry.MaxWallNs) / 1e6,
			MemDeltaKB:   float64(entry.TotalMemDelta) / 1024,
			CpuWallRatio: ratio,
		})
	}
	return out
}

func isClosedErr(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return len(s) > 0 && (contains(s, "use of closed") || contains(s, "closed network"))
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub ||
		func() bool {
			for i := 0; i <= len(s)-len(sub); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
			return false
		}())
}
