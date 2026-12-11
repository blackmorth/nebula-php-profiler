package protocol

import (
	"errors"
	"reflect"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	messages := []any{
		&RequestBegin{RequestID: 1<<32 | 7, PID: 4242, IntervalNs: 1_000_000, StartUnixNs: 1_700_000_000_000_000_000,
			SAPI: "fpm-fcgi", Method: "GET", URI: "/products?page=2"},
		&Sample{RequestID: 9, OffsetNs: 5_000_000, Weight: 3, CPUNs: 4_000_000, Memory: 2 << 20,
			Frames: []string{"{main}", "App\\Kernel::handle", "App\\Repository::find"}},
		&RequestEnd{RequestID: 9, WallNs: 12_000_000, CPUNs: 8_000_000, PeakMemory: 4 << 20, Samples: 11, Dropped: 1, Status: 200},
		&CallStats{RequestID: 9, Entries: []CallStat{
			{Name: "App\\Repository::find", Calls: 500, WallNs: 7_000_000, SelfNs: 1_000_000, MaxNs: 90_000, Memory: -128},
			{Name: "render", Calls: 1, WallNs: 2_000_000, SelfNs: 2_000_000, MaxNs: 2_000_000, Memory: 4096},
		}},
		&Heartbeat{RequestID: 9},
		&Frames{RequestID: 9, Entries: []Frame{{ID: 0, Name: "App\\Controller::list"}, {ID: 1, Name: "{main}"}}},
		&Facts{RequestID: 9, Entries: []Fact{{Key: "opcache", Value: "on"}, {Key: "xdebug.mode", Value: "debug"}}},
		&Metrics{RequestID: 9, Entries: []Metric{{Name: "emails.sent", Value: 2}, {Name: "products", Value: 1 << 40}}},
		&Errors{RequestID: 9, Entries: []ErrorSite{
			{Kind: ErrorKindPHP, Type: 8192, Count: 300, FirstOffsetNs: 2_000, Message: "Creation of dynamic property",
				File: "/app/src/Cart.php", Line: 42, Frames: []uint32{0, 1}},
			{Kind: ErrorKindException, Count: 1, Message: "RuntimeException: no stock", File: "/app/a.php", Line: 7, Frames: []uint32{}},
			{Kind: ErrorKindLeftOut, Count: 12, Frames: []uint32{}},
		}},
		&Events{RequestID: 9, Entries: []Event{
			{Kind: KindSQL, OffsetNs: 1_000, DurationNs: 250_000, Label: "SELECT * FROM post WHERE id = ?", Frames: []uint32{0, 1}},
			{Kind: KindHTTP, OffsetNs: 9_000, DurationNs: 40_000_000, Status: 404, Label: "https://example.org/x", Frames: []uint32{}},
		}},
	}
	for _, want := range messages {
		got, err := Decode(Encode(want))
		if err != nil {
			t.Fatalf("decode %T: %v", want, err)
		}
		if s, ok := got.(*Sample); ok {
			if StackKey(s.FrameNames()) != string(s.RawFrames) {
				t.Errorf("StackKey differs from the raw frames")
			}
			s.Frames, s.RawFrames = s.FrameNames(), nil
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("round trip %T:\n got %+v\nwant %+v", want, got, want)
		}
	}
}

func TestRejectsForeignAndBrokenDatagrams(t *testing.T) {
	if _, err := Decode([]byte("hello")); !errors.Is(err, ErrNotNebula) {
		t.Errorf("foreign datagram: got %v", err)
	}
	if _, err := Decode([]byte{'N', 'B', 1, TypeSample}); err == nil {
		t.Error("an older protocol version must be refused")
	}
	full := Encode(&Sample{RequestID: 1, Frames: []string{"{main}", "work"}})
	if _, err := Decode(full[:len(full)-2]); err == nil {
		t.Error("a truncated datagram must be refused")
	}
	if _, err := Decode([]byte{'N', 'B', Version, 99}); !errors.Is(err, ErrUnknownType) {
		t.Errorf("a message type from a newer probe: got %v, want ErrUnknownType", err)
	}
}
