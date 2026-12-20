package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/scoifa/services/internal/bundle"
	"github.com/scoifa/services/internal/site"
)

func fixture(t *testing.T) (root, sha string, manifest bundle.Manifest) {
	t.Helper()
	root = t.TempDir()
	project := filepath.Join(root, "site")
	if err := os.Mkdir(project, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string]string{"index.html": "<h1>Tree Guide</h1>", "style.css": "h1 {color: green}"} {
		if err := os.WriteFile(filepath.Join(project, name), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files, err := site.Copy(project, "")
	if err != nil {
		t.Fatal(err)
	}
	sha, err = bundle.Seal(root, "trees-v1", files)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err = bundle.Verify(root, sha)
	if err != nil {
		t.Fatal(err)
	}
	return root, sha, manifest
}

func TestArtifactVerificationRejectsChangesAndExtraFiles(t *testing.T) {
	root, sha, _ := fixture(t)
	if _, err := bundle.Verify(root, strings.Repeat("0", 64)); err == nil {
		t.Fatal("accepted the wrong manifest SHA-256")
	}
	extra := filepath.Join(root, "site", "extra.html")
	if err := os.WriteFile(extra, []byte("extra"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := bundle.Verify(root, sha); err == nil {
		t.Fatal("accepted an extra project file")
	}
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "site", "style.css"), []byte("h1 { color: red }"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := bundle.Verify(root, sha); err == nil {
		t.Fatal("accepted a changed approved project file")
	}
}

func TestHostedSiteServesOnlyApprovedStaticFiles(t *testing.T) {
	root, sha, manifest := fixture(t)
	var ready atomic.Bool
	serve := handler(filepath.Join(root, "site"), manifest, sha, &ready)
	request := func(method, target string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		serve.ServeHTTP(recorder, httptest.NewRequest(method, target, nil))
		return recorder
	}
	if got := request("GET", "/readyz").Code; got != 503 {
		t.Fatalf("draining readiness = %d", got)
	}
	ready.Store(true)
	for target, want := range map[string]int{"/": 200, "/style.css": 200, "/healthz": 200, "/readyz": 200, "/manifest.json": 404, "/%2e%2e/index.html": 404, "/missing.html": 404} {
		if got := request("GET", target).Code; got != want {
			t.Errorf("GET %s = %d, want %d", target, got, want)
		}
	}
	if got := request("POST", "/").Code; got != 405 {
		t.Errorf("POST returned %d", got)
	}
	page := request("GET", "/")
	if page.Header().Get("X-Scoifa-Revision") != "trees-v1" || page.Header().Get("X-Scoifa-Bundle-Sha256") != sha ||
		!strings.Contains(page.Header().Get("Content-Security-Policy"), "sandbox; default-src 'none'") || !strings.Contains(page.Body.String(), "Tree Guide") {
		t.Fatal("page is missing the revision, sandbox or content")
	}
	page = request("HEAD", "/")
	if page.Code != 200 || page.Body.Len() != 0 || page.Header().Get("Content-Length") == "" {
		t.Fatal("HEAD did not return the expected metadata")
	}
	if err := os.WriteFile(filepath.Join(root, "site", "index.html"), []byte("replaced"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := request("GET", "/").Code; got != 404 {
		t.Fatal("served changed content")
	}
}

func TestCancelClosesHostedListener(t *testing.T) {
	root, sha, manifest := fixture(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped := make(chan error, 1)
	go func() { stopped <- serve(ctx, listener, filepath.Join(root, "site"), manifest, sha) }()
	client := http.Client{Timeout: time.Second}
	url := fmt.Sprintf("http://%s/readyz", listener.Addr())
	response, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatalf("readiness = %d", response.StatusCode)
	}
	cancel()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("shutdown timed out")
	}
	if response, err := client.Get(url); err == nil {
		response.Body.Close()
		t.Fatal("listener is still open after shutdown")
	}
}

func TestHostedSiteGetAndHeadConsistent(t *testing.T) {
	root, sha, manifest := fixture(t)
	var ready atomic.Bool
	ready.Store(true)
	serve := handler(filepath.Join(root, "site"), manifest, sha, &ready)

	for _, target := range []string{"/", "/index.html", "/style.css"} {
		t.Run(target, func(t *testing.T) {
			getRec := httptest.NewRecorder()
			serve.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, target, nil))

			headRec := httptest.NewRecorder()
			serve.ServeHTTP(headRec, httptest.NewRequest(http.MethodHead, target, nil))

			if getRec.Code != http.StatusOK || headRec.Code != http.StatusOK {
				t.Fatalf("status mismatch for %s: GET=%d HEAD=%d, want 200", target, getRec.Code, headRec.Code)
			}
			if got, want := headRec.Header().Get("Content-Type"), getRec.Header().Get("Content-Type"); got != want || got == "" {
				t.Errorf("Content-Type for %s: HEAD=%q GET=%q", target, got, want)
			}
			if got, want := headRec.Header().Get("Content-Length"), getRec.Header().Get("Content-Length"); got != want || got == "" {
				t.Errorf("Content-Length for %s: HEAD=%q GET=%q", target, got, want)
			}
			if getRec.Body.Len() == 0 {
				t.Errorf("GET body for %s was unexpectedly empty", target)
			}
			if headRec.Body.Len() != 0 {
				t.Errorf("HEAD body for %s was non-empty (%d bytes)", target, headRec.Body.Len())
			}
		})
	}
}
