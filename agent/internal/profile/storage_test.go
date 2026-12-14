package profile

import (
	"strings"
	"testing"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

func TestStorageAskedForFilesInALoop(t *testing.T) {
	const flysystem, s3 = "League\\Flysystem\\Filesystem::fileExists", "Aws\\S3\\S3Client::doesObjectExistV2"
	for name, c := range map[string]struct {
		stack      []string // innermost first
		title, fix string
	}{
		"LiipImagine, through Flysystem": {
			[]string{s3, flysystem, "Liip\\ImagineBundle\\Imagine\\Cache\\CacheManager::isStored", "gallery.html.twig::doDisplay"},
			"LiipImagine asks the storage whether a thumbnail exists 12 times in one request, from gallery.html.twig::doDisplay", "PsrCacheResolver"},
		"Flysystem": {[]string{s3, flysystem, "App\\Album::cover"},
			"The storage is asked whether a file exists 12 times in one request, from Album::cover", "without checking"},
		"another service": {[]string{"GuzzleHttp\\Client::transfer", "App\\Weather::of"},
			"The same HTTP call is run 12 times in one request, from Weather::of", "Call the service once"},
	} {
		s := NewStore(10)
		s.Apply(&protocol.RequestBegin{RequestID: 1, SAPI: "fpm-fcgi", Method: "GET", URI: "/", IntervalNs: 1_000_000})
		var names []protocol.Frame
		var ids []uint32
		for i, frame := range c.stack {
			names = append(names, protocol.Frame{ID: uint32(i), Name: frame})
			ids = append(ids, uint32(i))
		}
		s.Apply(&protocol.Frames{RequestID: 1, Entries: names})
		var events []protocol.Event
		for range 12 {
			events = append(events, protocol.Event{Kind: protocol.KindHTTP, DurationNs: 1_000_000, Status: 200, Label: "http://s3/photos/1.jpg", Frames: ids})
		}
		s.Apply(&protocol.Events{RequestID: 1, Entries: events})
		s.Apply(&protocol.RequestEnd{RequestID: 1, WallNs: 100_000_000})
		r := recommendationsOf(s)["loop-http-1"]
		if r.Title != c.title || !strings.Contains(r.Fix, c.fix) {
			t.Errorf("%s: %q, fix %q", name, r.Title, r.Fix)
		}
	}
}

func TestASlowQueryRunInALoopIsOneProblem(t *testing.T) {
	s := NewStore(10)
	s.Apply(&protocol.RequestBegin{RequestID: 1, SAPI: "fpm-fcgi", Method: "GET", URI: "/", IntervalNs: 1_000_000})
	var events []protocol.Event
	for range 6 {
		events = append(events, protocol.Event{Kind: protocol.KindSQL, DurationNs: 150_000_000, Label: "SELECT * FROM author WHERE id = 1"})
	}
	s.Apply(&protocol.Events{RequestID: 1, Entries: events})
	s.Apply(&protocol.RequestEnd{RequestID: 1, WallNs: 1_000_000_000})
	var problems []Recommendation
	for _, r := range s.Recommendations(Selector{}) {
		if strings.HasPrefix(r.ID, "loop-sql") || r.ID == "slow-query" {
			problems = append(problems, r)
		}
	}
	if len(problems) != 1 || len(problems[0].Related) != 1 {
		t.Errorf("want one problem with the other under it: %+v", problems)
	}
}
