package web

import (
	"html"
	"net/url"
	"regexp"
	"strings"
)

// The parsing here is deliberately regex-based rather than a full HTML tree.
// Vela needs a title, some links and readable text; pulling in a parser to walk
// a document it will only ever skim is weight for no gain, and the output is
// treated as untrusted text either way.
var (
	titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	// Spelled out rather than using a backreference: Go's regexp engine is RE2,
	// which has no backreferences by design.
	scriptRe = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>` +
		`|<style[^>]*>.*?</style>` +
		`|<noscript[^>]*>.*?</noscript>` +
		`|<svg[^>]*>.*?</svg>` +
		`|<head[^>]*>.*?</head>`)
	tagRe   = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRe = regexp.MustCompile(`[ \t\x{00a0}]+`)
	blankRe = regexp.MustCompile(`\n{3,}`)

	// DuckDuckGo's HTML endpoint marks each hit with these classes.
	resultRe  = regexp.MustCompile(`(?is)<a[^>]*class="result__a"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	snippetRe = regexp.MustCompile(`(?is)<a[^>]*class="result__snippet"[^>]*>(.*?)</a>`)
)

// extractTitle pulls the document title.
func extractTitle(doc string) string {
	m := titleRe.FindStringSubmatch(doc)
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(cleanText(m[1]))
}

// extractText strips markup and returns readable body text, truncated.
func extractText(doc string, limit int) string {
	doc = scriptRe.ReplaceAllString(doc, " ")
	// Block elements become line breaks so sentences do not run together.
	doc = regexp.MustCompile(`(?i)</(p|div|li|tr|h[1-6]|section|article)>`).
		ReplaceAllString(doc, "\n")
	doc = regexp.MustCompile(`(?i)<br[^>]*>`).ReplaceAllString(doc, "\n")
	doc = tagRe.ReplaceAllString(doc, " ")

	text := cleanText(doc)
	if len(text) > limit {
		text = text[:limit]
		// Cut at a word boundary rather than mid-token.
		if i := strings.LastIndexAny(text, " \n"); i > limit-200 {
			text = text[:i]
		}
		text += "…"
	}
	return text
}

func cleanText(s string) string {
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\r", "")
	s = spaceRe.ReplaceAllString(s, " ")

	lines := strings.Split(s, "\n")
	kept := lines[:0]
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			kept = append(kept, trimmed)
		}
	}
	return blankRe.ReplaceAllString(strings.Join(kept, "\n"), "\n\n")
}

// parseResults reads the search hits out of a DuckDuckGo HTML page.
func parseResults(doc string) []Result {
	links := resultRe.FindAllStringSubmatch(doc, maxResults*3)
	snippets := snippetRe.FindAllStringSubmatch(doc, maxResults*3)

	var out []Result
	for i, m := range links {
		if len(out) >= maxResults {
			break
		}
		target := resolveDuckDuckGo(html.UnescapeString(m[1]))
		if target == "" {
			continue
		}
		r := Result{
			Title: strings.TrimSpace(cleanText(m[2])),
			URL:   target,
		}
		if i < len(snippets) {
			r.Snippet = strings.TrimSpace(cleanText(snippets[i][1]))
		}
		if r.Title == "" {
			continue
		}
		out = append(out, r)
	}
	return out
}

// resolveDuckDuckGo unwraps the redirect DuckDuckGo puts around every hit.
//
// The raw href is a tracking link; the real destination sits in its "uddg"
// parameter. Showing the user the redirect instead of the site would be both
// useless and slightly dishonest about where they are being sent.
func resolveDuckDuckGo(href string) string {
	if strings.HasPrefix(href, "//") {
		href = "https:" + href
	}
	parsed, err := url.Parse(href)
	if err != nil {
		return ""
	}
	if target := parsed.Query().Get("uddg"); target != "" {
		if decoded, err := url.QueryUnescape(target); err == nil {
			href = decoded
		} else {
			href = target
		}
	}
	if !strings.HasPrefix(href, "http://") && !strings.HasPrefix(href, "https://") {
		return ""
	}
	return href
}
