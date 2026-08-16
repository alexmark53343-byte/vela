// Package uiweb serves the popup's interface assets to the embedded browser.
//
// The assets are compiled into the executable and served over loopback rather
// than written to disk, so there is no folder of HTML for another process to
// tamper with. A per-run secret in the URL path means only our own WebView2
// instance can fetch them.
package uiweb

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net"
	"net/http"

	"time"
)

//go:embed assets
var assetsFS embed.FS

// Server hosts the UI over loopback.
type Server struct {
	listener net.Listener
	http     *http.Server
	token    string
}

// Start binds an ephemeral loopback port and begins serving.
func Start() (*Server, error) {
	sub, err := fs.Sub(assetsFS, "assets")
	if err != nil {
		return nil, err
	}

	tokenBytes := make([]byte, 16)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, fmt.Errorf("generate ui token: %w", err)
	}
	token := hex.EncodeToString(tokenBytes)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("bind loopback: %w", err)
	}

	prefix := "/" + token + "/"
	mux := http.NewServeMux()
	mux.Handle(prefix, http.StripPrefix(prefix, secureHeaders(http.FileServer(http.FS(sub)))))

	s := &Server{
		listener: ln,
		token:    token,
		http: &http.Server{
			Handler:           mux,
			ReadHeaderTimeout: 5 * time.Second,
		},
	}
	go s.http.Serve(ln)
	return s, nil
}

func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Reject anything that did not come from loopback. The listener already
		// enforces this, but the check costs nothing and documents the intent.
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		// The interface never loads remote content, so lock it down completely.
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; "+
				"script-src 'self'; connect-src 'self'; font-src 'self' data:; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		// http.FileServer canonicalises an explicit "index.html" by redirecting
		// to "./", which the token prefix turns into a redirect loop. Normalise
		// to the directory form up front and let it serve the index directly.
		if r.URL.Path == "" || r.URL.Path == "/index.html" {
			r.URL.Path = "/"
		}
		next.ServeHTTP(w, r)
	})
}

// URL returns the address of a UI document.
func (s *Server) URL(page string) string {
	return fmt.Sprintf("http://%s/%s/%s", s.listener.Addr().String(), s.token, page)
}

// Origin is the scheme+authority the UI runs under.
func (s *Server) Origin() string {
	return "http://" + s.listener.Addr().String()
}

// Close stops serving.
func (s *Server) Close() error {
	if s == nil || s.http == nil {
		return nil
	}
	return s.http.Close()
}
