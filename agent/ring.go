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
	// C writer publishes commit_pos with release semantics after writing event payload.
	// Read commit_pos before loading the event and only consume committed entries.
	commit := r.readUint64(8)
	rd := r.readUint64(16)
	if rd >= commit {
		return NebulaEvent{}, false
	}

	idx := rd % Capacity
	offset := HeaderSize + int(idx)*EventSize
	ev := decodeEvent(r.mem[offset : offset+EventSize])

	// Publish consumed position for producer backpressure accounting.
	r.writeUint64(16, rd+1)
	return ev, true
}

func decodeEvent(b []byte) NebulaEvent {
	var ev NebulaEvent
	ev.Ts = binary.LittleEndian.Uint64(b[0:8])
	ev.StackHash = binary.LittleEndian.Uint64(b[8:16])
	copy(ev.Stack[:], b[16:528])
	ev.Truncated = b[528]
	return ev
}
