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
    agg := NewAggregator()

    exportTicker := time.NewTicker(5 * time.Second)
    readTicker := time.NewTicker(1 * time.Second)

    defer exportTicker.Stop()
    defer readTicker.Stop()

    count := 0

    for {
        select {
        case <-readTicker.C:
            fmt.Printf("Read %d events last second\n", count)
            count = 0

        case <-exportTicker.C:
            snapshot := agg.Snapshot()
            WriteFlamegraph("out.txt", snapshot)
            fmt.Printf("Exported flamegraph with %d stacks\n", len(snapshot))

        default:
            ev, ok := ring.ReadEvent()
            if !ok {
                time.Sleep(100 * time.Microsecond)
                continue
            }

            count++
            agg.Add(ev)
        }
    }
}
