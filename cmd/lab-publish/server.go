package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

const loopback = "127.0.0.1"

type selection struct {
	directory string
	files     map[string]string
}

func (p publisher) preview(ctx context.Context, out io.Writer, name string, port int) error {
	pick := func() (revision, error) {
		var entry revision
		err := p.locked(func(data *catalog) error {
			entry = data.Revisions[name]
			if !hasStatus(entry, "pending", "approved", "published") {
				return fmt.Errorf("no preview is available for %q", name)
			}
			return nil
		})
		return entry, err
	}
	entry, err := pick()
	if err != nil {
		return err
	}
	scratch, err := os.MkdirTemp(p.root, ".preview-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	files, err := copySite(p.site(name, entry), scratch)
	if err != nil {
		return err
	}
	if err := verifySite(entry.Files, files); err != nil {
		return err
	}
	return runServer(ctx, out, port, func() (selection, error) {
		_, err := pick()
		return selection{scratch, files}, err
	})
}

func (p publisher) serve(ctx context.Context, out io.Writer, port int) error {
	pick := func() (selection, error) {
		var result selection
		err := p.locked(func(data *catalog) error {
			if data.Current == nil {
				return errors.New("publish an approved revision before serving")
			}
			entry := data.Revisions[*data.Current]
			result = selection{p.site(*data.Current, entry), entry.Files}
			return nil
		})
		return result, err
	}
	if _, err := pick(); err != nil {
		return err
	}
	return runServer(ctx, out, port, pick)
}

func runServer(ctx context.Context, out io.Writer, port int, pick func() (selection, error)) error {
	listener, err := net.Listen("tcp4", net.JoinHostPort(loopback, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	defer listener.Close()
	address := listener.Addr().String()
	if _, err := fmt.Fprintf(out, "http://%s/\n", address); err != nil {
		return err
	}
	server := &http.Server{
		Handler: siteHandler(address, pick), ReadTimeout: 5 * time.Second,
		WriteTimeout: 5 * time.Second, MaxHeaderBytes: 32 * 1024,
	}
	server.SetKeepAlivesEnabled(false)
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			server.Close()
			return err
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func siteHandler(address string, pick func() (selection, error)) http.Handler {
	origin := "http://" + address
	csp := "sandbox; default-src 'none'; style-src " + origin + " 'unsafe-inline'; img-src " + origin +
		"; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
	var requests sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "unsupported method", http.StatusNotImplemented)
			return
		}
		if r.Host != address || r.URL.IsAbs() || r.URL.Host != "" || !strings.HasPrefix(r.RequestURI, "/") || strings.HasPrefix(r.RequestURI, "//") {
			http.Error(w, "use the printed loopback address", http.StatusBadRequest)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" || strings.HasSuffix(name, "/") {
			name += "index.html"
		}
		parts := strings.Split(name, "/")
		suffix := strings.ToLower(path.Ext(name))
		media, supported := mediaTypes[suffix]
		if !supported || len(parts) > depthLimit+1 {
			http.NotFound(w, r)
			return
		}
		for _, part := range parts {
			if !validName(part) {
				http.NotFound(w, r)
				return
			}
		}
		requests.Lock()
		defer requests.Unlock()
		site, err := pick()
		if err != nil {
			http.NotFound(w, r)
			return
		}
		content, err := siteFile(site.directory, parts)
		if err != nil || (site.files != nil && site.files[name] != digest(content)) {
			http.NotFound(w, r)
			return
		}
		headers := w.Header()
		headers.Set("Content-Type", media)
		headers.Set("Content-Length", strconv.Itoa(len(content)))
		headers.Set("Content-Security-Policy", csp)
		headers.Set("X-Content-Type-Options", "nosniff")
		headers.Set("Referrer-Policy", "no-referrer")
		headers.Set("Cache-Control", "no-store")
		if suffix == ".html" {
			headers.Set("Cross-Origin-Resource-Policy", "same-origin")
		}
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			w.Write(content)
		}
	})
}
