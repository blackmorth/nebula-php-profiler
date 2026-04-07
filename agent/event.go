package main

import "unsafe"

type NebulaEvent struct {
	Ts        uint64
	StackHash uint64
	Stack     [512]byte
	Truncate  uint64
}

const EventSize = int(unsafe.Sizeof(NebulaEvent{}))

func (e NebulaEvent) StackString() string {
	n := 0
	for n < len(e.Stack) && e.Stack[n] != 0 {
		n++
	}
	return string(e.Stack[:n])
}
