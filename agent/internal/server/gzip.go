package server

import (
	"compress/gzip"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// The call tree of many requests is megabytes of JSON, and compresses tenfold or more: worth it as soon as the
// interface is opened over a network. The fastest level, the work is done on every view.
var gzipWriters = sync.Pool{New: func() any {
	w, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
	return w
}}

type gzipResponse struct {
	http.ResponseWriter
	gz    *gzip.Writer
	wrote bool // a body began: the gzip stream must be closed
}

func (g *gzipResponse) WriteHeader(status int) {
	g.Header().Del("Content-Length")
	g.ResponseWriter.WriteHeader(status)
}

func (g *gzipResponse) Write(b []byte) (int, error) {
	g.wrote = true
	return g.gz.Write(b)
}

// compressAPI gzips the API's answers for the clients that accept it. The files of the interface are left to
// http.FileServer, which answers range and conditional requests.
func compressAPI(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || !acceptsGzip(r) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		gz := gzipWriters.Get().(*gzip.Writer)
		gz.Reset(w)
		response := &gzipResponse{ResponseWriter: w, gz: gz}
		defer func() {
			if response.wrote {
				gz.Close()
			}
			gzipWriters.Put(gz)
		}()
		next.ServeHTTP(response, r)
	})
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		coding, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			continue
		}
		if q, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			if weight, err := strconv.ParseFloat(q, 64); err == nil && weight == 0 {
				return false
			}
		}
		return true
	}
	return false
}
