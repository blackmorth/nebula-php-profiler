package profile

import (
	"testing"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

func TestFingerprint(t *testing.T) {
	cases := []struct {
		kind  uint8
		label string
		want  string
	}{
		{protocol.KindSQL, "SELECT * FROM post WHERE id = 42 AND slug = 'it''s'", "SELECT * FROM post WHERE id = ? AND slug = ?"},
		{protocol.KindSQL, "SELECT t0.id FROM user t0 WHERE t0.id IN (1, 2,3)", "SELECT t0.id FROM user t0 WHERE t0.id IN (?)"},
		{protocol.KindSQL, "SELECT  *\n FROM planet  WHERE id = ?", "SELECT * FROM planet WHERE id = ?"},
		{protocol.KindHTTP, "http://minio:9000/media/cache/thumb/uploads/photo-12.jpg?X-Amz=1", "http://minio:9000/media/cache/thumb/uploads/*"},
		{protocol.KindFile, "/var/www/var/cache/prod/pools/ab12cd", "/var/www/var/cache/prod/pools/*"},
		{protocol.KindCache, "GET user:42:profile", "GET user:?:profile"},
		{protocol.KindSleep, "usleep(15000)", "usleep(?)"},
	}
	for _, c := range cases {
		if got := Fingerprint(c.kind, c.label); got != c.want {
			t.Errorf("Fingerprint(%q) = %q, want %q", c.label, got, c.want)
		}
	}
}

func TestIOFlagsARepeatedQueryAndNamesItsOrigin(t *testing.T) {
	s := NewStore(10)
	s.Apply(&protocol.RequestBegin{RequestID: 1, Method: "GET", URI: "/posts"})
	s.Apply(&protocol.Frames{RequestID: 1, Entries: []protocol.Frame{
		{ID: 0, Name: "Doctrine\\DBAL\\Connection::executeQuery"},
		{ID: 1, Name: "App\\Controller\\PostController::list"},
		{ID: 2, Name: "{main}"},
	}})
	var events []protocol.Event
	for i := 0; i < 6; i++ {
		events = append(events, protocol.Event{Kind: protocol.KindSQL, DurationNs: 1000,
			Label: "SELECT * FROM author WHERE id = " + string(rune('1'+i)), Frames: []uint32{0, 1, 2}})
	}
	events = append(events, protocol.Event{Kind: protocol.KindHTTP, DurationNs: 5000, Status: 503,
		Label: "https://api.example.org/v1/rates", Frames: []uint32{1, 2}})
	s.Apply(&protocol.Events{RequestID: 1, Entries: events})
	s.Apply(&protocol.Events{RequestID: 1, Entries: []protocol.Event{{Kind: protocol.KindDropped, DurationNs: 12}}})

	report := s.IO(Selector{IDs: []uint64{1}})
	if len(report.Groups) != 2 || len(report.Events) != 7 || report.Dropped != 12 {
		t.Fatalf("groups %d, events %d, dropped %d", len(report.Groups), len(report.Events), report.Dropped)
	}
	var sql, http IOGroup
	for _, g := range report.Groups {
		if g.Kind == "sql" {
			sql = g
		} else {
			http = g
		}
	}
	if sql.Count != 6 || !sql.Repeated || sql.MaxPerRequest != 6 || sql.Origin != "App\\Controller\\PostController::list" {
		t.Errorf("sql group: %+v", sql)
	}
	if http.Repeated || http.Failed != 1 {
		t.Errorf("http group: %+v", http)
	}
	if got := report.Events[0].Stack[0]; got != "Doctrine\\DBAL\\Connection::executeQuery" {
		t.Errorf("stack innermost first: got %q", got)
	}
}
