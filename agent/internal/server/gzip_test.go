package server

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAPIAnswersAreGzippedForClientsThatAcceptIt(t *testing.T) {
	h := testServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/requests", nil)
	req.Header.Set("Accept-Encoding", "br;q=1.0, gzip;q=0.5")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding %q", rec.Header().Get("Content-Encoding"))
	}
	gz, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	var requests []map[string]any
	if err := json.NewDecoder(gz).Decode(&requests); err != nil || len(requests) == 0 {
		t.Fatalf("decoded %v, %v", requests, err)
	}

	for _, accept := range []string{"", "gzip;q=0", "identity"} {
		req = httptest.NewRequest(http.MethodGet, "/api/requests", nil)
		req.Header.Set("Accept-Encoding", accept)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Header().Get("Content-Encoding") != "" || !json.Valid(rec.Body.Bytes()) {
			t.Errorf("Accept-Encoding %q: got %q, a plain JSON body expected", accept, rec.Header().Get("Content-Encoding"))
		}
	}

	req = httptest.NewRequest(http.MethodPost, "/api/reset", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set(resetHeader, "reset")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if body, _ := io.ReadAll(rec.Body); rec.Code != http.StatusNoContent || len(body) != 0 {
		t.Errorf("reset: status %d, %d bytes of body", rec.Code, len(body))
	}
}
