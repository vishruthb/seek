// Package ingest turns the open web into corpus passages: it fetches pages,
// feeds, sitemaps and discussion threads politely, extracts the readable text
// with its structure intact, and stores it.
package ingest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/net/html/charset"
)

const (
	defaultMaxBytes = 4 << 20
	// API responses (a long discussion thread, for one) are larger than
	// pages and are cut off at a higher limit.
	maxJSONBytes        = 16 << 20
	defaultFetchTimeout = 20 * time.Second
	hostInterval        = 250 * time.Millisecond
	maxRedirects        = 5
)

var trackingParams = map[string]bool{
	"fbclid": true, "gclid": true, "mc_cid": true, "mc_eid": true, "igshid": true,
	"ref_src": true, "ref_url": true, "source": true, "_hsenc": true, "_hsmi": true,
}

// Page is a fetched resource, decoded to UTF-8.
type Page struct {
	URL         string
	ContentType string
	Body        []byte
}

// Fetcher is seek's HTTP client for third-party content. It identifies
// itself, honours robots.txt, spaces out requests per host, caps response
// size and refuses private network targets unless told otherwise.
type Fetcher struct {
	UserAgent     string
	AllowPrivate  bool
	RespectRobots bool
	MaxBytes      int64

	client *http.Client
	robots robotsCache

	hostMu   sync.Mutex
	lastSeen map[string]time.Time
}

func NewFetcher(userAgent string) *Fetcher {
	f := &Fetcher{
		UserAgent:     strings.TrimSpace(userAgent),
		RespectRobots: true,
		MaxBytes:      defaultMaxBytes,
		lastSeen:      map[string]time.Time{},
	}
	if f.UserAgent == "" {
		f.UserAgent = "seek"
	}

	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if !proxyConfigured() {
		// With a direct connection the dialled address is the real target,
		// so this check also defeats DNS rebinding. Behind a proxy the
		// address is the proxy's and only the name checks apply.
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			if f.AllowPrivate {
				return nil
			}
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			if ip := net.ParseIP(host); ip != nil && isPrivateIP(ip) {
				return fmt.Errorf("blocked private network address %s", host)
			}
			return nil
		}
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = dialer.DialContext
	transport.TLSHandshakeTimeout = 10 * time.Second
	transport.ResponseHeaderTimeout = 15 * time.Second
	transport.MaxIdleConnsPerHost = 4

	f.client = &http.Client{
		Transport: transport,
		Timeout:   defaultFetchTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			return f.checkTarget(req.URL)
		},
	}
	return f
}

func proxyConfigured() bool {
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if strings.TrimSpace(os.Getenv(key)) != "" {
			return true
		}
	}
	return false
}

func isPrivateIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast()
}

func (f *Fetcher) checkTarget(u *url.URL) error {
	if u == nil {
		return errors.New("missing URL")
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	if u.User != nil {
		return errors.New("blocked URL with embedded credentials")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return errors.New("URL has no host")
	}
	if f.AllowPrivate {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil {
		if isPrivateIP(ip) {
			return fmt.Errorf("blocked private network address %s", host)
		}
		return nil
	}
	if host == "localhost" || !strings.Contains(host, ".") {
		return fmt.Errorf("blocked local host %q", host)
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".lan", ".home.arpa", ".intranet"} {
		if strings.HasSuffix(host, suffix) {
			return fmt.Errorf("blocked local host %q", host)
		}
	}
	return nil
}

// NormalizeURL canonicalises a URL for use as a document key: lowercase
// scheme and host, no fragment, no tracking parameters.
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("URL is empty")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid URL %q: %w", raw, err)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	if u.Hostname() == "" {
		return "", fmt.Errorf("invalid URL %q: missing host", raw)
	}
	u.Host = strings.ToLower(u.Host)
	u.Host = strings.TrimSuffix(strings.TrimSuffix(u.Host, ":443"), ":80")
	u.Fragment = ""
	u.RawFragment = ""
	if u.Path == "" {
		u.Path = "/"
	}
	if u.RawQuery != "" {
		query := u.Query()
		for key := range query {
			lower := strings.ToLower(key)
			if strings.HasPrefix(lower, "utm_") || trackingParams[lower] {
				query.Del(key)
			}
		}
		u.RawQuery = query.Encode()
	}
	return u.String(), nil
}

// Get fetches a URL and returns its body decoded to UTF-8.
func (f *Fetcher) Get(ctx context.Context, rawURL string) (*Page, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if err := f.checkTarget(u); err != nil {
		return nil, err
	}
	if f.RespectRobots && !f.robotsAllow(ctx, u) {
		return nil, fmt.Errorf("robots.txt disallows fetching %s", u.Host+u.Path)
	}
	return f.get(ctx, u, "text/html,application/xhtml+xml,application/xml;q=0.9,text/plain;q=0.8,*/*;q=0.5", f.MaxBytes)
}

// GetJSON fetches an API endpoint. APIs are meant for programs, so robots.txt
// does not apply.
func (f *Fetcher) GetJSON(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if err := f.checkTarget(u); err != nil {
		return nil, err
	}
	page, err := f.get(ctx, u, "application/json", maxJSONBytes)
	if err != nil {
		return nil, err
	}
	return page.Body, nil
}

func (f *Fetcher) get(ctx context.Context, u *url.URL, accept string, limit int64) (*Page, error) {
	if err := f.waitForHost(ctx, u.Host); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", f.UserAgent)
	req.Header.Set("Accept", accept)
	req.Header.Set("Accept-Language", "en;q=0.9,*;q=0.5")

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &StatusError{URL: u.String(), Code: resp.StatusCode}
	}

	contentType := resp.Header.Get("Content-Type")
	mediaType, _, _ := mime.ParseMediaType(contentType)
	if mediaType != "" && !readableMediaType(mediaType) {
		return nil, fmt.Errorf("unsupported content type %q", mediaType)
	}

	if limit <= 0 {
		limit = defaultMaxBytes
	}
	limited := io.LimitReader(resp.Body, limit)
	var reader io.Reader = limited
	if !strings.Contains(mediaType, "json") {
		if decoded, err := charset.NewReader(limited, contentType); err == nil {
			reader = decoded
		}
	}
	body, err := io.ReadAll(reader)
	if err != nil && len(body) == 0 {
		return nil, err
	}
	return &Page{URL: resp.Request.URL.String(), ContentType: mediaType, Body: body}, nil
}

func readableMediaType(mediaType string) bool {
	switch {
	case strings.HasPrefix(mediaType, "text/"):
		return true
	case strings.HasSuffix(mediaType, "+xml"), strings.HasSuffix(mediaType, "/xml"):
		return true
	case strings.HasSuffix(mediaType, "/json"), strings.HasSuffix(mediaType, "+json"):
		return true
	}
	return false
}

func (f *Fetcher) waitForHost(ctx context.Context, host string) error {
	f.hostMu.Lock()
	now := time.Now()
	next := f.lastSeen[host].Add(hostInterval)
	if next.Before(now) {
		next = now
	}
	f.lastSeen[host] = next
	f.hostMu.Unlock()

	wait := time.Until(next)
	if wait <= 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// StatusError is a non-2xx HTTP response.
type StatusError struct {
	URL  string
	Code int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("HTTP %d from %s", e.Code, e.URL)
}
