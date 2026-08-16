package uiweb

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func startTestServer(t *testing.T) *Server {
	t.Helper()
	s, err := Start()
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func get(t *testing.T, url string) (*http.Response, string) {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

func TestServesTheInterfaceAssets(t *testing.T) {
	s := startTestServer(t)
	for _, page := range []string{"index.html", "styles.css", "app.js"} {
		resp, body := get(t, s.URL(page))
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s returned %d", page, resp.StatusCode)
		}
		if len(body) == 0 {
			t.Errorf("%s came back empty", page)
		}
	}
}

func TestAssetsAreUnreachableWithoutTheRunSecret(t *testing.T) {
	s := startTestServer(t)
	resp, _ := get(t, s.Origin()+"/index.html")
	if resp.StatusCode == http.StatusOK {
		t.Error("assets were served without the per-run token")
	}

	resp, _ = get(t, s.Origin()+"/0000000000000000000000000000000/index.html")
	if resp.StatusCode == http.StatusOK {
		t.Error("assets were served to a guessed token")
	}
}

func TestEachRunGetsAFreshSecret(t *testing.T) {
	a := startTestServer(t)
	b := startTestServer(t)
	if a.token == b.token {
		t.Error("two runs shared the same token")
	}
	resp, _ := get(t, strings.Replace(b.URL("index.html"), b.token, a.token, 1))
	if resp.StatusCode == http.StatusOK {
		t.Error("one instance accepted another instance's token")
	}
}

func TestInterfaceIsLockedToItsOwnOrigin(t *testing.T) {
	s := startTestServer(t)
	resp, _ := get(t, s.URL("index.html"))
	csp := resp.Header.Get("Content-Security-Policy")
	if csp == "" {
		t.Fatal("no Content-Security-Policy was sent")
	}
	// The panel never loads anything remote; if it ever tries, the policy is
	// what stops injected content from phoning home.
	if !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("CSP does not confine the page to its own origin: %q", csp)
	}
	if !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("CSP allows framing: %q", csp)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("nosniff header missing")
	}
}

func TestServerBindsLoopbackOnly(t *testing.T) {
	s := startTestServer(t)
	if !strings.HasPrefix(s.Origin(), "http://127.0.0.1:") {
		t.Errorf("origin %q is not loopback", s.Origin())
	}
}

func TestCloseStopsServing(t *testing.T) {
	s, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	url := s.URL("index.html")
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	client := &http.Client{Timeout: 2 * time.Second}
	if resp, err := client.Get(url); err == nil {
		resp.Body.Close()
		t.Error("the server kept serving after Close")
	}
}
