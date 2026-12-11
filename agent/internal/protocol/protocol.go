// Package protocol decodes the datagrams the PHP probe sends (docs/protocol.md, probe/protocol.c).
package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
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
	TypeFrames       = 6
	TypeEvents       = 7
	TypeFacts        = 8
	TypeMetrics      = 9
	TypeErrors       = 10
)

// Fact is one setting of the PHP that ran a request ("opcache" = "on", "xdebug.mode" = "debug"...).
type Fact struct {
	Key   string
	Value string
}

// Facts carries the settings the recommendations look at, sent once per request.
type Facts struct {
	RequestID uint64
	Entries   []Fact
}

// Metric is one counter of the application, nebula_count("emails.sent").
type Metric struct {
	Name  string
	Value uint64
}

// Metrics carries the application's counters, sent at the end of a request that counted something.
type Metrics struct {
	RequestID uint64
	Entries   []Metric
}

// Event kinds, as in enum io_kind (probe/io.c). Kind 0 is not an event: it reports in DurationNs how many
// events the probe left out of a request past its limit.
const (
	KindDropped = 0
	KindSQL     = 1
	KindHTTP    = 2
	KindFile    = 3
	KindCache   = 4 // Redis, Memcached
	KindQueue   = 5 // AMQP
	KindExec    = 6 // proc_open, shell_exec...
	KindSleep   = 7 // sleep, usleep...
)

// Kinds of error sites.
const (
	ErrorKindLeftOut   = 0 // Count errors of sites the probe had no room for
	ErrorKindPHP       = 1 // a warning, notice, deprecation, fatal error...
	ErrorKindException = 2 // a throw, caught or not
)

// ErrorSite is a place where PHP raised errors or threw exceptions in a request, and how many times.
type ErrorSite struct {
	Kind          uint8
	Type          uint16 // E_WARNING, E_DEPRECATED...; 0 for an exception
	Count         uint32
	FirstOffsetNs uint64   // since the start of the request
	Message       string   // the first raised there; "Class: message" for an exception
	File          string   // where it was raised, or where the exception was created
	Line          uint32   //
	Frames        []uint32 // PHP code of the first one, innermost first
}

// Errors carries the error sites of a request, sent at its end.
type Errors struct {
	RequestID uint64
	Entries   []ErrorSite
}

// Frame names a PHP function once per request; events refer to it by id.
type Frame struct {
	ID   uint32
	Name string
}

// Frames carries frame names of a request; a request may send several.
type Frames struct {
	RequestID uint64
	Entries   []Frame
}

// Event is one database query, HTTP call or file access made by PHP.
type Event struct {
	Kind       uint8
	OffsetNs   uint64 // since the start of the request
	DurationNs uint64
	// Status: 1 when the call failed (exception, false returned, no HTTP response), else the HTTP status of
	// a call made with curl, else 0.
	Status uint16
	Label  string   // SQL, URL or path
	Frames []uint32 // PHP code that made the call, innermost first
}

// Events carries part of the events of a request.
type Events struct {
	RequestID uint64
	Entries   []Event
}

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
	Frames    []string // root first; nil after Decode, see RawFrames
	// RawFrames are the frames as they came, each a u16 length and the name, root first: the same stack always
	// gives the same bytes, so the agent looks a stack up by them and decodes the names of new stacks only.
	RawFrames []byte
}

// FrameNames decodes the frames of the sample.
func (s *Sample) FrameNames() []string {
	if s.RawFrames == nil {
		return s.Frames
	}
	var names []string
	for raw := s.RawFrames; len(raw) >= 2; {
		n := int(binary.LittleEndian.Uint16(raw))
		names = append(names, string(raw[2:2+n]))
		raw = raw[2+n:]
	}
	return names
}

// StackKey encodes frames as RawFrames does.
func StackKey(frames []string) string {
	var b strings.Builder
	for _, f := range frames {
		b.WriteByte(byte(len(f)))
		b.WriteByte(byte(len(f) >> 8))
		b.WriteString(f)
	}
	return b.String()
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

func (r *reader) u8() uint8 {
	if b := r.take(1); b != nil {
		return b[0]
	}
	return 0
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

// u32s reads count values at once; a count beyond the datagram fails the read before anything is allocated.
func (r *reader) u32s(count int) []uint32 {
	b := r.take(4 * count)
	out := make([]uint32, len(b)/4)
	for i := range out {
		out[i] = binary.LittleEndian.Uint32(b[4*i:])
	}
	return out
}

func (r *reader) str() string {
	n := int(r.u16())
	if b := r.take(n); b != nil {
		return string(b)
	}
	return ""
}

// Decode turns one datagram into one of the message types above, or an error for a datagram that is not one.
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
		start := r.buf
		for i := 0; i < count && r.err == nil; i++ {
			r.take(int(r.u16()))
		}
		if r.err == nil {
			s.RawFrames = start[:len(start)-len(r.buf)]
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
	case TypeFrames:
		f := &Frames{RequestID: r.u64()}
		for len(r.buf) > 0 && r.err == nil {
			f.Entries = append(f.Entries, Frame{ID: r.u32(), Name: r.str()})
		}
		msg = f
	case TypeFacts:
		f := &Facts{RequestID: r.u64()}
		for len(r.buf) > 0 && r.err == nil {
			f.Entries = append(f.Entries, Fact{Key: r.str(), Value: r.str()})
		}
		msg = f
	case TypeMetrics:
		m := &Metrics{RequestID: r.u64()}
		for len(r.buf) > 0 && r.err == nil {
			m.Entries = append(m.Entries, Metric{Name: r.str(), Value: r.u64()})
		}
		msg = m
	case TypeErrors:
		e := &Errors{RequestID: r.u64()}
		for len(r.buf) > 0 && r.err == nil {
			site := ErrorSite{Kind: r.u8(), Type: r.u16(), Count: r.u32(), FirstOffsetNs: r.u64(), Message: r.str(),
				File: r.str(), Line: r.u32()}
			site.Frames = r.u32s(int(r.u16()))
			e.Entries = append(e.Entries, site)
		}
		msg = e
	case TypeEvents:
		e := &Events{RequestID: r.u64()}
		for len(r.buf) > 0 && r.err == nil {
			ev := Event{Kind: r.u8(), OffsetNs: r.u64(), DurationNs: r.u64(), Status: r.u16(), Label: r.str()}
			ev.Frames = r.u32s(int(r.u16()))
			e.Entries = append(e.Entries, ev)
		}
		msg = e
	default:
		return nil, fmt.Errorf("%w %d", ErrUnknownType, datagram[3])
	}
	if r.err != nil {
		return nil, r.err
	}
	return msg, nil
}
