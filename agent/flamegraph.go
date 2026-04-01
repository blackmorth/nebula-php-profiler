package main

import (
    "fmt"
    "os"
)

func WriteFlamegraph(path string, counts map[uint64]uint64) error {
    f, err := os.Create(path)
    if err != nil {
        return err
    }
    defer f.Close()

    for h, c := range counts {
        line := fmt.Sprintf("hash_%x %d\n", h, c)
        _, err := f.WriteString(line)
        if err != nil {
            return err
        }
    }

    return nil
}
