package main

import (
	"fmt"
	"os"
	"strings"
)

func WriteFlamegraph(path string, counts map[string]uint64) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	for stack, c := range counts {
		flameStack := strings.ReplaceAll(stack, "->", ";")
		line := fmt.Sprintf("%s %d\n", flameStack, c)
		_, err := f.WriteString(line)
		if err != nil {
			return err
		}
	}

	return nil
}
