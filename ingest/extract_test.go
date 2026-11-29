package ingest

import (
	"errors"
	"strings"
	"testing"

	"seek/corpus"
)

const articleFixture = `<!doctype html>
<html><head>
<title>Why We Left Microservices | Example Blog</title>
<meta property="og:title" content="Why We Left Microservices">
<meta property="og:site_name" content="Example Blog">
<meta name="author" content="Ada Lovelace">
<meta property="article:published_time" content="2021-03-04T10:00:00Z">
<link rel="canonical" href="/posts/microservices?utm_source=newsletter#top">
<link rel="alternate" type="application/rss+xml" href="/feed.xml">
<script>var tracking = "should never be extracted as prose text";</script>
</head>
<body class="has-sidebar">
<nav><a href="/">Home</a> <a href="/about">About the people behind this blog and more</a></nav>
<div class="wrapper">
<article>
<h1>Why We Left Microservices</h1>
<p>We abandoned microservices after two years of trying.<sup><a href="#fn1">1</a></sup> There were only three engineers maintaining the entire product, and that turned out to matter a great deal.</p>
<h2>What went wrong</h2>
<p>Every deploy touched five repositories and needed a coordinated release, because the services shared a schema that nobody owned. In practice we spent more time on plumbing than on the product.</p>
<ul><li>Shared libraries drifted apart.</li><li>Local development needed twelve containers.</li></ul>
<pre><code>docker compose up --build
make test</code></pre>
<blockquote><p>You must be this tall to use microservices, as the saying goes among engineers.</p></blockquote>
<div class="share-buttons"><p>Share this post on social media with all of your friends today.</p></div>
<h2>References</h2>
<p>Fowler, Martin. Microservice Trade-Offs. Published on martinfowler.com in 2015.</p>
</article>
<aside><p>Aside promotional text that should never appear in the passages at all.</p></aside>
</div>
<footer><p>Copyright Example Blog. All rights reserved for everything on this site.</p></footer>
</body></html>`

func passageTexts(doc corpus.NewDocument) []string {
	out := make([]string, len(doc.Passages))
	for idx, passage := range doc.Passages {
		out[idx] = passage.Text
	}
	return out
}

func findPassage(t *testing.T, doc corpus.NewDocument, fragment string) corpus.NewPassage {
	t.Helper()
	for _, passage := range doc.Passages {
		if strings.Contains(passage.Text, fragment) {
			return passage
		}
	}
	t.Fatalf("no passage contains %q in %q", fragment, passageTexts(doc))
	return corpus.NewPassage{}
}

func TestExtractHTMLArticleMetadata(t *testing.T) {
	doc, feed, err := ExtractHTML([]byte(articleFixture), "https://example.com/posts/microservices?utm_source=x")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title != "Why We Left Microservices" {
		t.Errorf("title = %q", doc.Title)
	}
	if doc.Author != "Ada Lovelace" {
		t.Errorf("author = %q", doc.Author)
	}
	if doc.Site != "Example Blog" {
		t.Errorf("site = %q", doc.Site)
	}
	if got := doc.PublishedAt.Format("2006-01-02"); got != "2021-03-04" {
		t.Errorf("published = %q", got)
	}
	if doc.URL != "https://example.com/posts/microservices" {
		t.Errorf("canonical URL = %q", doc.URL)
	}
	if feed != "https://example.com/feed.xml" {
		t.Errorf("feed link = %q", feed)
	}
	if doc.Kind != corpus.DocArticle {
		t.Errorf("kind = %q", doc.Kind)
	}
}

func TestExtractHTMLArticleStructure(t *testing.T) {
	doc, _, err := ExtractHTML([]byte(articleFixture), "https://example.com/posts/microservices")
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(passageTexts(doc), "\n")

	for _, unwanted := range []string{
		"About the people", "Aside promotional", "All rights reserved", "Share this post",
		"tracking", "Fowler, Martin",
	} {
		if strings.Contains(all, unwanted) {
			t.Errorf("chrome or reference text leaked into passages: %q", unwanted)
		}
	}

	intro := findPassage(t, doc, "We abandoned microservices")
	if !strings.Contains(intro.Text, "years of trying. There were only three engineers") {
		t.Errorf("footnote marker not removed cleanly: %q", intro.Text)
	}
	if intro.Kind != corpus.KindPara {
		t.Errorf("intro kind = %q", intro.Kind)
	}
	if intro.Heading != "" {
		t.Errorf("page title should not be a section heading, got %q", intro.Heading)
	}

	body := findPassage(t, doc, "Every deploy touched")
	if body.Heading != "What went wrong" {
		t.Errorf("heading path = %q", body.Heading)
	}

	list := findPassage(t, doc, "Shared libraries drifted apart.")
	if list.Kind != corpus.KindList {
		t.Errorf("list kind = %q", list.Kind)
	}
	if list.Text != "Shared libraries drifted apart.\nLocal development needed twelve containers." {
		t.Errorf("list text = %q", list.Text)
	}

	code := findPassage(t, doc, "docker compose up")
	if code.Kind != corpus.KindCode {
		t.Errorf("code kind = %q", code.Kind)
	}
	if code.Text != "docker compose up --build\nmake test" {
		t.Errorf("code text = %q", code.Text)
	}

	quote := findPassage(t, doc, "You must be this tall")
	if quote.Kind != corpus.KindQuote {
		t.Errorf("blockquote kind = %q", quote.Kind)
	}

	for idx, passage := range doc.Passages {
		if passage.ParentOrdinal != -1 {
			t.Errorf("passage %d has parent ordinal %d", idx, passage.ParentOrdinal)
		}
	}
}

func TestExtractHTMLBreakSeparatedParagraphs(t *testing.T) {
	page := `<html><head><title>Essay</title></head><body><table><tr><td><font face="verdana">
First paragraph of the essay, which is long enough to be kept as prose by the extractor.<br><br>
Second paragraph follows after a double break, and it also has enough words to count.<br><br>
Third paragraph, with a single<br>line break inside it that should become a space, not a split.
</font></td></tr></table></body></html>`
	doc, _, err := ExtractHTML([]byte(page), "https://essays.example.org/essay.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Passages) != 3 {
		t.Fatalf("want 3 passages, got %d: %q", len(doc.Passages), passageTexts(doc))
	}
	if !strings.HasPrefix(doc.Passages[0].Text, "First paragraph") || !strings.HasPrefix(doc.Passages[1].Text, "Second paragraph") {
		t.Errorf("paragraph order wrong: %q", passageTexts(doc))
	}
	if doc.Passages[2].Text != "Third paragraph, with a single line break inside it that should become a space, not a split." {
		t.Errorf("single <br> handling: %q", doc.Passages[2].Text)
	}
	if doc.Title != "Essay" || doc.Site != "essays.example.org" {
		t.Errorf("title/site = %q / %q", doc.Title, doc.Site)
	}
}

func TestExtractHTMLThinPageIsNoContent(t *testing.T) {
	_, _, err := ExtractHTML([]byte(`<html><body><div id="app"></div><p>Loading the application.</p></body></html>`), "https://spa.example.com/")
	if !errors.Is(err, ErrNoContent) {
		t.Fatalf("want ErrNoContent, got %v", err)
	}
}

func TestExtractHTMLTitleFallsBackToHeading(t *testing.T) {
	page := `<html><head><title>Okapi BM25 - Wikipedia</title></head><body>
<h1>Okapi BM25</h1><div id="content">
<p>BM25 is a bag-of-words retrieval function that ranks a set of documents based on the query terms appearing in each document.</p>
<p>It is not a single function, but a whole family of scoring functions with slightly different components and parameters.</p>
</div></body></html>`
	doc, _, err := ExtractHTML([]byte(page), "https://en.wikipedia.org/wiki/Okapi_BM25")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title != "Okapi BM25" {
		t.Errorf("title = %q", doc.Title)
	}
}

func TestExtractHTMLRejectsForeignCanonical(t *testing.T) {
	page := `<html><head><title>Post</title><link rel="canonical" href="https://other.example.net/stolen"></head><body><article>
<p>This paragraph has plenty of ordinary prose in it so that the page counts as readable content for the extractor.</p>
<p>A second paragraph makes sure the total passes the minimum document size that the extractor requires of a page.</p>
</article></body></html>`
	doc, _, err := ExtractHTML([]byte(page), "https://example.com/post")
	if err != nil {
		t.Fatal(err)
	}
	if doc.URL != "https://example.com/post" {
		t.Errorf("a page must not be able to claim another site's URL, got %q", doc.URL)
	}
}

func TestExtractHTMLJSONLDMetadata(t *testing.T) {
	page := `<html><head><title>Post</title>
<script type="application/ld+json">{"@graph":[{"@type":"Article","datePublished":"2020-05-06","author":{"name":"Grace Hopper"}}]}</script>
</head><body><article>
<p>This paragraph has plenty of ordinary prose in it so that the page counts as readable content for the extractor.</p>
<p>A second paragraph makes sure the total passes the minimum document size that the extractor requires of a page.</p>
</article></body></html>`
	doc, _, err := ExtractHTML([]byte(page), "https://example.com/post")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Author != "Grace Hopper" {
		t.Errorf("author = %q", doc.Author)
	}
	if got := doc.PublishedAt.Format("2006-01-02"); got != "2020-05-06" {
		t.Errorf("published = %q", got)
	}
}

func TestExtractHTMLSplitsVeryLongParagraphs(t *testing.T) {
	sentence := "This sentence is part of one enormous paragraph that goes on for a very long time indeed. "
	page := "<html><body><article><p>" + strings.Repeat(sentence, 60) + "</p></article></body></html>"
	doc, _, err := ExtractHTML([]byte(page), "https://example.com/long")
	if err != nil {
		t.Fatal(err)
	}
	// The repeated sentence dedupes identical pieces, so at least one piece
	// must exist and none may exceed the passage cap.
	if len(doc.Passages) == 0 {
		t.Fatal("no passages")
	}
	for _, passage := range doc.Passages {
		if len(passage.Text) > maxPassageBytes {
			t.Errorf("passage of %d bytes exceeds cap", len(passage.Text))
		}
		if !strings.HasSuffix(passage.Text, ".") {
			t.Errorf("split did not land on a sentence boundary: %q", passage.Text[len(passage.Text)-30:])
		}
	}
}

func TestExtractText(t *testing.T) {
	body := "# Running seek\n\nseek keeps a local corpus of everything it has read, stored as passages with their sentence boundaries.\n\n" +
		"## Pulling sources\n\nUse the pull command to add a page, a feed or a sitemap.\nIt honours robots.txt and spaces out requests.\n\n" +
		"```\nseek pull https://example.com/feed.xml\n```\n\n" +
		"Everything that is pulled stays on your machine and is searchable offline."
	doc, err := ExtractText([]byte(body), "https://example.com/docs/README.md")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title != "Running seek" {
		t.Errorf("title = %q", doc.Title)
	}
	intro := findPassage(t, doc, "local corpus")
	if intro.Heading != "" {
		t.Errorf("title heading should be trimmed, got %q", intro.Heading)
	}
	pull := findPassage(t, doc, "Use the pull command")
	if pull.Heading != "Pulling sources" {
		t.Errorf("heading = %q", pull.Heading)
	}
	if pull.Text != "Use the pull command to add a page, a feed or a sitemap. It honours robots.txt and spaces out requests." {
		t.Errorf("wrapped lines should join into one paragraph: %q", pull.Text)
	}
	code := findPassage(t, doc, "seek pull https://")
	if code.Kind != corpus.KindCode {
		t.Errorf("code kind = %q", code.Kind)
	}

	if _, err := ExtractText([]byte("tiny"), "https://example.com/x.txt"); !errors.Is(err, ErrNoContent) {
		t.Errorf("want ErrNoContent for tiny text, got %v", err)
	}
}

func TestParseDate(t *testing.T) {
	cases := map[string]string{
		"2021-03-04T10:00:00Z":            "2021-03-04",
		"Mon, 02 Jan 2023 15:04:05 +0000": "2023-01-02",
		"2019-12-31":                      "2019-12-31",
		"January 2, 2006":                 "2006-01-02",
		"":                                "0001-01-01",
		"not a date":                      "0001-01-01",
		"1970-01-01":                      "0001-01-01", // implausibly old
		"2999-01-01":                      "0001-01-01", // in the future
	}
	for input, want := range cases {
		if got := parseDate(input).Format("2006-01-02"); got != want {
			t.Errorf("parseDate(%q) = %s, want %s", input, got, want)
		}
	}
}
