package ingest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"seek/corpus"
)

func openStore(t *testing.T) *corpus.Store {
	t.Helper()
	store, err := corpus.Open(filepath.Join(t.TempDir(), "corpus.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func articleHTML(title, lead string) string {
	return fmt.Sprintf(`<!doctype html><html><head><title>%s</title>
<link rel="alternate" type="application/atom+xml" href="/atom.xml"></head><body><article>
<h1>%s</h1>
<p>%s This opening paragraph carries enough ordinary prose for the extractor to treat the page as a real article.</p>
<p>The second paragraph adds a qualification: none of this applies once the team grows past a few dozen engineers.</p>
</article></body></html>`, title, title, lead)
}

func serveHTML(body string, hits *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(body))
	}
}

func newIngester(t *testing.T) (*Ingester, *corpus.Store) {
	t.Helper()
	store := openStore(t)
	return &Ingester{Store: store, Fetcher: localFetcher(false)}, store
}

func TestPullPage(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/post", serveHTML(articleHTML("Staying Small", "We kept one service for six years."), nil))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	in, store := newIngester(t)
	ctx := testContext(t)

	var reported []DocResult
	result, err := in.Pull(ctx, srv.URL+"/post?utm_campaign=x", PullOptions{Progress: func(doc DocResult) { reported = append(reported, doc) }})
	if err != nil {
		t.Fatal(err)
	}
	if result.Kind != corpus.SourcePage || result.Title != "Staying Small" {
		t.Errorf("result = %+v", result)
	}
	if result.URL != srv.URL+"/post" {
		t.Errorf("tracking parameters should be stripped from the source URL: %q", result.URL)
	}
	if result.FeedHint != srv.URL+"/atom.xml" {
		t.Errorf("feed hint = %q", result.FeedHint)
	}
	added, updated, unchanged, failed, passages := result.Counts()
	if added != 1 || updated != 0 || unchanged != 0 || failed != 0 || passages != 2 {
		t.Errorf("counts = %d %d %d %d %d", added, updated, unchanged, failed, passages)
	}
	if len(reported) != 1 || !reported[0].Created {
		t.Errorf("progress = %+v", reported)
	}
	if ids := result.DocIDs(); len(ids) != 1 || ids[0] == 0 {
		t.Errorf("doc ids = %v", ids)
	}

	sources, err := store.Sources()
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 || sources[0].Kind != corpus.SourcePage || sources[0].Documents != 1 || sources[0].Passages != 2 {
		t.Fatalf("sources = %+v", sources)
	}
	hits, err := store.SearchLexical(`"qualification"`, 5)
	if err != nil || len(hits) != 1 {
		t.Fatalf("pulled text should be searchable: %v %v", hits, err)
	}

	// Pulling the same page again changes nothing.
	again, err := in.Pull(ctx, srv.URL+"/post", PullOptions{})
	if err != nil {
		t.Fatal(err)
	}
	added, updated, unchanged, failed, _ = again.Counts()
	if added != 0 || updated != 0 || unchanged != 1 || failed != 0 {
		t.Errorf("second pull counts = %d %d %d %d", added, updated, unchanged, failed)
	}
	if stats, _ := store.Stats(); stats.Documents != 1 || stats.Passages != 2 || stats.Sources != 1 {
		t.Errorf("stats after second pull = %+v", stats)
	}
}

func TestPullPageUpdatesChangedContent(t *testing.T) {
	var version atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/post", func(w http.ResponseWriter, r *http.Request) {
		lead := "The first edition of this post said one thing."
		if version.Load() > 0 {
			lead = "The revised edition of this post says another."
		}
		serveHTML(articleHTML("Edited Post", lead), nil)(w, r)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	in, store := newIngester(t)
	ctx := testContext(t)
	if _, err := in.Pull(ctx, srv.URL+"/post", PullOptions{}); err != nil {
		t.Fatal(err)
	}
	version.Store(1)
	result, err := in.Pull(ctx, srv.URL+"/post", PullOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, updated, _, _, _ := result.Counts(); updated != 1 {
		t.Fatalf("changed content should count as updated: %+v", result.Docs)
	}
	if hits, _ := store.SearchLexical(`"first" AND "edition"`, 5); len(hits) != 0 {
		t.Errorf("stale passages still searchable: %+v", hits)
	}
	if hits, _ := store.SearchLexical(`"revised"`, 5); len(hits) != 1 {
		t.Errorf("new passages not searchable: %+v", hits)
	}
}

func TestPullPageWithoutContentFails(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/app", serveHTML(`<html><body><div id="root"></div></body></html>`, nil))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	in, store := newIngester(t)
	if _, err := in.Pull(testContext(t), srv.URL+"/app", PullOptions{}); err == nil || !strings.Contains(err.Error(), "no readable content") {
		t.Fatalf("want no-content error, got %v", err)
	}
	if sources, _ := store.Sources(); len(sources) != 0 {
		t.Errorf("a failed pull must not leave a source behind: %+v", sources)
	}
}

func TestPullFeed(t *testing.T) {
	var firstHits, secondHits atomic.Int32
	inline := "<p>" + strings.Repeat("This full-text entry explains why the team stayed on a single deployable unit for years. ", 16) + "</p>" +
		"<p>It ends with a caveat about what happens when the organisation grows beyond one room.</p>"

	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/feed.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		fmt.Fprintf(w, `<?xml version="1.0"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/">
<channel><title>Team Blog</title>
<item><title>Inline Entry</title><link>%s/posts/first</link><dc:creator>Ada</dc:creator>
<pubDate>Mon, 02 Jan 2023 15:04:05 +0000</pubDate><content:encoded><![CDATA[%s]]></content:encoded></item>
<item><title>Linked Entry</title><link>%s/posts/second</link><description>Just a teaser.</description></item>
<item><title>Broken Entry</title><description>No link at all.</description></item>
</channel></rss>`, srv.URL, inline, srv.URL)
	})
	mux.HandleFunc("/posts/first", serveHTML(articleHTML("Should Not Be Fetched", "This page must not be requested."), &firstHits))
	mux.HandleFunc("/posts/second", serveHTML(articleHTML("Page Title", "The linked entry had to be fetched from the site."), &secondHits))
	srv = httptest.NewServer(mux)
	defer srv.Close()

	in, store := newIngester(t)
	ctx := testContext(t)
	result, err := in.Pull(ctx, srv.URL+"/feed.xml", PullOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Kind != corpus.SourceFeed || result.Title != "Team Blog" {
		t.Errorf("result = %q %q", result.Kind, result.Title)
	}
	added, _, _, failed, _ := result.Counts()
	if added != 2 || failed != 1 {
		t.Fatalf("counts: added=%d failed=%d docs=%+v", added, failed, result.Docs)
	}
	if firstHits.Load() != 0 {
		t.Errorf("a full-text entry should not hit the site, got %d requests", firstHits.Load())
	}
	if secondHits.Load() != 1 {
		t.Errorf("a teaser entry should be fetched once, got %d requests", secondHits.Load())
	}

	docs, err := store.RecentDocuments(0, 10)
	if err != nil {
		t.Fatal(err)
	}
	byURL := map[string]*corpus.Document{}
	for _, doc := range docs {
		byURL[doc.URL] = doc
	}
	first := byURL[srv.URL+"/posts/first"]
	if first == nil {
		t.Fatalf("inline entry not stored under its link: %v", byURL)
	}
	if first.Title != "Inline Entry" || first.Author != "Ada" || first.PublishedAt.Format("2006-01-02") != "2023-01-02" {
		t.Errorf("inline entry metadata = %+v", first)
	}
	second := byURL[srv.URL+"/posts/second"]
	if second == nil || second.Title != "Linked Entry" {
		t.Errorf("the feed's title should win for a fetched entry: %+v", second)
	}

	sources, _ := store.Sources()
	if len(sources) != 1 || sources[0].Kind != corpus.SourceFeed || sources[0].Title != "Team Blog" || sources[0].Documents != 2 {
		t.Errorf("sources = %+v", sources)
	}

	// A second pull finds nothing new.
	again, err := in.Pull(ctx, srv.URL+"/feed.xml", PullOptions{})
	if err != nil {
		t.Fatal(err)
	}
	added, updated, unchanged, _, _ := again.Counts()
	if added != 0 || updated != 0 || unchanged != 2 {
		t.Errorf("second pull: added=%d updated=%d unchanged=%d", added, updated, unchanged)
	}
}

func TestPullFeedLimit(t *testing.T) {
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/feed.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/atom+xml")
		fmt.Fprint(w, `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><title>Many</title>`)
		for i := 0; i < 5; i++ {
			fmt.Fprintf(w, `<entry><title>Entry %d</title><link href="%s/p/%d"/><content type="html">%s</content></entry>`, i, srv.URL, i,
				strings.Repeat(fmt.Sprintf("&lt;p&gt;Entry %d has its own distinct body text that is long enough to be read inline from the feed.&lt;/p&gt;", i), 16))
		}
		fmt.Fprint(w, `</feed>`)
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	in, _ := newIngester(t)
	result, err := in.Pull(testContext(t), srv.URL+"/feed.xml", PullOptions{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Docs) != 2 {
		t.Fatalf("limit not applied: %d docs", len(result.Docs))
	}
}

func TestPullSitemap(t *testing.T) {
	var srv *httptest.Server
	var oldHits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprintf(w, `<?xml version="1.0"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
<url><loc>%s/old</loc><lastmod>2019-01-01</lastmod></url>
<url><loc>%s/new</loc><lastmod>2024-01-01</lastmod></url>
<url><loc>%s/missing</loc><lastmod>2023-01-01</lastmod></url>
</urlset>`, srv.URL, srv.URL, srv.URL)
	})
	mux.HandleFunc("/old", serveHTML(articleHTML("Old Page", "This is the oldest page on the site."), &oldHits))
	mux.HandleFunc("/new", serveHTML(articleHTML("New Page", "This is the newest page on the site."), nil))
	srv = httptest.NewServer(mux)
	defer srv.Close()

	in, store := newIngester(t)
	result, err := in.Pull(testContext(t), srv.URL+"/sitemap.xml", PullOptions{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if result.Kind != corpus.SourceSitemap {
		t.Errorf("kind = %q", result.Kind)
	}
	added, _, _, failed, _ := result.Counts()
	if added != 1 || failed != 1 || len(result.Docs) != 2 {
		t.Fatalf("limit 2 should take the two newest (one of which 404s): %+v", result.Docs)
	}
	if oldHits.Load() != 0 {
		t.Error("the oldest page is beyond the limit and should not be fetched")
	}
	for _, doc := range result.Docs {
		if strings.HasSuffix(doc.URL, "/missing") && doc.Err == nil {
			t.Error("a 404 page should be reported as failed")
		}
	}
	sources, _ := store.Sources()
	if len(sources) != 1 || sources[0].Kind != corpus.SourceSitemap || sources[0].Documents != 1 {
		t.Errorf("sources = %+v", sources)
	}
}

func TestPullEmptySitemapFails(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprint(w, `<?xml version="1.0"?><urlset></urlset>`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	in, store := newIngester(t)
	if _, err := in.Pull(testContext(t), srv.URL+"/sitemap.xml", PullOptions{}); err == nil {
		t.Fatal("an empty sitemap should be an error")
	}
	if sources, _ := store.Sources(); len(sources) != 0 {
		t.Errorf("no source should be registered: %+v", sources)
	}
}

func TestPullRejectsBadReference(t *testing.T) {
	in, _ := newIngester(t)
	if _, err := in.Pull(testContext(t), "ftp://example.com/x", PullOptions{}); err == nil {
		t.Fatal("unsupported scheme should fail")
	}
	if _, err := in.Pull(testContext(t), "   ", PullOptions{}); err == nil {
		t.Fatal("empty reference should fail")
	}
}

func TestIngestURLsSkipsFreshDocuments(t *testing.T) {
	var hits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/a", serveHTML(articleHTML("Page A", "Page A is about caching."), &hits))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	in, store := newIngester(t)
	ctx := testContext(t)
	sourceID, err := store.DiscoveredSource()
	if err != nil {
		t.Fatal(err)
	}

	first := in.IngestURLs(ctx, sourceID, []string{srv.URL + "/a", "not a url at all ::"}, DiscoverFreshness(), nil)
	if len(first) != 2 {
		t.Fatalf("results should stay aligned with the input: %+v", first)
	}
	if first[0].Err != nil || !first[0].Created || first[0].Passages != 2 {
		t.Errorf("first result = %+v", first[0])
	}
	if first[1].Err == nil {
		t.Errorf("a malformed URL should fail on its own: %+v", first[1])
	}

	second := in.IngestURLs(ctx, sourceID, []string{srv.URL + "/a#section"}, DiscoverFreshness(), nil)
	if second[0].Err != nil || second[0].Created || second[0].Changed {
		t.Errorf("fresh document should be reported unchanged: %+v", second[0])
	}
	if hits.Load() != 1 {
		t.Errorf("a fresh document should not be re-fetched, got %d requests", hits.Load())
	}

	// maxAge 0 always refetches.
	in.IngestURLs(ctx, sourceID, []string{srv.URL + "/a"}, 0, nil)
	if hits.Load() != 2 {
		t.Errorf("maxAge 0 should refetch, got %d requests", hits.Load())
	}
}

func TestRunParallelKeepsOrderAndStopsOnCancel(t *testing.T) {
	ctx := testContext(t)
	results := runParallel(ctx, 3, 10, func(idx int) DocResult { return DocResult{Passages: idx} })
	for idx, result := range results {
		if result.Passages != idx {
			t.Fatalf("results out of order: %+v", results)
		}
	}
	if got := runParallel(ctx, 0, 0, nil); len(got) != 0 {
		t.Errorf("zero jobs = %+v", got)
	}
}
