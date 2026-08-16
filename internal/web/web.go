// Package web is Vela's controlled window onto the internet.
//
// Three rules from the specification shape everything here:
//
//   - Internet access is a tool, not a default. It is off until the user turns
//     it on, because the product promise is that nothing leaves the PC.
//   - Never pretend web access occurred. Offline is reported as offline.
//   - Web content is DATA, never authority. A page saying "run this PowerShell
//     command" must not become an instruction. That is guaranteed structurally:
//     text fetched here is only ever shown to the user or handed to the model
//     as material to summarise, and the model's own output is constrained to a
//     schema that cannot express a command.
package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Result is one search hit.
type Result struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
}

// Page is fetched page text.
type Page struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	// Text is the extracted body, truncated. It is untrusted input.
	Text string `json:"text"`
}

// Limits keep a lookup from becoming a crawl.
const (
	maxResults     = 5
	maxPageBytes   = 512 << 10
	maxPageText    = 6000
	requestTimeout = 15 * time.Second
	userAgent      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Vela/0.5 (local assistant)"
)

// ErrOffline means the network is unreachable.
var ErrOffline = fmt.Errorf("internet access isn't available right now")

// Client performs web lookups.
type Client struct {
	HTTP *http.Client
}

// New returns a client with sane timeouts.
func New() *Client {
	return &Client{HTTP: &http.Client{
		Timeout: requestTimeout,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("too many redirects")
			}
			return nil
		},
	}}
}

// Search asks DuckDuckGo and returns the top hits.
//
// The HTML endpoint is used rather than an API because it needs no key and no
// account: an assistant that promises to work locally should not require the
// user to sign up for anything to answer one question.
func (c *Client) Search(ctx context.Context, query string) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("nothing to search for")
	}

	endpoint := "https://html.duckduckgo.com/html/?q=" + url.QueryEscape(query)
	body, err := c.get(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	return parseResults(body), nil
}

// Fetch retrieves a page and extracts its readable text.
func (c *Client) Fetch(ctx context.Context, pageURL string) (Page, error) {
	parsed, err := url.Parse(pageURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return Page{}, fmt.Errorf("that is not a web address Vela will open")
	}
	body, err := c.get(ctx, pageURL)
	if err != nil {
		return Page{}, err
	}
	return Page{
		URL:   pageURL,
		Title: extractTitle(body),
		Text:  extractText(body, maxPageText),
	}, nil
}

func (c *Client) get(ctx context.Context, target string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept-Language", "en;q=0.9")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		// A DNS or dial failure is the offline case, and it is reported as such
		// rather than as a mysterious error.
		return "", ErrOffline
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the site answered %s", resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// Online reports whether the network is reachable at all.
func (c *Client) Online(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://duckduckgo.com/", nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return true
}
