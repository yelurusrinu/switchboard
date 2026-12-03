package api

import (
	"compress/gzip"
	"net/http"
	"strings"
	"sync"
)

/*
 * Large JSON answers are sent compressed when the client says it can take it.
 *
 * The Inbox list is one answer of about 9 MB (message bodies make most of it) that the page asks for again every
 * 30 seconds, and each time a sync runs, every 3. Plain text like that shrinks to about a fifth. It is limited
 * to the few routes that are big and plain JSON: streams and the websocket must not be buffered, and small
 * answers are not worth the work.
 */

var gzipRoutes = map[string]bool{
	"/api/v1/inbox":        true,
	"/api/v1/inbox/search": true,
	"/api/v1/inbox/spaces": true,
	"/api/v1/inbox/page":   true,
	"/api/v1/inbox/counts": true,
}

var gzipPool = sync.Pool{New: func() any { return gzip.NewWriter(nil) }}

type gzipWriter struct {
	http.ResponseWriter
	gz   *gzip.Writer
	used bool // the answer is being compressed
	sent bool // the status line has been written
}

func (g *gzipWriter) WriteHeader(code int) {
	if g.sent {
		return
	}
	g.sent = true
	// A body that is compressed no longer has the length it was written with.
	if g.Header().Get("Content-Type") != "" && strings.Contains(g.Header().Get("Content-Type"), "json") && code == http.StatusOK {
		g.Header().Del("Content-Length")
		g.Header().Set("Content-Encoding", "gzip")
		g.used = true
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipWriter) Write(b []byte) (int, error) {
	if !g.sent {
		// No explicit WriteHeader: the status is 200 and the header is decided now.
		g.WriteHeader(http.StatusOK)
	}
	if !g.used {
		return g.ResponseWriter.Write(b)
	}
	return g.gz.Write(b)
}

// withGzip wraps a handler: JSON answers on gzipRoutes are compressed for clients that accept it.
func withGzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || !gzipRoutes[r.URL.Path] || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Add("Vary", "Accept-Encoding")
		gz := gzipPool.Get().(*gzip.Writer)
		gz.Reset(w)
		gw := &gzipWriter{ResponseWriter: w, gz: gz}
		defer func() {
			if gw.used {
				_ = gz.Close()
			}
			gzipPool.Put(gz)
		}()
		next.ServeHTTP(gw, r)
	})
}
