package ingest

import (
	"testing"
)

const rssFixture = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/">
<channel>
  <title> Example   Feed </title>
  <item>
    <title>First post</title>
    <link>/posts/first</link>
    <dc:creator>Ada Lovelace</dc:creator>
    <pubDate>Mon, 02 Jan 2023 15:04:05 +0000</pubDate>
    <description>Short teaser.</description>
    <content:encoded><![CDATA[<p>The full text of the first post.</p>]]></content:encoded>
  </item>
  <item>
    <title>Second post</title>
    <guid>https://example.com/posts/second</guid>
    <author>bob@example.com</author>
    <description>Summary only.</description>
  </item>
</channel>
</rss>`

const atomFixture = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Atom Feed</title>
  <author><name>Feed Author</name></author>
  <entry>
    <title>Entry one</title>
    <link rel="self" href="https://example.com/self"/>
    <link rel="alternate" href="https://example.com/one"/>
    <content type="html">&lt;p&gt;Hello from entry one.&lt;/p&gt;</content>
    <published>2024-11-18T00:00:00Z</published>
  </entry>
  <entry>
    <title>Entry two</title>
    <link href="/two"/>
    <summary>Summary of entry two.</summary>
    <updated>2024-11-19T00:00:00Z</updated>
    <author><name>Own Author</name></author>
  </entry>
</feed>`

func TestParseFeedRSS(t *testing.T) {
	feed, err := ParseFeed([]byte(rssFixture), "https://example.com/feed.xml")
	if err != nil {
		t.Fatal(err)
	}
	if feed.Title != "Example Feed" {
		t.Errorf("title = %q", feed.Title)
	}
	if len(feed.Entries) != 2 {
		t.Fatalf("entries = %d", len(feed.Entries))
	}
	first := feed.Entries[0]
	if first.Title != "First post" || first.Link != "https://example.com/posts/first" || first.Author != "Ada Lovelace" {
		t.Errorf("first entry = %+v", first)
	}
	if first.ContentHTML != "<p>The full text of the first post.</p>" {
		t.Errorf("content:encoded should win over description, got %q", first.ContentHTML)
	}
	if got := first.Published.Format("2006-01-02"); got != "2023-01-02" {
		t.Errorf("published = %s", got)
	}
	second := feed.Entries[1]
	if second.Link != "https://example.com/posts/second" {
		t.Errorf("guid should stand in for a missing link, got %q", second.Link)
	}
	if second.Author != "" {
		t.Errorf("a bare email is not an author name, got %q", second.Author)
	}
	if second.ContentHTML != "Summary only." {
		t.Errorf("description fallback = %q", second.ContentHTML)
	}
}

func TestParseFeedAtom(t *testing.T) {
	feed, err := ParseFeed([]byte(atomFixture), "https://example.com/atom.xml")
	if err != nil {
		t.Fatal(err)
	}
	if feed.Title != "Atom Feed" || len(feed.Entries) != 2 {
		t.Fatalf("feed = %+v", feed)
	}
	one := feed.Entries[0]
	if one.Link != "https://example.com/one" {
		t.Errorf("alternate link should be chosen, got %q", one.Link)
	}
	if one.Author != "Feed Author" {
		t.Errorf("feed-level author fallback = %q", one.Author)
	}
	if one.ContentHTML != "<p>Hello from entry one.</p>" {
		t.Errorf("content = %q", one.ContentHTML)
	}
	if got := one.Published.Format("2006-01-02"); got != "2024-11-18" {
		t.Errorf("published = %s", got)
	}
	two := feed.Entries[1]
	if two.Link != "https://example.com/two" || two.Author != "Own Author" {
		t.Errorf("second entry = %+v", two)
	}
	if two.ContentHTML != "Summary of entry two." {
		t.Errorf("summary fallback = %q", two.ContentHTML)
	}
	if got := two.Published.Format("2006-01-02"); got != "2024-11-19" {
		t.Errorf("updated should stand in for published, got %s", got)
	}
}

func TestParseFeedRejectsOtherXML(t *testing.T) {
	if _, err := ParseFeed([]byte(`<?xml version="1.0"?><urlset></urlset>`), "https://example.com/x"); err == nil {
		t.Fatal("a sitemap is not a feed")
	}
	if _, err := ParseFeed([]byte(`<html><body>hi</body></html>`), "https://example.com/x"); err == nil {
		t.Fatal("html is not a feed")
	}
}

func TestParseSitemap(t *testing.T) {
	urlset := `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <url><loc>https://example.com/old</loc><lastmod>2020-01-01</lastmod></url>
  <url><loc> https://example.com/new </loc><lastmod>2024-06-01T10:00:00Z</lastmod></url>
  <url><loc>https://example.com/undated</loc></url>
  <url><loc></loc></url>
</urlset>`
	pages, children, err := ParseSitemap([]byte(urlset))
	if err != nil {
		t.Fatal(err)
	}
	if len(children) != 0 || len(pages) != 3 {
		t.Fatalf("pages=%d children=%d", len(pages), len(children))
	}
	if pages[0].Loc != "https://example.com/new" || pages[1].Loc != "https://example.com/old" || pages[2].Loc != "https://example.com/undated" {
		t.Errorf("pages should be newest first with undated last: %+v", pages)
	}

	index := `<?xml version="1.0"?><sitemapindex><sitemap><loc>https://example.com/a.xml</loc></sitemap><sitemap><loc>https://example.com/b.xml</loc></sitemap></sitemapindex>`
	pages, children, err = ParseSitemap([]byte(index))
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 0 || len(children) != 2 || children[1] != "https://example.com/b.xml" {
		t.Errorf("index: pages=%v children=%v", pages, children)
	}
}

func TestSniffKind(t *testing.T) {
	cases := []struct {
		name        string
		contentType string
		body        string
		want        string
	}{
		{"rss by declaration", "application/rss+xml", rssFixture, "feed"},
		{"atom served as text", "text/plain", atomFixture, "feed"},
		{"rss without declaration", "text/html", `<rss version="2.0"><channel></channel></rss>`, "feed"},
		{"sitemap", "application/xml", `<?xml version="1.0"?><urlset></urlset>`, "sitemap"},
		{"sitemap index", "text/xml", `<?xml version="1.0"?><sitemapindex></sitemapindex>`, "sitemap"},
		{"html", "text/html", "<!DOCTYPE html><html><body>x</body></html>", "html"},
		{"html by content type only", "text/html", "<p>fragment</p>", "html"},
		{"xhtml with xml declaration", "application/xhtml+xml", `<?xml version="1.0"?><html><body>x</body></html>`, "html"},
		{"plain text", "text/plain", "# A markdown file\n\nwith text", "text"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SniffKind(&Page{ContentType: tc.contentType, Body: []byte(tc.body)})
			if got != tc.want {
				t.Fatalf("SniffKind = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNormalizeURL(t *testing.T) {
	cases := []struct{ in, want string }{
		{"example.com", "https://example.com/"},
		{"HTTPS://Example.COM/Path?b=2&utm_source=x&a=1#frag", "https://example.com/Path?a=1&b=2"},
		{"http://example.com:80/a", "http://example.com/a"},
		{"https://example.com:443/a?fbclid=1", "https://example.com/a"},
		{"https://example.com:8443/a", "https://example.com:8443/a"},
		{"  jvns.ca/atom.xml  ", "https://jvns.ca/atom.xml"},
	}
	for _, tc := range cases {
		got, err := NormalizeURL(tc.in)
		if err != nil {
			t.Errorf("NormalizeURL(%q) error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"", "   ", "ftp://example.com/file", "javascript:alert(1)", "https:///nohost"} {
		if got, err := NormalizeURL(bad); err == nil {
			t.Errorf("NormalizeURL(%q) = %q, want error", bad, got)
		}
	}
}
