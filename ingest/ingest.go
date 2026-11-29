package ingest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"seek/corpus"
)

const (
	defaultFeedLimit    = 40
	defaultSitemapLimit = 60
	pullWorkers         = 4
	discoverWorkers     = 6
	feedInlineMinBytes  = 1200
	// Documents fetched more recently than this are not re-fetched while
	// answering a question.
	discoverFreshness = 7 * 24 * time.Hour
)

// DocResult is the outcome of storing one document.
type DocResult struct {
	URL      string
	Title    string
	DocID    int64
	Passages int
	Created  bool
	Changed  bool
	Err      error
}

// PullResult summarises an explicit pull of a page, feed, sitemap or thread.
type PullResult struct {
	URL      string
	Kind     string
	Title    string
	Docs     []DocResult
	FeedHint string
}

func (r PullResult) Counts() (added, updated, unchanged, failed, passages int) {
	for _, doc := range r.Docs {
		switch {
		case doc.Err != nil:
			failed++
		case doc.Created:
			added++
		case doc.Changed:
			updated++
		default:
			unchanged++
		}
		if doc.Err == nil {
			passages += doc.Passages
		}
	}
	return
}

// DocIDs lists the documents that were stored successfully.
func (r PullResult) DocIDs() []int64 {
	var ids []int64
	for _, doc := range r.Docs {
		if doc.Err == nil && doc.DocID != 0 {
			ids = append(ids, doc.DocID)
		}
	}
	return ids
}

type PullOptions struct {
	// Limit caps how many feed entries or sitemap pages are read (0 = default).
	Limit    int
	Progress func(DocResult)
}

type Ingester struct {
	Store   *corpus.Store
	Fetcher *Fetcher
}

// Pull reads a source the user asked for by name: a page, an RSS/Atom feed,
// a sitemap, or a Hacker News thread ("hn:<id>").
func (in *Ingester) Pull(ctx context.Context, ref string, opts PullOptions) (PullResult, error) {
	if id, ok := HNStoryID(ref); ok {
		return in.pullHN(ctx, id, opts)
	}

	target, err := NormalizeURL(ref)
	if err != nil {
		return PullResult{}, err
	}
	page, err := in.Fetcher.Get(ctx, target)
	if err != nil {
		return PullResult{}, err
	}

	switch SniffKind(page) {
	case "feed":
		return in.pullFeed(ctx, target, page, opts)
	case "sitemap":
		return in.pullSitemap(ctx, target, page, opts)
	}

	result := PullResult{URL: target, Kind: corpus.SourcePage}
	doc, feedHint, err := extractPage(page)
	if err != nil {
		return result, fmt.Errorf("%s: %w", target, err)
	}
	result.FeedHint = feedHint
	result.Title = doc.Title
	sourceID, err := in.Store.EnsureSource(corpus.SourcePage, target, doc.Title)
	if err != nil {
		return result, err
	}
	stored := in.store(sourceID, doc)
	report(opts, stored)
	result.Docs = []DocResult{stored}
	return result, stored.Err
}

func (in *Ingester) pullHN(ctx context.Context, id int64, opts PullOptions) (PullResult, error) {
	result := PullResult{URL: HNThreadURL(id), Kind: corpus.SourcePage}
	thread, linked, err := in.Fetcher.FetchHNThread(ctx, id)
	if err != nil {
		return result, err
	}
	result.Title = thread.Title
	sourceID, err := in.Store.EnsureSource(corpus.SourcePage, result.URL, thread.Title)
	if err != nil {
		return result, err
	}
	stored := in.store(sourceID, thread)
	report(opts, stored)
	result.Docs = append(result.Docs, stored)
	if linked != "" {
		for _, doc := range in.IngestURLs(ctx, sourceID, []string{linked}, 0, opts.Progress) {
			result.Docs = append(result.Docs, doc)
		}
	}
	return result, stored.Err
}

func (in *Ingester) pullFeed(ctx context.Context, target string, page *Page, opts PullOptions) (PullResult, error) {
	result := PullResult{URL: target, Kind: corpus.SourceFeed}
	feed, err := ParseFeed(page.Body, page.URL)
	if err != nil {
		return result, err
	}
	result.Title = feed.Title
	sourceID, err := in.Store.EnsureSource(corpus.SourceFeed, target, feed.Title)
	if err != nil {
		return result, err
	}

	entries := feed.Entries
	if limit := limitOr(opts.Limit, defaultFeedLimit); len(entries) > limit {
		entries = entries[:limit]
	}
	result.Docs = runParallel(ctx, pullWorkers, len(entries), func(idx int) DocResult {
		stored := in.ingestFeedEntry(ctx, sourceID, entries[idx])
		report(opts, stored)
		return stored
	})
	return result, nil
}

func (in *Ingester) ingestFeedEntry(ctx context.Context, sourceID int64, entry FeedEntry) DocResult {
	link, err := NormalizeURL(entry.Link)
	if err != nil {
		return DocResult{URL: entry.Link, Title: entry.Title, Err: errors.New("feed entry has no usable link")}
	}

	// Full-text feeds already contain the post, so the site is not hit again.
	if len(entry.ContentHTML) >= feedInlineMinBytes {
		wrapped := "<html><body><article>" + entry.ContentHTML + "</article></body></html>"
		if doc, _, err := ExtractHTML([]byte(wrapped), link); err == nil {
			doc.URL = link
			applyEntryMeta(&doc, entry)
			return in.store(sourceID, doc)
		}
	}

	page, err := in.Fetcher.Get(ctx, link)
	if err != nil {
		return DocResult{URL: link, Title: entry.Title, Err: err}
	}
	doc, _, err := extractPage(page)
	if err != nil {
		return DocResult{URL: link, Title: entry.Title, Err: err}
	}
	applyEntryMeta(&doc, entry)
	return in.store(sourceID, doc)
}

func applyEntryMeta(doc *corpus.NewDocument, entry FeedEntry) {
	if entry.Title != "" {
		doc.Title = entry.Title
	}
	if doc.Author == "" {
		doc.Author = entry.Author
	}
	if doc.PublishedAt.IsZero() {
		doc.PublishedAt = entry.Published
	}
}

func (in *Ingester) pullSitemap(ctx context.Context, target string, page *Page, opts PullOptions) (PullResult, error) {
	result := PullResult{URL: target, Kind: corpus.SourceSitemap, Title: hostOf(target) + " sitemap"}
	pages, children, err := ParseSitemap(page.Body)
	if err != nil {
		return result, err
	}
	// A sitemap index points at more sitemaps; read a few of them.
	for idx, child := range children {
		if idx >= 3 {
			break
		}
		childPage, err := in.Fetcher.Get(ctx, child)
		if err != nil {
			continue
		}
		more, _, err := ParseSitemap(childPage.Body)
		if err == nil {
			pages = append(pages, more...)
		}
	}
	if len(pages) == 0 {
		return result, errors.New("sitemap lists no pages")
	}

	sourceID, err := in.Store.EnsureSource(corpus.SourceSitemap, target, result.Title)
	if err != nil {
		return result, err
	}
	if limit := limitOr(opts.Limit, defaultSitemapLimit); len(pages) > limit {
		pages = pages[:limit]
	}
	urls := make([]string, len(pages))
	for idx, entry := range pages {
		urls[idx] = entry.Loc
	}
	result.Docs = in.ingest(ctx, sourceID, urls, 0, pullWorkers, opts.Progress)
	return result, nil
}

// IngestURLs fetches and stores pages concurrently. Pages already in the
// corpus and fetched within maxAge are reported as unchanged without a
// network request. Used when seek reads the web on its own.
func (in *Ingester) IngestURLs(ctx context.Context, sourceID int64, urls []string, maxAge time.Duration, progress func(DocResult)) []DocResult {
	return in.ingest(ctx, sourceID, urls, maxAge, discoverWorkers, progress)
}

func (in *Ingester) ingest(ctx context.Context, sourceID int64, urls []string, maxAge time.Duration, workers int, progress func(DocResult)) []DocResult {
	return runParallel(ctx, workers, len(urls), func(idx int) DocResult {
		result := in.ingestURL(ctx, sourceID, urls[idx], maxAge)
		if progress != nil {
			progress(result)
		}
		return result
	})
}

func (in *Ingester) ingestURL(ctx context.Context, sourceID int64, raw string, maxAge time.Duration) DocResult {
	target, err := NormalizeURL(raw)
	if err != nil {
		return DocResult{URL: raw, Err: err}
	}
	if maxAge > 0 {
		if ok, fetched, err := in.Store.HasDocument(target); err == nil && ok && time.Since(fetched) < maxAge {
			return DocResult{URL: target}
		}
	}
	if id, ok := HNStoryID(target); ok {
		thread, _, err := in.Fetcher.FetchHNThread(ctx, id)
		if err != nil {
			return DocResult{URL: target, Err: err}
		}
		return in.store(sourceID, thread)
	}
	page, err := in.Fetcher.Get(ctx, target)
	if err != nil {
		return DocResult{URL: target, Err: err}
	}
	doc, _, err := extractPage(page)
	if err != nil {
		return DocResult{URL: target, Err: err}
	}
	return in.store(sourceID, doc)
}

// DiscoverFreshness is how long a document read while answering stays fresh.
func DiscoverFreshness() time.Duration { return discoverFreshness }

func extractPage(page *Page) (corpus.NewDocument, string, error) {
	final, err := NormalizeURL(page.URL)
	if err != nil {
		final = page.URL
	}
	switch SniffKind(page) {
	case "html":
		return ExtractHTML(page.Body, final)
	case "text":
		doc, err := ExtractText(page.Body, final)
		return doc, "", err
	}
	return corpus.NewDocument{}, "", errors.New("not a readable page (feed or sitemap)")
}

func (in *Ingester) store(sourceID int64, doc corpus.NewDocument) DocResult {
	stored, err := in.Store.UpsertDocument(sourceID, doc)
	return DocResult{
		URL:      doc.URL,
		Title:    doc.Title,
		DocID:    stored.DocID,
		Passages: stored.Passages,
		Created:  stored.Created,
		Changed:  stored.Changed,
		Err:      err,
	}
}

func report(opts PullOptions, result DocResult) {
	if opts.Progress != nil {
		opts.Progress(result)
	}
}

func limitOr(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

func hostOf(raw string) string {
	if _, rest, ok := strings.Cut(raw, "://"); ok {
		host, _, _ := strings.Cut(rest, "/")
		return strings.TrimPrefix(host, "www.")
	}
	return raw
}

// runParallel runs job(0..n-1) on a bounded pool and keeps results in order.
// Jobs not started before the context ends are reported as cancelled.
func runParallel(ctx context.Context, workers, n int, job func(idx int) DocResult) []DocResult {
	results := make([]DocResult, n)
	if n == 0 {
		return results
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, max(1, workers))
	for idx := 0; idx < n; idx++ {
		select {
		case <-ctx.Done():
			results[idx] = DocResult{Err: ctx.Err()}
			continue
		case slots <- struct{}{}:
		}
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			defer func() { <-slots }()
			results[idx] = job(idx)
		}(idx)
	}
	wg.Wait()
	return results
}
