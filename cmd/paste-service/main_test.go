package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestPasteLifecycleExpiryAndSecurityHeaders(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	store := newPasteStore(2, time.Hour, func() time.Time { return now })
	h := newHandler(store)

	// Health endpoints support GET and HEAD.
	for _, endpoint := range []string{"/healthz", "/readyz"} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(method, endpoint, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("%s %s status=%d", method, endpoint, rec.Code)
			}
			if method == http.MethodHead && rec.Body.Len() != 0 {
				t.Fatalf("HEAD %s emitted body", endpoint)
			}
		}
	}

	// Create paste via text/plain.
	createRec := httptest.NewRecorder()
	createReq := httptest.NewRequest(http.MethodPost, "/paste", strings.NewReader("<script>alert(1)</script>"))
	createReq.Header.Set("Content-Type", "text/plain; charset=utf-8")
	h.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /paste status=%d body=%s", createRec.Code, createRec.Body.String())
	}
	loc := createRec.Header().Get("Location")
	if !strings.HasPrefix(loc, "/p/") {
		t.Fatalf("unexpected Location %q", loc)
	}

	// Retrieve paste as text/plain with nosniff.
	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, loc, nil))
	if getRec.Code != http.StatusOK || getRec.Body.String() != "<script>alert(1)</script>" {
		t.Fatalf("GET %s status=%d body=%q", loc, getRec.Code, getRec.Body.String())
	}
	if getRec.Header().Get("Content-Type") != "text/plain; charset=utf-8" ||
		getRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing safe headers: %+v", getRec.Header())
	}

	// Form submission returns HTML link.
	form := url.Values{"content": {"second paste"}}
	formRec := httptest.NewRecorder()
	formReq := httptest.NewRequest(http.MethodPost, "/paste", strings.NewReader(form.Encode()))
	formReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.ServeHTTP(formRec, formReq)
	if formRec.Code != http.StatusCreated || !strings.Contains(formRec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("form POST status=%d ct=%s", formRec.Code, formRec.Header().Get("Content-Type"))
	}

	// Third paste evicts first due to limit=2.
	thirdRec := httptest.NewRecorder()
	h.ServeHTTP(thirdRec, httptest.NewRequest(http.MethodPost, "/paste", strings.NewReader("third paste")))
	if thirdRec.Code != http.StatusCreated {
		t.Fatalf("third paste status=%d", thirdRec.Code)
	}
	evictedRec := httptest.NewRecorder()
	h.ServeHTTP(evictedRec, httptest.NewRequest(http.MethodGet, loc, nil))
	if evictedRec.Code != http.StatusNotFound {
		t.Fatalf("expected evicted paste 404, got %d", evictedRec.Code)
	}

	// Advance clock past TTL -> third paste expires.
	now = now.Add(2 * time.Hour)
	expiredRec := httptest.NewRecorder()
	h.ServeHTTP(expiredRec, httptest.NewRequest(http.MethodGet, thirdRec.Header().Get("Location"), nil))
	if expiredRec.Code != http.StatusNotFound {
		t.Fatalf("expected expired paste 404, got %d", expiredRec.Code)
	}
}

func TestPasteRejectsInvalidUTF8AndOversizedPayloads(t *testing.T) {
	h := newHandler(newPasteStore(4, time.Hour, time.Now))

	badUTF8 := httptest.NewRecorder()
	h.ServeHTTP(badUTF8, httptest.NewRequest(http.MethodPost, "/paste", strings.NewReader(string([]byte{0xff, 0xfe}))))
	if badUTF8.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid UTF-8, got %d", badUTF8.Code)
	}

	tooBig := httptest.NewRecorder()
	h.ServeHTTP(tooBig, httptest.NewRequest(http.MethodPost, "/paste", strings.NewReader(strings.Repeat("a", maxPasteBytes+1))))
	if tooBig.Code != http.StatusBadRequest && tooBig.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 400/413 for oversized paste, got %d", tooBig.Code)
	}
}
