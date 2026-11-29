package ingest

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"sort"
	"strings"
	"time"

	"golang.org/x/net/html/charset"
)

// FeedEntry is one post from an RSS or Atom feed.
type FeedEntry struct {
	Title       string
	Link        string
	Author      string
	ContentHTML string
	Published   time.Time
}

type Feed struct {
	Title   string
	Entries []FeedEntry
}

type SitemapURL struct {
	Loc     string
	LastMod time.Time
}

type rssDoc struct {
	Channel struct {
		Title string    `xml:"title"`
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
	// RSS 1.0 (RDF) puts items beside the channel.
	Items []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	Description string `xml:"description"`
	Encoded     string `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
	PubDate     string `xml:"pubDate"`
	DCDate      string `xml:"http://purl.org/dc/elements/1.1/ date"`
	Author      string `xml:"author"`
	Creator     string `xml:"http://purl.org/dc/elements/1.1/ creator"`
}

type atomDoc struct {
	Title  string `xml:"title"`
	Author struct {
		Name string `xml:"name"`
	} `xml:"author"`
	Entries []struct {
		Title string `xml:"title"`
		Links []struct {
			Rel  string `xml:"rel,attr"`
			Href string `xml:"href,attr"`
			Type string `xml:"type,attr"`
		} `xml:"link"`
		Content   atomText `xml:"content"`
		Summary   atomText `xml:"summary"`
		Published string   `xml:"published"`
		Updated   string   `xml:"updated"`
		Author    struct {
			Name string `xml:"name"`
		} `xml:"author"`
	} `xml:"entry"`
}

type atomText struct {
	Type  string `xml:"type,attr"`
	Body  string `xml:",chardata"`
	Inner string `xml:",innerxml"`
}

func (t atomText) html() string {
	if strings.EqualFold(t.Type, "xhtml") {
		return t.Inner
	}
	if strings.TrimSpace(t.Body) != "" {
		return t.Body
	}
	return t.Inner
}

func decodeXML(body []byte, v any) error {
	decoder := xml.NewDecoder(bytes.NewReader(body))
	decoder.Strict = false
	decoder.Entity = xml.HTMLEntity
	decoder.CharsetReader = func(label string, input io.Reader) (io.Reader, error) {
		return charset.NewReaderLabel(label, input)
	}
	return decoder.Decode(v)
}

func xmlRootName(body []byte) string {
	decoder := xml.NewDecoder(bytes.NewReader(body))
	decoder.Strict = false
	decoder.CharsetReader = func(label string, input io.Reader) (io.Reader, error) {
		return charset.NewReaderLabel(label, input)
	}
	for {
		token, err := decoder.Token()
		if err != nil {
			return ""
		}
		if start, ok := token.(xml.StartElement); ok {
			return strings.ToLower(start.Name.Local)
		}
	}
}

// SniffKind classifies a fetched body as "feed", "sitemap", "html" or "text".
func SniffKind(page *Page) string {
	head := bytes.TrimSpace(page.Body)
	if len(head) > 2048 {
		head = head[:2048]
	}
	lower := bytes.ToLower(head)
	looksXML := bytes.HasPrefix(lower, []byte("<?xml")) || strings.Contains(page.ContentType, "xml")
	if looksXML || bytes.HasPrefix(lower, []byte("<rss")) || bytes.HasPrefix(lower, []byte("<feed")) {
		switch xmlRootName(page.Body) {
		case "rss", "feed", "rdf":
			return "feed"
		case "urlset", "sitemapindex":
			return "sitemap"
		}
	}
	if bytes.Contains(lower, []byte("<html")) || bytes.Contains(lower, []byte("<!doctype html")) ||
		bytes.Contains(lower, []byte("<body")) || strings.Contains(page.ContentType, "html") {
		return "html"
	}
	return "text"
}

// ParseFeed reads RSS 2.0, RSS 1.0 and Atom.
func ParseFeed(body []byte, feedURL string) (*Feed, error) {
	base, _ := url.Parse(feedURL)
	switch xmlRootName(body) {
	case "feed":
		var doc atomDoc
		if err := decodeXML(body, &doc); err != nil {
			return nil, err
		}
		feed := &Feed{Title: collapseSpace(doc.Title)}
		for _, entry := range doc.Entries {
			link := ""
			for _, candidate := range entry.Links {
				if candidate.Rel == "" || candidate.Rel == "alternate" {
					link = candidate.Href
					break
				}
			}
			if link == "" && len(entry.Links) > 0 {
				link = entry.Links[0].Href
			}
			feed.Entries = append(feed.Entries, FeedEntry{
				Title:       collapseSpace(entry.Title),
				Link:        resolveURL(base, link),
				Author:      collapseSpace(firstNonEmpty(entry.Author.Name, doc.Author.Name)),
				ContentHTML: firstNonEmpty(entry.Content.html(), entry.Summary.html()),
				Published:   parseDate(firstNonEmpty(entry.Published, entry.Updated)),
			})
		}
		return feed, nil
	case "rss", "rdf":
		var doc rssDoc
		if err := decodeXML(body, &doc); err != nil {
			return nil, err
		}
		feed := &Feed{Title: collapseSpace(doc.Channel.Title)}
		for _, item := range append(doc.Channel.Items, doc.Items...) {
			link := strings.TrimSpace(item.Link)
			if link == "" && strings.HasPrefix(strings.TrimSpace(item.GUID), "http") {
				link = strings.TrimSpace(item.GUID)
			}
			author := firstNonEmpty(item.Creator, item.Author)
			if strings.Contains(author, "@") && !strings.Contains(author, " ") {
				author = "" // bare email address, not a name
			}
			feed.Entries = append(feed.Entries, FeedEntry{
				Title:       collapseSpace(item.Title),
				Link:        resolveURL(base, link),
				Author:      collapseSpace(author),
				ContentHTML: firstNonEmpty(item.Encoded, item.Description),
				Published:   parseDate(firstNonEmpty(item.PubDate, item.DCDate)),
			})
		}
		return feed, nil
	}
	return nil, errors.New("not an RSS or Atom feed")
}

// ParseSitemap returns page URLs (newest first) and any child sitemaps.
func ParseSitemap(body []byte) (pages []SitemapURL, children []string, err error) {
	var doc struct {
		URLs []struct {
			Loc     string `xml:"loc"`
			LastMod string `xml:"lastmod"`
		} `xml:"url"`
		Sitemaps []struct {
			Loc string `xml:"loc"`
		} `xml:"sitemap"`
	}
	if err := decodeXML(body, &doc); err != nil {
		return nil, nil, err
	}
	for _, entry := range doc.URLs {
		if loc := strings.TrimSpace(entry.Loc); loc != "" {
			pages = append(pages, SitemapURL{Loc: loc, LastMod: parseDate(entry.LastMod)})
		}
	}
	for _, entry := range doc.Sitemaps {
		if loc := strings.TrimSpace(entry.Loc); loc != "" {
			children = append(children, loc)
		}
	}
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].LastMod.After(pages[j].LastMod) })
	return pages, children, nil
}
