package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestStatusEndpoints(t *testing.T) {
	var ready atomic.Bool
	ready.Store(true)
	service := handler("test1", &ready)

	for _, tc := range []struct {
		method, path string
		code         int
		body         string
	}{
		{"GET", "/healthz", 200, "ok\n"},
		{"GET", "/readyz", 200, "ready\n"},
		{"GET", "/status", 200, "{\"release\":\"test1\"}\n"},
		{"GET", "/healthz/extra", 404, ""},
		{"POST", "/status", 405, ""},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			service.ServeHTTP(response, httptest.NewRequest(tc.method, tc.path, nil))
			if response.Code != tc.code {
				t.Errorf("status = %d, want %d", response.Code, tc.code)
			}
			if tc.body != "" && response.Body.String() != tc.body {
				t.Errorf("body = %q, want %q", response.Body, tc.body)
			}
			if tc.path == "/status" && tc.method == "GET" && response.Header().Get("Content-Type") != "application/json" {
				t.Error("status response must declare JSON")
			}
		})
	}

	ready.Store(false)
	response := httptest.NewRecorder()
	service.ServeHTTP(response, httptest.NewRequest("GET", "/readyz", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("draining readiness status = %d, want 503", response.Code)
	}
}

func TestHealthCheck(t *testing.T) {
	var ready atomic.Bool
	server := httptest.NewServer(handler("test1", &ready))
	defer server.Close()
	if err := checkHealth(server.URL + "/healthz"); err != nil {
		t.Fatal(err)
	}
	if err := checkHealth(server.URL + "/readyz"); err == nil {
		t.Fatal("accepted unavailable endpoint")
	}
}

func TestServeShutsDown(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- serve(ctx, listener, "test1") }()

	client := &http.Client{Timeout: 3 * time.Second}
	url := "http://" + listener.Addr().String() + "/status"
	response, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK || string(body) != "{\"release\":\"test1\"}\n" {
		t.Fatalf("unexpected status response: %d %q (%v)", response.StatusCode, body, err)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(7 * time.Second):
		t.Fatal("server did not shut down")
	}
	if response, err := client.Get(url); err == nil {
		response.Body.Close()
		t.Fatal("listener remained open after shutdown")
	}
}
