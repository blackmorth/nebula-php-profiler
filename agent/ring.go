package main

import (
	"sync/atomic"
	"unsafe"
)

const (
	Capacity = 65536

	// FIX: HeaderSize mis à jour pour les 3 positions atomiques du ring C :
	//   [0..7]   write_pos
	//   [8..15]  commit_pos  ← ajouté par le fix de la probe
	//   [16..23] read_pos
	HeaderSize = 24

	offWritePos  = 0
	offCommitPos = 8
	offReadPos   = 16
)

type Ring struct {
	mem []byte
}

func NewRing(mem []byte) *Ring {
	return &Ring{mem: mem}
}

// FIX: lecture/écriture atomique via atomic.LoadUint64 / atomic.StoreUint64
// pour garantir les barrières mémoire (équivalent memory_order_acquire/release)
// même sur ARM (Apple M-series, AWS Graviton).
// Les pointeurs sont calculés une seule fois — le slice Go ne bouge pas.

func (r *Ring) loadUint64(offset int) uint64 {
	p := (*uint64)(unsafe.Pointer(&r.mem[offset]))
	return atomic.LoadUint64(p)
}

func (r *Ring) storeUint64(offset int, v uint64) {
	p := (*uint64)(unsafe.Pointer(&r.mem[offset]))
	atomic.StoreUint64(p, v)
}

func (r *Ring) ReadEvent() (NebulaEvent, bool) {
	// FIX: on lit commit_pos (données entièrement écrites) et NON write_pos
	// (données réservées mais peut-être pas encore commités).
	// Lire write_pos exposerait des events partiellement écrits.
	commit := r.loadUint64(offCommitPos)
	rd := r.loadUint64(offReadPos)

	if rd >= commit {
		return NebulaEvent{}, false
	}

	idx := rd % Capacity
	offset := HeaderSize + int(idx)*EventSize

	// FIX: copie de l'event depuis la mémoire partagée APRÈS la barrière
	// acquire portée par loadUint64(offCommitPos) ci-dessus.
	// Le cast unsafe.Pointer est sûr ici car :
	//   1. l'alignement de NebulaEvent est garanti par le padding explicite
	//   2. la mémoire est MAP_SHARED et ne sera pas déplacée par le GC
	//   3. la barrière acquire garantit que les writes C sont visibles
	ev := *(*NebulaEvent)(unsafe.Pointer(&r.mem[offset]))

	// Avancer read_pos avec une barrière release pour que la probe C voie
	// la mise à jour correctement (utile si elle scrute read_pos).
	r.storeUint64(offReadPos, rd+1)

	return ev, true
}
