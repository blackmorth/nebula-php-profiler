package main

import "unsafe"

// NebulaEvent doit correspondre exactement à nebula_event_t en C :
//
//	typedef struct {
//	    uint64_t ts;           // offset 0,  8 bytes
//	    uint64_t stack_hash;   // offset 8,  8 bytes
//	    char     stack[512];   // offset 16, 512 bytes
//	    uint8_t  truncated;    // offset 528, 1 byte
//	    // padding C : 7 bytes pour aligner à 8 → taille totale = 536
//	} nebula_event_t;
//
// FIX: ajout du champ Truncated + padding explicite pour que unsafe.Sizeof
// retourne 536 et non 528, évitant un décalage d'offset dans le ring buffer.
type NebulaEvent struct {
	Ts        uint64
	StackHash uint64
	Stack     [512]byte
	Truncated uint8
	_         [7]byte // padding d'alignement C (struct size % 8 == 0)
}

// EventSize est calculé à la compilation depuis la struct Go.
// Il doit valoir 536 pour correspondre à sizeof(nebula_event_t) en C.
const EventSize = int(unsafe.Sizeof(NebulaEvent{}))

func (e NebulaEvent) StackString() string {
	n := 0
	for n < len(e.Stack) && e.Stack[n] != 0 {
		n++
	}
	return string(e.Stack[:n])
}

// IsTruncated indique si la probe a coupé la stack faute de place.
func (e NebulaEvent) IsTruncated() bool {
	return e.Truncated == 1
}
