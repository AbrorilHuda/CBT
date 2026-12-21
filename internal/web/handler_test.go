package web

import (
	"compress/gzip"
	"io"
	"io/fs"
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

	// 3. Find a real pre-compressed hashed .js asset from embedded dist/assets and test gzip negotiation
	sub, err := fs.Sub(DistFS, "dist/assets")
	if err != nil {
		t.Fatalf("fs.Sub dist/assets: %v", err)
	}
	entries, err := fs.ReadDir(sub, ".")
	if err != nil {
		t.Fatalf("ReadDir dist/assets: %v", err)
	}
	var jsAsset string
	for _, e := range entries {
		name := e.Name()
		if strings.HasSuffix(name, ".js") {
			if _, gzErr := fs.Stat(sub, name+".gz"); gzErr == nil {
				jsAsset = "/assets/" + name
				break
			}
		}
	}
	if jsAsset == "" {
		t.Fatalf("expected at least one .js asset with pre-compressed .gz sibling in internal/web/dist/assets")
	}

	reqGz := httptest.NewRequest(http.MethodGet, jsAsset, nil)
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
	if len(raw) == 0 {
		t.Fatalf("expected non-empty gunzipped asset for %s", jsAsset)
	}

	// 4. Hashed asset WITHOUT Accept-Encoding: gzip serves uncompressed JS matching gunzipped payload
	recPlain := httptest.NewRecorder()
	h.ServeHTTP(recPlain, httptest.NewRequest(http.MethodGet, jsAsset, nil))
	if recPlain.Code != http.StatusOK || recPlain.Header().Get("Content-Encoding") != "" {
		t.Fatalf("plain asset: status=%d encoding=%q", recPlain.Code, recPlain.Header().Get("Content-Encoding"))
	}
	if recPlain.Body.String() != string(raw) {
		t.Fatalf("plain asset body does not match gunzipped .gz body for %s", jsAsset)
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
