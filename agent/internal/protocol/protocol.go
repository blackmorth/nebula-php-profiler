// Package protocol decodes the datagrams the PHP probe sends (docs/protocol.md, probe/protocol.c).
package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// Version is the protocol version this agent understands.
const Version = 2

// Message types, as in enum nebula_msg_type.
const (
	TypeRequestBegin = 1
	TypeSample       = 2
	TypeRequestEnd   = 3
	TypeCallStats    = 4
	TypeHeartbeat    = 5
)

// Heartbeat is sent every second while a request is profiled, even when PHP is blocked in a long call and
// takes no sample: a request that stops sending anything has lost its process.
type Heartbeat struct {
	RequestID uint64
}

// RequestBegin opens a profiled request.
type RequestBegin struct {
	RequestID   uint64
	PID         uint32
	IntervalNs  uint64 // time between two timer ticks
	StartUnixNs uint64
	SAPI        string
	Method      string
	URI         string // request URI, or script path in the CLI
}

// Sample is one call stack, weighted by the ticks elapsed since the previous sample.
type Sample struct {
	RequestID uint64
	OffsetNs  uint64 // since the start of the request
	Weight    uint32
	CPUNs     uint64 // CPU time of the request so far
	Memory    uint64
	Frames    []string // root first
}

// RequestEnd closes a request with its totals.
type RequestEnd struct {
	RequestID  uint64
	WallNs     uint64
	CPUNs      uint64
	PeakMemory uint64
	Samples    uint32
	Dropped    uint32 // samples the probe could not send
	Status     uint16 // HTTP status, 0 in the CLI
}

// CallStat counts the calls of one PHP function during a request.
type CallStat struct {
	Name   string
	Calls  uint64
	WallNs uint64 // inclusive
	SelfNs uint64
	MaxNs  uint64
	Memory int64
}

// CallStats carries part of the call counts of a request; a request may send several.
type CallStats struct {
	RequestID uint64
	Entries   []CallStat
}

// ErrNotNebula marks datagrams that do not start with the protocol header.
var ErrNotNebula = errors.New("not a nebula datagram")

// ErrUnknownType marks a message type added after this agent: message types are added without changing the
// protocol version, so a newer probe keeps working with an older agent, which skips what it does not know.
var ErrUnknownType = errors.New("unknown message type")

type reader struct {
	buf []byte
	err error
}

func (r *reader) take(n int) []byte {
	if r.err != nil {
		return nil
	}
	if len(r.buf) < n {
		r.err = fmt.Errorf("truncated datagram: need %d bytes, %d left", n, len(r.buf))
		return nil
	}
	out := r.buf[:n]
	r.buf = r.buf[n:]
	return out
}

func (r *reader) u16() uint16 {
	if b := r.take(2); b != nil {
		return binary.LittleEndian.Uint16(b)
	}
	return 0
}

func (r *reader) u32() uint32 {
	if b := r.take(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

func (r *reader) u64() uint64 {
	if b := r.take(8); b != nil {
		return binary.LittleEndian.Uint64(b)
	}
	return 0
}

func (r *reader) str() string {
	n := int(r.u16())
	if b := r.take(n); b != nil {
		return string(b)
	}
	return ""
}

// Decode turns one datagram into a *RequestBegin, *Sample, *RequestEnd or *CallStats.
func Decode(datagram []byte) (any, error) {
	if len(datagram) < 4 || datagram[0] != 'N' || datagram[1] != 'B' {
		return nil, ErrNotNebula
	}
	if datagram[2] != Version {
		return nil, fmt.Errorf("protocol version %d, agent speaks %d", datagram[2], Version)
	}
	r := &reader{buf: datagram[4:]}
	var msg any
	switch datagram[3] {
	case TypeRequestBegin:
		msg = &RequestBegin{
			RequestID: r.u64(), PID: r.u32(), IntervalNs: r.u64(), StartUnixNs: r.u64(),
			SAPI: r.str(), Method: r.str(), URI: r.str(),
		}
	case TypeSample:
		s := &Sample{RequestID: r.u64(), OffsetNs: r.u64(), Weight: r.u32(), CPUNs: r.u64(), Memory: r.u64()}
		count := int(r.u16())
		s.Frames = make([]string, 0, count)
		for i := 0; i < count && r.err == nil; i++ {
			s.Frames = append(s.Frames, r.str())
		}
		msg = s
	case TypeRequestEnd:
		msg = &RequestEnd{
			RequestID: r.u64(), WallNs: r.u64(), CPUNs: r.u64(), PeakMemory: r.u64(),
			Samples: r.u32(), Dropped: r.u32(), Status: r.u16(),
		}
	case TypeCallStats:
		c := &CallStats{RequestID: r.u64()}
		for len(r.buf) > 0 && r.err == nil {
			c.Entries = append(c.Entries, CallStat{
				Name: r.str(), Calls: r.u64(), WallNs: r.u64(), SelfNs: r.u64(), MaxNs: r.u64(), Memory: int64(r.u64()),
			})
		}
		msg = c
	case TypeHeartbeat:
		msg = &Heartbeat{RequestID: r.u64()}
	default:
		return nil, fmt.Errorf("%w %d", ErrUnknownType, datagram[3])
	}
	if r.err != nil {
		return nil, r.err
	}
	return msg, nil
}
