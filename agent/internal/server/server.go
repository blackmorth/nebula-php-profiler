// Package server exposes the profiles over HTTP: a JSON API and the web interface, embedded in the binary.
package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/profile"
)

//go:embed ui
var uiFiles embed.FS

// trendPeriod reads ?days=, 7 by default.
func trendPeriod(r *http.Request) time.Duration {
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil || days < 1 {
		days = 7
	}
	return time.Duration(min(days, 366)) * 24 * time.Hour
}

// New returns the HTTP handler of the agent.
func New(store *profile.Store, history *profile.History, version string) http.Handler {
	ui, _ := fs.Sub(uiFiles, "ui")
	mux := http.NewServeMux()

	mux.Handle("GET /", http.FileServerFS(ui))

	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, struct {
			Version string `json:"version"`
			profile.Status
			Sites []string `json:"sites"`
		}{version, store.Status(), store.Sites()})
	})

	mux.HandleFunc("GET /api/requests", func(w http.ResponseWriter, r *http.Request) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit <= 0 {
			limit = 200
		}
		writeJSON(w, store.Requests(profile.Selector{Endpoint: r.URL.Query().Get("endpoint"), Site: r.URL.Query().Get("site")}, limit))
	})

	mux.HandleFunc("GET /api/requests/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := profile.ParseID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "invalid request id", http.StatusBadRequest)
			return
		}
		summary, ok := store.Request(id)
		if !ok {
			http.Error(w, "request not found (evicted or never received)", http.StatusNotFound)
			return
		}
		writeJSON(w, summary)
	})

	mux.HandleFunc("GET /api/endpoints", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, store.Endpoints())
	})

	mux.HandleFunc("GET /api/trends", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, history.Endpoints(time.Now(), trendPeriod(r)))
	})

	mux.HandleFunc("GET /api/trends/course", func(w http.ResponseWriter, r *http.Request) {
		endpoint := r.URL.Query().Get("endpoint")
		if endpoint == "" {
			http.Error(w, "endpoint is required", http.StatusBadRequest)
			return
		}
		writeJSON(w, history.Course(r.URL.Query().Get("site"), endpoint, time.Now(), trendPeriod(r)))
	})

	mux.HandleFunc("GET /api/profile", func(w http.ResponseWriter, r *http.Request) {
		if sel, ok := selector(w, r); ok {
			writeJSON(w, store.Profile(sel))
		}
	})

	mux.HandleFunc("GET /api/functions", func(w http.ResponseWriter, r *http.Request) {
		if sel, ok := selector(w, r); ok {
			writeJSON(w, store.Functions(sel))
		}
	})

	mux.HandleFunc("GET /api/io", func(w http.ResponseWriter, r *http.Request) {
		if sel, ok := selector(w, r); ok {
			writeJSON(w, store.IO(sel))
		}
	})

	mux.HandleFunc("GET /api/errors", func(w http.ResponseWriter, r *http.Request) {
		if sel, ok := selector(w, r); ok {
			writeJSON(w, store.Errors(sel))
		}
	})

	mux.HandleFunc("GET /api/timeline/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := profile.ParseID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "invalid request id", http.StatusBadRequest)
			return
		}
		t, ok := store.Timeline(id, r.URL.Query().Get("group") == "1")
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, t)
	})

	mux.HandleFunc("GET /api/recommendations", func(w http.ResponseWriter, r *http.Request) {
		if sel, ok := selector(w, r); ok {
			writeJSON(w, store.Recommendations(sel))
		}
	})

	mux.HandleFunc("GET /api/collapsed", func(w http.ResponseWriter, r *http.Request) {
		if sel, ok := selector(w, r); ok {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="nebula.folded"`)
			store.WriteCollapsed(w, sel)
		}
	})

	mux.HandleFunc("GET /api/speedscope", func(w http.ResponseWriter, r *http.Request) {
		if sel, ok := selector(w, r); ok {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Disposition", `attachment; filename="nebula.speedscope.json"`)
			store.WriteSpeedscope(w, sel)
		}
	})

	mux.HandleFunc("GET /api/pprof", func(w http.ResponseWriter, r *http.Request) {
		if sel, ok := selector(w, r); ok {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", `attachment; filename="nebula.pb.gz"`)
			store.WritePprof(w, sel)
		}
	})

	mux.HandleFunc("POST /api/reset", func(w http.ResponseWriter, r *http.Request) {
		// A custom header: another site's page cannot send one without a CORS preflight, which the agent never
		// grants; Sec-Fetch-Site alone missed same-site pages (another port of localhost) and older browsers.
		if r.Header.Get(resetHeader) != "reset" {
			http.Error(w, "missing "+resetHeader+": reset", http.StatusForbidden)
			return
		}
		store.Reset()
		w.WriteHeader(http.StatusNoContent)
	})

	return securityHeaders(compressAPI(refuseUnknownParameters(mux)))
}

// selector reads ?requests=id,id, or ?endpoint=... and ?site=...; none selects every request.
func selector(w http.ResponseWriter, r *http.Request) (profile.Selector, bool) {
	sel := profile.Selector{Endpoint: r.URL.Query().Get("endpoint"), Site: r.URL.Query().Get("site"), GroupLibraries: r.URL.Query().Get("group") == "1"}
	if ids := r.URL.Query().Get("requests"); ids != "" {
		for _, part := range strings.Split(ids, ",") {
			id, err := profile.ParseID(strings.TrimSpace(part))
			if err != nil {
				http.Error(w, "invalid request id: "+part, http.StatusBadRequest)
				return sel, false
			}
			sel.IDs = append(sel.IDs, id)
		}
	}
	return sel, true
}

// apiParameters are the query parameters the API reads, whatever the address.
var apiParameters = map[string]bool{"requests": true, "endpoint": true, "site": true, "group": true, "days": true, "limit": true}

// refuseUnknownParameters answers 400 to a parameter the API does not know: ignored, "request=12" for "requests=12"
// gives the figures of every request, which read like those asked for.
func refuseUnknownParameters(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			for name := range r.URL.Query() {
				if !apiParameters[name] {
					http.Error(w, "unknown parameter "+strconv.Quote(name)+": the API reads requests, endpoint, site, group, days and limit", http.StatusBadRequest)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// RequirePassword protects the interface and the API with HTTP basic authentication, user "nebula", for an
// agent whose interface is reachable by other people than the developer.
func RequirePassword(next http.Handler, password string) http.Handler {
	want := sha256.Sum256([]byte(password))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		got := sha256.Sum256([]byte(pass))
		if !ok || user != "nebula" || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="Nebula PHP Profiler", charset="UTF-8"`)
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// resetHeader must accompany POST /api/reset, see the handler.
const resetHeader = "X-Nebula-Action"

// RequireKnownHost refuses requests whose Host is a name other than localhost or the allowed ones. Without it,
// a web page can rebind its own domain name to 127.0.0.1 (DNS rebinding) and read the profiles from the
// developer's browser: SQL, URLs, code paths. IP addresses are accepted, which covers 127.0.0.1, ::1 and an
// agent published from a container; a reverse proxy with a name adds it to allowed (-allowed-host).
func RequireKnownHost(next http.Handler, allowed []string) http.Handler {
	known := map[string]bool{"localhost": true}
	for _, name := range allowed {
		if name = strings.ToLower(strings.TrimSpace(name)); name != "" {
			known[name] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.ToLower(r.Host)
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.Trim(host, "[]")
		if net.ParseIP(host) == nil && !known[host] && !strings.HasSuffix(host, ".localhost") {
			http.Error(w, "unknown host "+r.Host+": start the agent with -allowed-host "+host+" to serve it", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// securityHeaders keeps the interface self-contained: no third-party script, no framing by other sites.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		// POST /api/reset must not be reachable from another site through the browser of a developer.
		if r.Method == http.MethodPost && r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "cross-site request refused", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
