package partnership

import (
	"context"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// FetchedSource is one public page the operator pointed the engine at. The
// engine does not crawl the web on its own: sources are explicit, attributed
// and limited, and private network addresses are refused.
type FetchedSource struct {
	URL         string    `json:"url"`
	Title       string    `json:"title,omitempty"`
	Description string    `json:"description,omitempty"`
	Excerpt     string    `json:"excerpt,omitempty"`
	Bytes       int       `json:"bytes"`
	RetrievedAt time.Time `json:"retrieved_at"`
}

// Fetcher retrieves operator-supplied public pages with SSRF protection.
type Fetcher struct {
	client       *http.Client
	allowPrivate bool
	maxBytes     int64
	userAgent    string
}

// NewFetcher returns a fetcher that refuses private and loopback destinations.
func NewFetcher() *Fetcher {
	return NewFetcherWithClient(&http.Client{Timeout: 15 * time.Second}, false)
}

// NewFetcherWithClient allows tests to point at a local server.
func NewFetcherWithClient(client *http.Client, allowPrivate bool) *Fetcher {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &Fetcher{
		client:       client,
		allowPrivate: allowPrivate,
		maxBytes:     512 << 10,
		userAgent:    "ISI-Partnership-Research/1.0 (operator-authorized source review)",
	}
}

var (
	titlePattern       = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	descriptionPattern = regexp.MustCompile(`(?is)<meta[^>]+name=["']description["'][^>]*content=["']([^"']*)["']`)
	invisiblePattern   = regexp.MustCompile(`(?is)<(script|style|noscript|svg)[^>]*>.*?</(script|style|noscript|svg)>`)
	tagPattern         = regexp.MustCompile(`(?s)<[^>]+>`)
	spacePattern       = regexp.MustCompile(`\s+`)
)

func (f *Fetcher) validate(rawURL string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("%w: %q is not an absolute URL", ErrInvalidRequest, rawURL)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("%w: source scheme %q is not supported", ErrInvalidRequest, parsed.Scheme)
	}
	if parsed.User != nil {
		return nil, fmt.Errorf("%w: sources must not embed credentials", ErrInvalidRequest)
	}
	if f.allowPrivate {
		return parsed, nil
	}
	host := parsed.Hostname()
	addresses, err := net.LookupIP(host)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot resolve %s: %v", ErrInvalidRequest, host, err)
	}
	for _, address := range addresses {
		if address.IsLoopback() || address.IsPrivate() || address.IsLinkLocalUnicast() ||
			address.IsLinkLocalMulticast() || address.IsUnspecified() || address.IsMulticast() {
			return nil, fmt.Errorf("%w: refusing to fetch private address %s (%s)", ErrInvalidRequest, address, host)
		}
	}
	return parsed, nil
}

// Fetch retrieves one page and extracts its title, description and visible text.
func (f *Fetcher) Fetch(ctx context.Context, rawURL string) (FetchedSource, error) {
	validated, err := f.validate(rawURL)
	if err != nil {
		return FetchedSource{}, err
	}
	client := *f.client
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return fmt.Errorf("%w: too many redirects", ErrInvalidRequest)
		}
		_, checkErr := f.validate(req.URL.String())
		return checkErr
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, validated.String(), nil)
	if err != nil {
		return FetchedSource{}, fmt.Errorf("%w: build source request: %v", ErrInvalidRequest, err)
	}
	req.Header.Set("User-Agent", f.userAgent)
	req.Header.Set("Accept", "text/html,text/plain;q=0.9")

	resp, err := client.Do(req)
	if err != nil {
		return FetchedSource{}, fmt.Errorf("%w: source unreachable: %v", ErrProviderFailed, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return FetchedSource{}, fmt.Errorf("%w: source returned HTTP %d", ErrProviderFailed, resp.StatusCode)
	}
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if contentType != "" && !strings.Contains(contentType, "text/") && !strings.Contains(contentType, "html") && !strings.Contains(contentType, "json") {
		return FetchedSource{}, fmt.Errorf("%w: source content type %q is not text", ErrInvalidRequest, contentType)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, f.maxBytes))
	if err != nil {
		return FetchedSource{}, fmt.Errorf("%w: read source: %v", ErrProviderFailed, err)
	}

	source := FetchedSource{URL: validated.String(), Bytes: len(raw), RetrievedAt: time.Now().UTC()}
	text := string(raw)
	if match := titlePattern.FindStringSubmatch(text); len(match) == 2 {
		source.Title = cleanText(match[1])
	}
	if match := descriptionPattern.FindStringSubmatch(text); len(match) == 2 {
		source.Description = cleanText(match[1])
	}
	source.Excerpt = cleanText(text)
	if len(source.Excerpt) > 4000 {
		source.Excerpt = source.Excerpt[:4000]
	}
	return source, nil
}

func cleanText(input string) string {
	input = invisiblePattern.ReplaceAllString(input, " ")
	input = tagPattern.ReplaceAllString(input, " ")
	input = html.UnescapeString(input)
	return strings.TrimSpace(spacePattern.ReplaceAllString(input, " "))
}
