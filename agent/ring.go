package main

import (
	"sync/atomic"
	"unsafe"
)

const (
	Capacity = 65536

	// Header : write_pos + commit_pos + read_pos + dropped = 4 × uint64
	HeaderSize = 32

	offWritePos  = 0
	offCommitPos = 8
	offReadPos   = 16
	offDropped   = 24
)

type Ring struct {
	mem []byte
}

func NewRing(mem []byte) *Ring {
	return &Ring{mem: mem}
}

func (r *Ring) loadUint64(offset int) uint64 {
	return atomic.LoadUint64((*uint64)(unsafe.Pointer(&r.mem[offset])))
}

func (r *Ring) storeUint64(offset int, v uint64) {
	atomic.StoreUint64((*uint64)(unsafe.Pointer(&r.mem[offset])), v)
}

func (r *Ring) ReadEvent() (NebulaEvent, bool) {
	commit := r.loadUint64(offCommitPos)
	rd := r.loadUint64(offReadPos)

	if rd >= commit {
		return NebulaEvent{}, false
	}

	idx := rd % Capacity
	offset := HeaderSize + int(idx)*EventSize
	ev := *(*NebulaEvent)(unsafe.Pointer(&r.mem[offset]))

	r.storeUint64(offReadPos, rd+1)
	return ev, true
}

// DroppedCount retourne le nombre cumulé d'events droppés (ring plein).
// L'agent l'expose dans /profile pour alerter sur la saturation.
func (r *Ring) DroppedCount() uint64 {
	return r.loadUint64(offDropped)
}
