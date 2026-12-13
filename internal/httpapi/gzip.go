package httpapi

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"sync"
)

const minGzipBytes = 1024

var gzipPool = sync.Pool{
	New: func() any {
		// BestSpeed uses much less memory and CPU than DefaultCompression (fixes B4).
		w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return w
	},
}

// thresholdGzipWriter buffers up to minGzipBytes before deciding whether to engage gzip.
// Responses < 1 KB, already-encoded responses, or already-compressed content types (e.g. image/webp)
// bypass gzip completely so small endpoints (login, answers, heartbeat, submit) allocate zero gzip writers.
type thresholdGzipWriter struct {
	http.ResponseWriter
	statusCode int
	wroteHdr   bool
	decided    bool
	useGzip    bool
	buf        bytes.Buffer
	gz         *gzip.Writer
}

func (g *thresholdGzipWriter) WriteHeader(code int) {
	if g.wroteHdr {
		return
	}
	g.statusCode = code
	g.wroteHdr = true
}

func (g *thresholdGzipWriter) Write(b []byte) (int, error) {
	if !g.wroteHdr {
		g.statusCode = http.StatusOK
		g.wroteHdr = true
	}
	if g.decided {
		if g.useGzip {
			return g.gz.Write(b)
		}
		return g.ResponseWriter.Write(b)
	}

	// If handler already set Content-Encoding or uses a compressed content type, skip gzip immediately.
	if g.Header().Get("Content-Encoding") != "" || isAlreadyCompressed(g.Header().Get("Content-Type")) {
		g.flushPlain()
		return g.ResponseWriter.Write(b)
	}

	if g.buf.Len()+len(b) < minGzipBytes {
		return g.buf.Write(b)
	}

	// Reached >= 1 KB threshold -> engage BestSpeed gzip from pool.
	g.decided = true
	g.useGzip = true
	g.Header().Del("Content-Length")
	g.Header().Set("Content-Encoding", "gzip")
	g.Header().Add("Vary", "Accept-Encoding")
	g.ResponseWriter.WriteHeader(g.statusCode)

	gz := gzipPool.Get().(*gzip.Writer)
	gz.Reset(g.ResponseWriter)
	g.gz = gz
	if g.buf.Len() > 0 {
		if _, err := g.gz.Write(g.buf.Bytes()); err != nil {
			return 0, err
		}
		g.buf.Reset()
	}
	return g.gz.Write(b)
}

func (g *thresholdGzipWriter) flushPlain() {
	g.decided = true
	g.useGzip = false
	if g.wroteHdr {
		g.ResponseWriter.WriteHeader(g.statusCode)
	}
	if g.buf.Len() > 0 {
		_, _ = g.ResponseWriter.Write(g.buf.Bytes())
		g.buf.Reset()
	}
}

func (g *thresholdGzipWriter) close() {
	if !g.decided {
		g.flushPlain()
		return
	}
	if g.useGzip && g.gz != nil {
		_ = g.gz.Close()
		g.gz.Reset(io.Discard)
		gzipPool.Put(g.gz)
		g.gz = nil
	}
}

func isAlreadyCompressed(ct string) bool {
	ct = strings.ToLower(ct)
	for _, prefix := range []string{
		"image/webp", "image/png", "image/jpeg", "image/gif", "image/avif",
		"audio/", "video/", "application/gzip", "application/zip", "application/octet-stream",
	} {
		if strings.HasPrefix(ct, prefix) {
			return true
		}
	}
	return false
}

func withGzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/media/") || strings.HasPrefix(r.URL.Path, "/assets/") || r.URL.Path == "/qr" {
			next.ServeHTTP(w, r)
			return
		}

		tw := &thresholdGzipWriter{ResponseWriter: w, statusCode: http.StatusOK}
		defer tw.close()
		next.ServeHTTP(tw, r)
	})
}
