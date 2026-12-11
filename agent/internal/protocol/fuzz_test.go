package protocol

import "testing"

// FuzzDecode feeds the decoder arbitrary datagrams: any local user who can write to the socket can send them, so
// a malformed one must give an error, never a panic or an allocation out of proportion with its size.
func FuzzDecode(f *testing.F) {
	for _, msg := range []any{
		&RequestBegin{RequestID: 1, PID: 2, IntervalNs: 1_000_000, SAPI: "cli", Method: "GET", URI: "/"},
		&Sample{RequestID: 1, Weight: 1, Frames: []string{"{main}", "f"}},
		&RequestEnd{RequestID: 1, WallNs: 5},
		&CallStats{RequestID: 1, Entries: []CallStat{{Name: "f", Calls: 1}}},
		&Frames{RequestID: 1, Entries: []Frame{{ID: 0, Name: "f"}}},
		&Facts{RequestID: 1, Entries: []Fact{{Key: "opcache", Value: "on"}}},
		&Metrics{RequestID: 1, Entries: []Metric{{Name: "emails.sent", Value: 1}}},
		&Errors{RequestID: 1, Entries: []ErrorSite{{Kind: ErrorKindPHP, Type: 2, Count: 3, Message: "m", File: "/f", Line: 1, Frames: []uint32{0}}}},
		&Events{RequestID: 1, Entries: []Event{{Kind: KindSQL, Label: "SELECT 1", Frames: []uint32{0}}}},
	} {
		f.Add(Encode(msg))
	}
	f.Fuzz(func(t *testing.T, datagram []byte) {
		msg, err := Decode(datagram)
		if err == nil && msg == nil {
			t.Fatal("no message and no error")
		}
	})
}
