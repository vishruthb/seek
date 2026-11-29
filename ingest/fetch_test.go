package ingest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// localFetcher reaches httptest servers on loopback.
func localFetcher(respectRobots bool) *Fetcher {
	f := NewFetcher("seek/test")
	f.AllowPrivate = true
	f.RespectRobots = respectRobots
	return f
}

func TestParseRobotsPicksMostSpecificGroup(t *testing.T) {
	body := []byte(`# comment line
User-agent: *
Disallow: /private
Disallow: /tmp/   # trailing comment
Allow: /private/press

User-agent: otherbot
User-agent: seek
Disallow: /only-for-named

Sitemap: https://example.com/sitemap.xml
`)
	named := parseRobots(body, "seek/1.3.0")
	if len(named) != 1 || named[0].pattern != "/only-for-named" || named[0].allow {
		t.Fatalf("named group rules = %+v", named)
	}

	wildcard := parseRobots(body, "curl/8.0")
	if len(wildcard) != 3 {
		t.Fatalf("wildcard rules = %+v", wildcard)
	}
	if wildcard[1].pattern != "/tmp/" {
		t.Errorf("inline comment not stripped: %q", wildcard[1].pattern)
	}
	if !wildcard[2].allow || wildcard[2].pattern != "/private/press" {
		t.Errorf("allow rule = %+v", wildcard[2])
	}
}

func TestParseRobotsEmptyDisallowAllowsEverything(t *testing.T) {
	rules := parseRobots([]byte("User-agent: *\nDisallow:\n"), "seek")
	if len(rules) != 0 {
		t.Fatalf("empty Disallow must add no rule, got %+v", rules)
	}
	if !robotsPathAllowed(rules, "/anything") {
		t.Fatal("no rules means allowed")
	}
}

func TestRobotsPathAllowed(t *testing.T) {
	rules := []robotsRule{
		{allow: false, pattern: "/private"},
		{allow: true, pattern: "/private/press"},
		{allow: false, pattern: "/drafts/"},
		{allow: true, pattern: "/drafts/"},
	}
	cases := map[string]bool{
		"/":                    true,
		"/public/page":         true,
		"/private":             false,
		"/private/notes":       false,
		"/private/press/2024":  true, // longest match wins
		"/drafts/post":         true, // allow wins a tie
		"/privateer":           false,
		"/something/private":   true,
		"/private/press":       true,
		"/private/pres":        false,
		"/private/press?x=1":   true,
		"/drafts":              true,
		"/drafts/a/b?q=robots": true,
	}
	for path, want := range cases {
		if got := robotsPathAllowed(rules, path); got != want {
			t.Errorf("robotsPathAllowed(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestRobotsMatchWildcards(t *testing.T) {
	cases := []struct {
		pattern, path string
		want          bool
	}{
		{"/", "/anything", true},
		{"/a", "/b", false},
		{"/*.pdf", "/files/report.pdf", true},
		{"/*.pdf", "/files/report.pdf?download=1", true},
		{"/*.pdf$", "/files/report.pdf", true},
		{"/*.pdf$", "/files/report.pdf?download=1", false},
		{"/search*", "/search?q=x", true},
		{"/a/*/c", "/a/b/c", true},
		{"/a/*/c", "/a/b/d", false},
		{"/a/*/c$", "/a/b/c/d", false},
		{"/a/*/c$", "/a/x/y/c", true},
		{"/exact$", "/exact", true},
		{"/exact$", "/exact/more", false},
		{"/*?*session=", "/page?session=abc", true},
		{"/*?*session=", "/page?other=1", false},
	}
	for _, tc := range cases {
		if got := robotsMatch(tc.pattern, tc.path); got != tc.want {
			t.Errorf("robotsMatch(%q, %q) = %v, want %v", tc.pattern, tc.path, got, tc.want)
		}
	}
}

func TestFetcherBlocksPrivateTargets(t *testing.T) {
	f := NewFetcher("seek/test")
	f.RespectRobots = false
	ctx := testContext(t)

	for _, target := range []string{
		"http://127.0.0.1:9/",
		"http://[::1]:9/",
		"http://10.0.0.5/",
		"http://192.168.1.1/admin",
		"http://169.254.169.254/latest/meta-data/",
		"http://0.0.0.0/",
		"http://localhost:8080/",
		"http://intranet/wiki",
		"http://printer.local/",
		"http://db.internal/",
		"http://app.localhost/",
	} {
		if _, err := f.Get(ctx, target); err == nil || !strings.Contains(err.Error(), "blocked") {
			t.Errorf("Get(%q) error = %v, want a blocked error", target, err)
		}
		if _, err := f.GetJSON(ctx, target); err == nil || !strings.Contains(err.Error(), "blocked") {
			t.Errorf("GetJSON(%q) error = %v, want a blocked error", target, err)
		}
	}
}

func TestFetcherRejectsBadURLs(t *testing.T) {
	f := localFetcher(false)
	ctx := testContext(t)
	for target, want := range map[string]string{
		"ftp://example.com/file":         "unsupported URL scheme",
		"https://user:pw@example.com/":   "embedded credentials",
		"file:///etc/passwd":             "unsupported URL scheme",
		"https:///nohost":                "no host",
		"gopher://example.com":           "unsupported URL scheme",
		"http://exa mple.com/with space": "invalid URL",
	} {
		_, err := f.Get(ctx, target)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Get(%q) error = %v, want it to mention %q", target, err, want)
		}
	}
}

func TestFetcherHonoursRobots(t *testing.T) {
	var privateHits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("User-agent: *\nDisallow: /private\n"))
	})
	mux.HandleFunc("/private/", func(w http.ResponseWriter, r *http.Request) {
		privateHits.Add(1)
		w.Write([]byte("secret"))
	})
	mux.HandleFunc("/public", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != "seek/test" {
			t.Errorf("user agent = %q", got)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte("<html><body>ok</body></html>"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	f := localFetcher(true)
	ctx := testContext(t)

	if _, err := f.Get(ctx, srv.URL+"/private/page"); err == nil || !strings.Contains(err.Error(), "robots.txt disallows") {
		t.Fatalf("want robots refusal, got %v", err)
	}
	if privateHits.Load() != 0 {
		t.Fatal("a disallowed path must not be requested")
	}
	page, err := f.Get(ctx, srv.URL+"/public")
	if err != nil {
		t.Fatal(err)
	}
	if page.ContentType != "text/html" || string(page.Body) != "<html><body>ok</body></html>" {
		t.Errorf("page = %q %q", page.ContentType, page.Body)
	}
}

func TestFetcherRobotsServerErrorMeansStayAway(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hello")) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	if _, err := localFetcher(true).Get(testContext(t), srv.URL+"/page"); err == nil || !strings.Contains(err.Error(), "robots.txt") {
		t.Fatalf("a failing robots.txt should block fetching, got %v", err)
	}
}

func TestFetcherMissingRobotsAllows(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("hello"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	page, err := localFetcher(true).Get(testContext(t), srv.URL+"/page")
	if err != nil {
		t.Fatalf("404 robots.txt means no restrictions, got %v", err)
	}
	if string(page.Body) != "hello" {
		t.Errorf("body = %q", page.Body)
	}
}

func TestFetcherStatusAndContentTypeErrors(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/missing", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.HandleFunc("/image", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte{0x89, 'P', 'N', 'G'})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	f := localFetcher(false)
	ctx := testContext(t)

	_, err := f.Get(ctx, srv.URL+"/missing")
	var status *StatusError
	if !errors.As(err, &status) || status.Code != http.StatusNotFound {
		t.Fatalf("want StatusError 404, got %v", err)
	}
	if _, err := f.Get(ctx, srv.URL+"/image"); err == nil || !strings.Contains(err.Error(), "unsupported content type") {
		t.Fatalf("want content type error, got %v", err)
	}
}

func TestFetcherDecodesCharsetAndCapsSize(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/latin1", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=iso-8859-1")
		w.Write([]byte{'c', 'a', 'f', 0xE9}) // "café" in Latin-1
	})
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte(strings.Repeat("a", 5000)))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	f := localFetcher(false)
	f.MaxBytes = 1000
	ctx := testContext(t)

	page, err := f.Get(ctx, srv.URL+"/latin1")
	if err != nil {
		t.Fatal(err)
	}
	if string(page.Body) != "café" {
		t.Errorf("latin-1 body not decoded to UTF-8: %q", page.Body)
	}
	page, err = f.Get(ctx, srv.URL+"/big")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Body) != 1000 {
		t.Errorf("body length = %d, want the 1000 byte cap", len(page.Body))
	}
}

func TestFetcherReportsFinalURLAfterRedirect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/old", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/new", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/new", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("moved here"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	page, err := localFetcher(false).Get(testContext(t), srv.URL+"/old")
	if err != nil {
		t.Fatal(err)
	}
	if page.URL != srv.URL+"/new" {
		t.Errorf("final URL = %q", page.URL)
	}
}

func TestFetcherSpacesRequestsPerHost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("ok"))
	}))
	defer srv.Close()

	f := localFetcher(false)
	ctx := testContext(t)
	start := time.Now()
	for i := 0; i < 2; i++ {
		if _, err := f.Get(ctx, srv.URL+"/"); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(start); elapsed < hostInterval-20*time.Millisecond {
		t.Errorf("two requests to one host took %s, want at least %s", elapsed, hostInterval)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.Get(cancelled, srv.URL+"/"); err == nil {
		t.Error("a cancelled context should abort the politeness wait")
	}
}
