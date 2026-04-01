package main

import (
    "encoding/binary"
    "unsafe"
)

const (
    Capacity = 65536
    HeaderSize = 16 // write_pos + read_pos (2 x uint64)
)

type Ring struct {
    mem []byte
}

func NewRing(mem []byte) *Ring {
    return &Ring{mem: mem}
}

func (r *Ring) readUint64(offset int) uint64 {
    return binary.LittleEndian.Uint64(r.mem[offset:])
}

func (r *Ring) writeUint64(offset int, v uint64) {
    binary.LittleEndian.PutUint64(r.mem[offset:], v)
}

func (r *Ring) ReadEvent() (NebulaEvent, bool) {
    w := r.readUint64(0)
    rd := r.readUint64(8)

    if rd >= w {
        return NebulaEvent{}, false
    }

    idx := rd % Capacity
    offset := HeaderSize + int(idx)*EventSize

    ev := *(*NebulaEvent)(unsafe.Pointer(&r.mem[offset]))

    r.writeUint64(8, rd+1)
    return ev, true
}
