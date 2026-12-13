package web

import (
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"path/filepath"
	"strings"
)

const (
	CacheImmutable = "public, max-age=31536000, immutable"
	CacheNoCache   = "no-cache"
)

// NewHandler serves the embedded SPA from dist (or proxies to devProxyURL when non-empty).
// Features:
//   - Pre-compressed .gz files selected via Accept-Encoding: gzip (no brotli over plain HTTP).
//   - Immutable 1-year caching for hashed assets under /assets/ (or hashed filenames).
//   - no-cache for index.html and SPA fallbacks (/ and /panel).
//   - Client-side SPA fallback for /panel/* -> panel/index.html and /* -> index.html.
func NewHandler(dist fs.FS, devProxyURL string) (http.Handler, error) {
	if strings.TrimSpace(devProxyURL) != "" {
		u, err := url.Parse(strings.TrimSpace(devProxyURL))
		if err != nil {
			return nil, err
		}
		proxy := httputil.NewSingleHostReverseProxy(u)
		return proxy, nil
	}

	if dist == nil {
		sub, err := fs.Sub(DistFS, "dist")
		if err != nil {
			return nil, err
		}
		dist = sub
	}
	return &spaHandler{fs: dist}, nil
}

type spaHandler struct {
	fs fs.FS
}

func (h *spaHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")

	// Reject direct requests for .gz files; negotiation happens transparently.
	if strings.HasSuffix(clean, ".gz") {
		http.NotFound(w, r)
		return
	}

	// Exact file match (excluding directories).
	if clean != "" && h.fileExists(clean) {
		h.serveFile(w, r, clean)
		return
	}

	// Panel SPA fallback (/panel or /panel/...).
	if clean == "panel" || strings.HasPrefix(clean, "panel/") {
		if h.fileExists("panel/index.html") {
			h.serveFile(w, r, "panel/index.html")
			return
		}
	}

	// If the path clearly looks like a missing static asset (has file extension under assets/), return 404.
	if strings.HasPrefix(clean, "assets/") && filepath.Ext(clean) != "" {
		http.NotFound(w, r)
		return
	}

	// Default student SPA fallback.
	if h.fileExists("index.html") {
		h.serveFile(w, r, "index.html")
		return
	}
	http.NotFound(w, r)
}

func (h *spaHandler) fileExists(name string) bool {
	info, err := fs.Stat(h.fs, name)
	return err == nil && !info.IsDir()
}

func (h *spaHandler) serveFile(w http.ResponseWriter, r *http.Request, name string) {
	isHTML := strings.HasSuffix(name, ".html")
	if isHTML {
		w.Header().Set("Cache-Control", CacheNoCache)
	} else if isHashedAsset(name) {
		w.Header().Set("Cache-Control", CacheImmutable)
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}

	if ct := mime.TypeByExtension(filepath.Ext(name)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}

	// Serve pre-compressed .gz variant when client supports gzip (plain HTTP -> gzip only, not brotli).
	useGzip := strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") && h.fileExists(name+".gz")
	target := name
	if useGzip {
		target = name + ".gz"
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
	}

	f, err := h.fs.Open(target)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	if rs, ok := f.(io.ReadSeeker); ok {
		info, err := f.Stat()
		if err == nil {
			http.ServeContent(w, r, filepath.Base(name), info.ModTime(), rs)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, f)
	}
}

func isHashedAsset(name string) bool {
	if strings.HasPrefix(name, "assets/") {
		return true
	}
	// Vite default hash pattern: name-<hash>.ext or name.<hash>.ext
	base := path.Base(name)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	return strings.Contains(stem, ".") || strings.Contains(stem, "-")
}
