package main

import "unsafe"

/*
 * NebulaEvent doit correspondre octet-pour-octet à nebula_event_t en C.
 *
 * Layout C (avec padding naturel) :
 *   uint64_t ts             offset   0   8 bytes
 *   uint64_t cpu_ns         offset   8   8 bytes
 *   uint64_t stack_hash     offset  16   8 bytes
 *   uint64_t request_id     offset  24   8 bytes
 *   uint64_t memory_bytes   offset  32   8 bytes
 *   uint16_t stack_depth    offset  40   2 bytes
 *   uint8_t  truncated      offset  42   1 byte
 *   uint8_t  _pad[5]        offset  43   5 bytes
 *   char     uri[128]       offset  48 128 bytes
 *   char     stack[512]     offset 176 512 bytes
 *   total                          688 bytes
 */
type NebulaEvent struct {
	Ts          uint64
	CpuNs       uint64
	StackHash   uint64
	RequestID   uint64
	MemoryBytes uint64
	StackDepth  uint16
	Truncated   uint8
	_           [5]byte // _pad
	URI         [128]byte
	Stack       [512]byte
}

const EventSize = int(unsafe.Sizeof(NebulaEvent{}))

func (e NebulaEvent) StackString() string {
	n := 0
	for n < len(e.Stack) && e.Stack[n] != 0 {
		n++
	}
	return string(e.Stack[:n])
}

func (e NebulaEvent) URIString() string {
	n := 0
	for n < len(e.URI) && e.URI[n] != 0 {
		n++
	}
	return string(e.URI[:n])
}

func (e NebulaEvent) IsTruncated() bool {
	return e.Truncated == 1
}
