// A Stack is one distinct call stack of a request; a request finds it again by a hash of its frames.

package profile

import (
	"encoding/binary"
	"hash/maphash"
)

// Stack is one distinct call stack of a request and the time charged to it.
type Stack struct {
	Frames  []string
	Ticks   uint64 // timer ticks, see Request.IntervalNs
	CPUNs   uint64
	Samples uint64
	// MemBytes is the memory the request gained while this stack ran: the rise in memory usage since the previous
	// sample, when it rose. What a function frees is not subtracted: the graph says who allocates.
	MemBytes uint64

	kinds      frameKind // see frameKinds
	kindsKnown bool
	rules      uint64 // see frameworkRules
	rulesKnown bool
	// grouped are the frames with the libraries folded, for the namespaces of Store.appVersion grouped is of.
	grouped      []string
	groupedOfApp uint64
	next         *Stack // in Request.stackIndex, the next stack of the same hash
	// ids number Frames in the store's name table of generation idsGen, see Store.frameIDs.
	ids     []uint32
	idsHash uint64 // see pathHash
	idsGen  uint64
	// groupedIDs number grouped, for the numbering groupedIDsGen and the namespaces groupedIDsOfApp.
	groupedIDs      []uint32
	groupedIDsHash  uint64
	groupedIDsGen   uint64
	groupedIDsOfApp uint64
}

// TimelinePoint is one sample in the order it was taken, for the timeline view.
type TimelinePoint struct {
	OffsetNs uint64 // since the start of the request
	Weight   uint32 // timer ticks it stands for
	Stack    *Stack
	Memory   uint64 // memory in use when the sample was taken, 0 when the probe did not say
}

// stackSeed seeds the hashes of Request.stackIndex.
var stackSeed = maphash.MakeSeed()

// framesHash is maphash.Bytes(stackSeed, raw) for the frames encoded as protocol.StackKey does, without the
// encoded copy: maphash hashes a stream as it hashes its concatenation.
func framesHash(frames []string) uint64 {
	var h maphash.Hash
	h.SetSeed(stackSeed)
	for _, f := range frames {
		h.WriteByte(byte(len(f)))
		h.WriteByte(byte(len(f) >> 8))
		h.WriteString(f)
	}
	return h.Sum64()
}

// addStack records a new stack of the request; hash is that of its encoded frames.
func (r *Request) addStack(st *Stack, hash uint64) {
	st.next = r.stackIndex[hash]
	r.stackIndex[hash] = st
	r.stacks = append(r.stacks, st)
}

// sameFrames tells whether raw, frames encoded as protocol.StackKey does, are the frames of the stack.
func (st *Stack) sameFrames(raw []byte) bool {
	for _, f := range st.Frames {
		if len(raw) < 2+len(f) {
			return false
		}
		n := int(binary.LittleEndian.Uint16(raw))
		if n != len(f) || string(raw[2:2+n]) != f {
			return false
		}
		raw = raw[2+n:]
	}
	return len(raw) == 0
}
