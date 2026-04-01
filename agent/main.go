package main

import (
    "fmt"
    "time"
)

func main() {
    fmt.Println("Nebula agent starting...")

    size := HeaderSize + Capacity*EventSize

    mem, err := OpenSharedMemory("/dev/shm/nebula_shm", size)
    if err != nil {
        panic(err)
    }

    ring := NewRing(mem)

    ticker := time.NewTicker(1 * time.Second)
    defer ticker.Stop()

    count := 0

    for {
        select {
        case <-ticker.C:
            fmt.Printf("Read %d events last second\n", count)
            count = 0

        default:
            ev, ok := ring.ReadEvent()
            if !ok {
                time.Sleep(100 * time.Microsecond)
                continue
            }

            count++
            fmt.Printf("ts=%d hash=0x%x\n", ev.Ts, ev.StackHash)
        }
    }
}
