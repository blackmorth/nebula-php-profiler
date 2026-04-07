package main

import "unsafe"

const (
	StackSize       = 512
	LegacyEventSize = 8 + 8 + StackSize
)

type NebulaEvent struct {
	Ts        uint64
	StackHash uint64
	Stack     [StackSize]byte
	Truncated uint8
	_         [7]byte
}

const EventSize = int(unsafe.Sizeof(NebulaEvent{}))

func (e NebulaEvent) StackString() string {
	n := 0
	for n < len(e.Stack) && e.Stack[n] != 0 {
		n++
	}
	return string(e.Stack[:n])
}
