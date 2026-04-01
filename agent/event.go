package main

import "unsafe"

type NebulaEvent struct {
    Ts        uint64
    StackHash uint64
}

const EventSize = int(unsafe.Sizeof(NebulaEvent{}))
