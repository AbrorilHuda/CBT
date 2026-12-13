package web

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSPAFallbackCacheHeadersAndPrecompressedGzip(t *testing.T) {
	h, err := NewHandler(nil, "")
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}

	// 1. Root and client-side student routes fall back to index.html with no-cache
	for _, p := range []string{"/", "/ujian/42", "/login"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", p, rec.Code)
		}
		if rec.Header().Get("Cache-Control") != CacheNoCache {
			t.Fatalf("%s: expected Cache-Control=%q, got %q", p, CacheNoCache, rec.Header().Get("Cache-Control"))
		}
		if !strings.Contains(rec.Body.String(), "Aplikasi Murid") {
			t.Fatalf("%s: expected student index.html", p)
		}
	}

	// 2. /panel and /panel/* fall back to panel/index.html with no-cache
	for _, p := range []string{"/panel", "/panel/exams/1"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", p, rec.Code)
		}
		if rec.Header().Get("Cache-Control") != CacheNoCache {
			t.Fatalf("%s: expected Cache-Control=%q, got %q", p, CacheNoCache, rec.Header().Get("Cache-Control"))
		}
		if !strings.Contains(rec.Body.String(), "Panel Admin") {
			t.Fatalf("%s: expected panel/index.html", p)
		}
	}

	// 3. Hashed asset WITH Accept-Encoding: gzip serves pre-compressed .gz + immutable cache
	reqGz := httptest.NewRequest(http.MethodGet, "/assets/app.deadbeef.js", nil)
	reqGz.Header.Set("Accept-Encoding", "gzip, deflate")
	recGz := httptest.NewRecorder()
	h.ServeHTTP(recGz, reqGz)
	if recGz.Code != http.StatusOK {
		t.Fatalf("asset gz: expected 200, got %d", recGz.Code)
	}
	if recGz.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("asset gz: expected Content-Encoding=gzip, got %q", recGz.Header().Get("Content-Encoding"))
	}
	if recGz.Header().Get("Cache-Control") != CacheImmutable {
		t.Fatalf("asset gz: expected immutable cache, got %q", recGz.Header().Get("Cache-Control"))
	}
	gr, err := gzip.NewReader(recGz.Body)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	raw, _ := io.ReadAll(gr)
	_ = gr.Close()
	if !strings.Contains(string(raw), "CAT student web placeholder") {
		t.Fatalf("unexpected gunzipped asset: %s", string(raw))
	}

	// 4. Hashed asset WITHOUT Accept-Encoding: gzip serves uncompressed JS
	recPlain := httptest.NewRecorder()
	h.ServeHTTP(recPlain, httptest.NewRequest(http.MethodGet, "/assets/app.deadbeef.js", nil))
	if recPlain.Code != http.StatusOK || recPlain.Header().Get("Content-Encoding") != "" {
		t.Fatalf("plain asset: status=%d encoding=%q", recPlain.Code, recPlain.Header().Get("Content-Encoding"))
	}
	if !strings.Contains(recPlain.Body.String(), "CAT student web placeholder") {
		t.Fatalf("unexpected plain asset body")
	}

	// 5. Missing asset under /assets/ returns 404 (not index.html)
	rec404 := httptest.NewRecorder()
	h.ServeHTTP(rec404, httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil))
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing asset, got %d", rec404.Code)
	}
}

func TestDevProxy(t *testing.T) {
	viteMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Vite-Dev", "1")
		_, _ = w.Write([]byte("vite-dev-server:" + r.URL.Path))
	}))
	defer viteMock.Close()

	h, err := NewHandler(nil, viteMock.URL)
	if err != nil {
		t.Fatalf("NewHandler proxy: %v", err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ujian/1", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("X-Vite-Dev") != "1" {
		t.Fatalf("expected proxied response from vite mock, got %d %q", rec.Code, rec.Body.String())
	}
}
