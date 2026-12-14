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
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/scoifa/services/internal/bundle"
	"github.com/scoifa/services/internal/site"
)

func main() {
	root := flag.String("bundle", "/bundle", "sealed site directory")
	sha := flag.String("sha256", os.Getenv("SCOIFA_BUNDLE_SHA256"), "approved manifest SHA-256")
	verify := flag.Bool("verify", false, "verify the bundle and exit")
	check := flag.Bool("check", false, "check the container listener and exit")
	flag.Parse()
	if flag.NArg() != 0 || (*verify && *check) {
		log.Fatal("use one mode and no positional arguments")
	}
	if *check {
		if err := checkHealth(); err != nil {
			log.Fatal(err)
		}
		return
	}
	manifest, err := bundle.Verify(*root, *sha)
	if err != nil {
		log.Fatal(err)
	}
	if *verify {
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	listener, err := net.Listen("tcp", ":8080")
	if err != nil {
		log.Fatal(err)
	}
	if err := serve(ctx, listener, filepath.Join(*root, "site"), manifest, *sha); err != nil {
		log.Fatal(err)
	}
}

func handler(directory string, manifest bundle.Manifest, sha string, ready *atomic.Bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.IsAbs() || !strings.HasPrefix(r.RequestURI, "/") || strings.HasPrefix(r.RequestURI, "//") {
			http.Error(w, "invalid request target", http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/healthz":
			fmt.Fprintln(w, "ok")
			return
		case "/readyz":
			if !ready.Load() {
				http.Error(w, "draining", http.StatusServiceUnavailable)
				return
			}
			fmt.Fprintln(w, "ready")
			return
		}
		name, media := site.RequestFile(r.URL.Path)
		expected, approved := manifest.Files[name]
		if media == "" || !approved {
			http.NotFound(w, r)
			return
		}
		content, err := site.Read(directory, name)
		if err != nil || site.Digest(content) != expected {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Scoifa-Revision", manifest.Revision)
		w.Header().Set("X-Scoifa-Bundle-Sha256", sha)
		site.WriteFile(w, r, media, "'self'", content)
	})
}

func serve(ctx context.Context, listener net.Listener, directory string, manifest bundle.Manifest, sha string) error {
	var ready atomic.Bool
	ready.Store(true)
	server := &http.Server{
		Handler: handler(directory, manifest, sha, &ready), ReadHeaderTimeout: 2 * time.Second,
		ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 15 * time.Second,
		MaxHeaderBytes: 8 << 10,
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		ready.Store(false)
		drain, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(drain); err != nil {
			_ = server.Close()
			return err
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func checkHealth() error {
	client := http.Client{
		Timeout:       2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Get("http://127.0.0.1:8080/healthz")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("health check returned HTTP %d", response.StatusCode)
	}
	return nil
}
