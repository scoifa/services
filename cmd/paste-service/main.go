package main

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	maxPasteBytes = 64 * 1024
	maxRetained   = 256
	defaultTTL    = 24 * time.Hour
	formIndexHTML = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>SCOIFA Ephemeral Paste</title>
  <style>
    :root { color-scheme: light dark; font-family: system-ui, sans-serif; }
    body { max-width: 46rem; margin: 2rem auto; padding: 0 1rem; line-height: 1.5; }
    textarea { width: 100%; min-height: 14rem; font-family: ui-monospace, monospace; padding: 0.6rem; }
    button { margin-top: 0.75rem; padding: 0.55rem 1rem; font: inherit; font-weight: 600; cursor: pointer; }
  </style>
</head>
<body>
  <main>
    <h1>SCOIFA Ephemeral Paste</h1>
    <p>Share short classroom or workshop snippets (UTF-8 text up to 64 KiB). Pastes stay in memory only and expire automatically.</p>
    <form method="post" action="/paste">
      <label for="content">Snippet</label>
      <textarea id="content" name="content" required maxlength="65536"></textarea>
      <button type="submit">Create temporary link</button>
    </form>
  </main>
</body>
</html>
`
)

var idPattern = regexp.MustCompile(`^[a-z2-7]{16}$`)

type pasteEntry struct {
	id        string
	body      string
	expiresAt time.Time
}

type pasteStore struct {
	mu      sync.Mutex
	limit   int
	ttl     time.Duration
	now     func() time.Time
	entries map[string]pasteEntry
	order   []string
}

func newPasteStore(limit int, ttl time.Duration, now func() time.Time) *pasteStore {
	if limit <= 0 {
		limit = maxRetained
	}
	if ttl <= 0 {
		ttl = defaultTTL
	}
	if now == nil {
		now = time.Now
	}
	return &pasteStore{
		limit:   limit,
		ttl:     ttl,
		now:     now,
		entries: make(map[string]pasteEntry),
	}
}

func (s *pasteStore) put(body string) (string, error) {
	if body == "" || len(body) > maxPasteBytes || !utf8.ValidString(body) {
		return "", errors.New("paste must be non-empty UTF-8 text up to 64 KiB")
	}
	var raw [10]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	id := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw[:]))

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.pruneLocked(now)
	for len(s.order) >= s.limit {
		oldest := s.order[0]
		s.order = s.order[1:]
		delete(s.entries, oldest)
	}
	s.entries[id] = pasteEntry{id: id, body: body, expiresAt: now.Add(s.ttl)}
	s.order = append(s.order, id)
	return id, nil
}

func (s *pasteStore) get(id string) (string, bool) {
	if !idPattern.MatchString(id) {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	entry, ok := s.entries[id]
	if !ok || !now.Before(entry.expiresAt) {
		delete(s.entries, id)
		return "", false
	}
	return entry.body, true
}

func (s *pasteStore) pruneLocked(now time.Time) {
	kept := s.order[:0]
	for _, id := range s.order {
		entry, ok := s.entries[id]
		if !ok || !now.Before(entry.expiresAt) {
			delete(s.entries, id)
			continue
		}
		kept = append(kept, id)
	}
	s.order = kept
}

func setSecurityHeaders(w http.ResponseWriter, contentType string) {
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
}

func newHandler(store *pasteStore) http.Handler {
	mux := http.NewServeMux()
	health := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		setSecurityHeaders(w, "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte("ok\n"))
		}
	}
	mux.HandleFunc("/healthz", health)
	mux.HandleFunc("/readyz", health)

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		setSecurityHeaders(w, "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, formIndexHTML)
		}
	})

	mux.HandleFunc("/paste", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxPasteBytes+4096)
		contentType := r.Header.Get("Content-Type")
		var content string
		isForm := strings.HasPrefix(contentType, "application/x-www-form-urlencoded")
		if isForm {
			if err := r.ParseForm(); err != nil {
				http.Error(w, "request body too large or invalid form", http.StatusBadRequest)
				return
			}
			content = r.PostFormValue("content")
		} else {
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			content = string(raw)
		}
		id, err := store.put(content)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		location := "/p/" + id
		w.Header().Set("Location", location)
		if isForm {
			setSecurityHeaders(w, "text/html; charset=utf-8")
			w.WriteHeader(http.StatusCreated)
			escaped := html.EscapeString(location)
			_, _ = fmt.Fprintf(w, "<!DOCTYPE html><html lang=\"en\"><head><meta charset=\"utf-8\"><title>Paste created</title></head><body><p>Temporary link: <a href=\"%s\">%s</a></p></body></html>\n", escaped, escaped)
			return
		}
		setSecurityHeaders(w, "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, "%s\n", location)
	})

	mux.HandleFunc("/p/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/p/")
		body, ok := store.get(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		setSecurityHeaders(w, "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, body)
		}
	})

	return mux
}

func runHealthCheck(target string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health check returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func main() {
	listen := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	ttl := flag.Duration("ttl", defaultTTL, "paste retention duration")
	check := flag.String("check", "", "optional health check URL")
	flag.Parse()
	if *check != "" {
		if err := runHealthCheck(*check); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{
		Addr:              *listen,
		Handler:           newHandler(newPasteStore(maxRetained, *ttl, time.Now)),
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       15 * time.Second,
		MaxHeaderBytes:    8192,
	}
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	select {
	case err := <-done:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = srv.Shutdown(shutdown)
		cancel()
	}
}
