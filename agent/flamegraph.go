package main

import (
	"fmt"
	"os"
	"strings"
)

// WriteFlamegraph écrit le profil au format flamegraph (stackcollapse).
// FIX: écriture atomique via un fichier temporaire + rename pour éviter
// qu'un lecteur externe (flamegraph.pl, Grafana…) lise un fichier
// partiellement écrit pendant l'export.
func WriteFlamegraph(path string, counts map[string]uint64) error {
	// Fichier temporaire dans le même répertoire pour que rename soit atomique
	// (même filesystem — un rename cross-fs ferait une copie non-atomique).
	tmp, err := os.CreateTemp(".", ".nebula-fg-*.tmp")
	if err != nil {
		return fmt.Errorf("flamegraph tempfile: %w", err)
	}
	tmpName := tmp.Name()

	// Nettoyage du fichier temporaire en cas d'erreur avant le rename.
	success := false
	defer func() {
		if !success {
			os.Remove(tmpName)
		}
	}()

	for stack, c := range counts {
		flameStack := strings.ReplaceAll(stack, "->", ";")
		line := fmt.Sprintf("%s %d\n", flameStack, c)
		if _, err := tmp.WriteString(line); err != nil {
			tmp.Close()
			return fmt.Errorf("flamegraph write: %w", err)
		}
	}

	if err := tmp.Close(); err != nil {
		return fmt.Errorf("flamegraph close: %w", err)
	}

	// Rename atomique : remplace l'ancien out.txt en une seule opération.
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("flamegraph rename: %w", err)
	}

	success = true
	return nil
}
