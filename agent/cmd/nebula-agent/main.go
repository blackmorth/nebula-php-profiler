// nebula-agent collects the samples of the Nebula probe and serves the profiles over HTTP.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/listener"
	"github.com/blackmorth/nebula-php-profiler/agent/internal/profile"
	"github.com/blackmorth/nebula-php-profiler/agent/internal/server"
)

// version is set at build time: -ldflags "-X main.version=1.0.0".
var version = "dev"

func main() {
	socket := flag.String("socket", envOr("NEBULA_SOCKET", "/run/nebula/nebula.sock"), "Unix socket the PHP probe writes to")
	socketMode := flag.String("socket-mode", "0666", "permissions of the socket (octal); PHP workers must be able to write")
	listen := flag.String("listen", envOr("NEBULA_LISTEN", "127.0.0.1:8082"), "address of the web interface and API")
	maxRequests := flag.Int("max-requests", 500, "number of profiled requests kept in memory")
	appNamespaces := flag.String("app-namespace", envOr("NEBULA_APP_NAMESPACE", "App"),
		"root namespaces of the application, comma-separated: never folded when the call tree groups libraries")
	dataDir := flag.String("data-dir", envOr("NEBULA_DATA_DIR", ""),
		"directory where finished profiles are saved and loaded from at start; empty keeps them in memory only")
	uiPassword := flag.String("ui-password", "", "password of the web interface and API (user nebula), "+
		"for an interface reachable by others; NEBULA_UI_PASSWORD also sets it, without showing it in ps")
	allowedHosts := flag.String("allowed-host", envOr("NEBULA_ALLOWED_HOST", ""),
		"host names the interface answers to besides localhost and IP addresses, comma-separated: the name of a "+
			"reverse proxy in front of it (refusing other names stops DNS rebinding)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("nebula-agent", version)
		return
	}
	mode, err := strconv.ParseUint(*socketMode, 8, 32)
	if err != nil {
		log.Fatalf("invalid -socket-mode %q: %v", *socketMode, err)
	}

	store := profile.NewStore(*maxRequests)
	store.SetAppNamespaces(strings.Split(*appNamespaces, ","))
	stopSaving := make(chan struct{})
	if *dataDir != "" {
		if err := store.Persist(*dataDir, 2*time.Second, stopSaving); err != nil {
			log.Fatalf("cannot keep profiles in %s: %v", *dataDir, err)
		}
	}
	password := *uiPassword
	if password == "" {
		password = os.Getenv("NEBULA_UI_PASSWORD")
	}
	l, err := listener.Listen(*socket, os.FileMode(mode))
	if err != nil {
		log.Fatalf("cannot listen on %s: %v", *socket, err)
	}
	go func() {
		if err := l.Serve(store); err != nil {
			log.Fatalf("socket: %v", err)
		}
	}()

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		l.Close()
		log.Fatalf("cannot listen on %s: %v", *listen, err)
	}
	handler := server.RequireKnownHost(server.New(store, version), strings.Split(*allowedHosts, ","))
	if password != "" {
		handler = server.RequirePassword(handler, password)
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http: %v", err)
		}
	}()
	log.Printf("nebula-agent %s: probe socket %s, interface http://%s", version, *socket, ln.Addr())

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.Shutdown(shutdown)
	l.Close()
	close(stopSaving)
	if *dataDir != "" {
		store.SaveFinished() // requests that ended since the last save
	}
	log.Print("nebula-agent stopped")
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
