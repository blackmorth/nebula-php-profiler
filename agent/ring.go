package main

import (
	"encoding/binary"
	"sync/atomic"
	"unsafe"
)

const (
	Capacity   = 65536
	HeaderSize = 24 // write_pos + commit_pos + read_pos (3 x uint64)
)

type Ring struct {
	mem []byte
}

func NewRing(mem []byte) *Ring {
	return &Ring{mem: mem}
}

func (r *Ring) readUint64(offset int) uint64 {
	ptr := (*uint64)(unsafe.Pointer(&r.mem[offset]))
	return atomic.LoadUint64(ptr)
}

func (r *Ring) writeUint64(offset int, v uint64) {
	ptr := (*uint64)(unsafe.Pointer(&r.mem[offset]))
	atomic.StoreUint64(ptr, v)
}

func (r *Ring) ReadEvent() (NebulaEvent, bool) {
	// Producer publishes commit_pos with release semantics after writing payload.
	commit := r.readUint64(8)
	rd := r.readUint64(16)
	published := commit
	if published <= rd {
		// Fallback: if commit progression is stalled but write_pos advanced,
		// consume up to write_pos to avoid a permanently empty stream.
		w := r.readUint64(0)
		if w > rd {
			published = w
		}
	}
	if rd >= published {
		return NebulaEvent{}, false
	}

	idx := rd % Capacity
	offset := HeaderSize + int(idx)*EventSize
	ev := decodeEvent(r.mem[offset : offset+EventSize])

	r.writeUint64(16, rd+1)
	return ev, true
}

func decodeEvent(b []byte) NebulaEvent {
	var ev NebulaEvent
	ev.Ts = binary.LittleEndian.Uint64(b[0:8])
	ev.StackHash = binary.LittleEndian.Uint64(b[8:16])
	copy(ev.Stack[:], b[16:16+StackSize])
	ev.Truncated = b[16+StackSize]
	return ev
}
