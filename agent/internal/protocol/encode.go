package protocol

import "encoding/binary"

// Encode builds the datagram the probe would send for msg. The agent itself only decodes; tests use this
// to feed it, and it documents the layout from the sending side.
func Encode(msg any) []byte {
	w := writer{buf: []byte{'N', 'B', Version, 0}}
	switch m := msg.(type) {
	case *RequestBegin:
		w.buf[3] = TypeRequestBegin
		w.u64(m.RequestID)
		w.u32(m.PID)
		w.u64(m.IntervalNs)
		w.u64(m.StartUnixNs)
		w.str(m.SAPI)
		w.str(m.Method)
		w.str(m.URI)
	case *Sample:
		w.buf[3] = TypeSample
		w.u64(m.RequestID)
		w.u64(m.OffsetNs)
		w.u32(m.Weight)
		w.u64(m.CPUNs)
		w.u64(m.Memory)
		w.u16(uint16(len(m.Frames)))
		for _, f := range m.Frames {
			w.str(f)
		}
	case *RequestEnd:
		w.buf[3] = TypeRequestEnd
		w.u64(m.RequestID)
		w.u64(m.WallNs)
		w.u64(m.CPUNs)
		w.u64(m.PeakMemory)
		w.u32(m.Samples)
		w.u32(m.Dropped)
		w.u16(m.Status)
	case *CallStats:
		w.buf[3] = TypeCallStats
		w.u64(m.RequestID)
		for _, e := range m.Entries {
			w.str(e.Name)
			w.u64(e.Calls)
			w.u64(e.WallNs)
			w.u64(e.SelfNs)
			w.u64(e.MaxNs)
			w.u64(uint64(e.Memory))
		}
	case *Heartbeat:
		w.buf[3] = TypeHeartbeat
		w.u64(m.RequestID)
	case *Frames:
		w.buf[3] = TypeFrames
		w.u64(m.RequestID)
		for _, f := range m.Entries {
			w.u32(f.ID)
			w.str(f.Name)
		}
	case *Facts:
		w.buf[3] = TypeFacts
		w.u64(m.RequestID)
		for _, f := range m.Entries {
			w.str(f.Key)
			w.str(f.Value)
		}
	case *Metrics:
		w.buf[3] = TypeMetrics
		w.u64(m.RequestID)
		for _, e := range m.Entries {
			w.str(e.Name)
			w.u64(e.Value)
		}
	case *Events:
		w.buf[3] = TypeEvents
		w.u64(m.RequestID)
		for _, e := range m.Entries {
			w.buf = append(w.buf, e.Kind)
			w.u64(e.OffsetNs)
			w.u64(e.DurationNs)
			w.u16(e.Status)
			w.str(e.Label)
			w.u16(uint16(len(e.Frames)))
			for _, f := range e.Frames {
				w.u32(f)
			}
		}
	case *Errors:
		w.buf[3] = TypeErrors
		w.u64(m.RequestID)
		for _, e := range m.Entries {
			w.buf = append(w.buf, e.Kind)
			w.u16(e.Type)
			w.u32(e.Count)
			w.u64(e.FirstOffsetNs)
			w.str(e.Message)
			w.str(e.File)
			w.u32(e.Line)
			w.u16(uint16(len(e.Frames)))
			for _, f := range e.Frames {
				w.u32(f)
			}
		}
	default:
		panic("protocol.Encode: unsupported message")
	}
	return w.buf
}

type writer struct{ buf []byte }

func (w *writer) u16(v uint16) { w.buf = binary.LittleEndian.AppendUint16(w.buf, v) }
func (w *writer) u32(v uint32) { w.buf = binary.LittleEndian.AppendUint32(w.buf, v) }
func (w *writer) u64(v uint64) { w.buf = binary.LittleEndian.AppendUint64(w.buf, v) }
func (w *writer) str(s string) {
	w.u16(uint16(len(s)))
	w.buf = append(w.buf, s...)
}
