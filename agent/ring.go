package main

import (
	"encoding/binary"
	"fmt"
	"sync/atomic"
	"unsafe"
)

const (
	Capacity         = 65536
	HeaderSize       = 24 // write_pos + commit_pos + read_pos (3 x uint64)
	LegacyHeaderSize = 16 // write_pos + read_pos
)

type Ring struct {
	mem        []byte
	headerSize int
	eventSize  int
	readOffset int
	commitMode bool
}

func NewRing(mem []byte) (*Ring, error) {
	modernSize := HeaderSize + Capacity*EventSize
	legacySize := LegacyHeaderSize + Capacity*LegacyEventSize

	switch len(mem) {
	case modernSize:
		return &Ring{mem: mem, headerSize: HeaderSize, eventSize: EventSize, readOffset: 16, commitMode: true}, nil
	case legacySize:
		return &Ring{mem: mem, headerSize: LegacyHeaderSize, eventSize: LegacyEventSize, readOffset: 8, commitMode: false}, nil
	default:
		return nil, fmt.Errorf("unsupported ring size %d (expected %d or %d)", len(mem), modernSize, legacySize)
	}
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
	// Modern mode reads up to commit_pos (published by producer after payload write).
	// Legacy mode falls back to write_pos.
	published := r.readUint64(0)
	if r.commitMode {
		published = r.readUint64(8)
	}
	rd := r.readUint64(r.readOffset)
	if rd >= published {
		return NebulaEvent{}, false
	}

	idx := rd % Capacity
	offset := r.headerSize + int(idx)*r.eventSize
	ev := decodeEvent(r.mem[offset:offset+r.eventSize], r.commitMode)

	r.writeUint64(r.readOffset, rd+1)
	return ev, true
}

func decodeEvent(b []byte, modern bool) NebulaEvent {
	var ev NebulaEvent
	ev.Ts = binary.LittleEndian.Uint64(b[0:8])
	ev.StackHash = binary.LittleEndian.Uint64(b[8:16])
	copy(ev.Stack[:], b[16:16+StackSize])
	if modern {
		ev.Truncated = b[16+StackSize]
	}
	return ev
}
