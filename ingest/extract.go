package ingest

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"seek/corpus"
)

const (
	maxPassagesPerDoc = 400
	maxPassageBytes   = 2400
	targetSplitBytes  = 1200
	maxCodeBytes      = 4000
	maxListItemBytes  = 320
	minDocumentBytes  = 200
)

// ErrNoContent means the page had no extractable prose, usually because it is
// rendered by JavaScript or is not an article at all.
var ErrNoContent = errors.New("no readable content found")

var (
	boilerplateRE = regexp.MustCompile(`(?i)(?:^|[-_ ])(comments?|sidebar|share|sharing|social|related|newsletter|subscribe|subscription|promo|advert|ads?|cookie|consent|breadcrumbs?|pagination|pager|footer|navbar|nav|menu|toc|popup|modal|widget|skip-link|sr-only|visually-hidden|hidden|byline|author-bio|post-meta|entry-meta)(?:[-_ ]|$)`)
	footnoteRefRE = regexp.MustCompile(`^\[?\s*(?:\d+|[a-z]|\*+|†|‡|citation needed|edit)\s*\]?$`)
	spaceRunRE    = regexp.MustCompile(`[ \t\r\f\v\x{00a0}]+`)
)

// tags whose content is never prose.
var ignoredTags = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Noscript: true, atom.Template: true,
	atom.Nav: true, atom.Aside: true, atom.Footer: true, atom.Form: true,
	atom.Button: true, atom.Select: true, atom.Textarea: true, atom.Input: true,
	atom.Iframe: true, atom.Svg: true, atom.Canvas: true, atom.Video: true,
	atom.Audio: true, atom.Object: true, atom.Embed: true, atom.Figcaption: true,
	atom.Math: true, atom.Head: true, atom.Dialog: true, atom.Menu: true,
}

var blockTags = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.Section: true, atom.Article: true, atom.Main: true,
	atom.Header: true, atom.Li: true, atom.Dl: true, atom.Dt: true, atom.Dd: true,
	atom.Figure: true, atom.Details: true, atom.Summary: true, atom.Hr: true,
	atom.Tr: true, atom.Td: true, atom.Th: true, atom.Tbody: true, atom.Thead: true,
	atom.Table: true, atom.Ul: true, atom.Ol: true, atom.Address: true, atom.Center: true,
	atom.Body: true, atom.Html: true, atom.Fieldset: true,
}

type pageMeta struct {
	title, ogTitle, h1, siteName, author, canonical, feedURL string
	published                                                time.Time
}

// ExtractHTML converts an HTML page into a document of structured passages.
func ExtractHTML(body []byte, pageURL string) (corpus.NewDocument, string, error) {
	root, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return corpus.NewDocument{}, "", err
	}

	meta := readMeta(root, pageURL)
	ex := newExtractor(root)
	content := ex.contentRoot()
	ex.walk(content)
	ex.flush()

	passages := finalizePassages(ex.passages)
	total := 0
	for _, passage := range passages {
		total += len(passage.Text)
	}
	if total < minDocumentBytes {
		return corpus.NewDocument{}, meta.feedURL, ErrNoContent
	}

	doc := corpus.NewDocument{
		URL:         pageURL,
		Kind:        corpus.DocArticle,
		Title:       pickTitle(meta, firstNonEmpty(meta.h1, ex.firstHeading), pageURL),
		Author:      meta.author,
		Site:        pickSite(meta, pageURL),
		PublishedAt: meta.published,
		Passages:    passages,
	}
	if meta.canonical != "" {
		doc.URL = meta.canonical
	}
	// The page's own title is not a useful section label.
	for idx := range doc.Passages {
		doc.Passages[idx].Heading = trimHeadingPrefix(doc.Passages[idx].Heading, doc.Title)
	}
	return doc, meta.feedURL, nil
}

// ExtractText converts plain text or Markdown into passages, using blank lines
// as paragraph breaks and '#' lines as headings.
func ExtractText(body []byte, pageURL string) (corpus.NewDocument, error) {
	text := strings.ReplaceAll(strings.ToValidUTF8(string(body), ""), "\r\n", "\n")
	var (
		passages []corpus.NewPassage
		levels   [6]string
		title    string
		inCode   bool
		buf      []string
	)
	flush := func(kind string) {
		joined := strings.TrimSpace(strings.Join(buf, "\n"))
		buf = buf[:0]
		if joined == "" {
			return
		}
		if kind == corpus.KindPara {
			joined = collapseSpace(joined)
		}
		passages = append(passages, corpus.NewPassage{Kind: kind, Heading: headingPath(levels), Text: joined, ParentOrdinal: -1})
	}
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "```"):
			if inCode {
				flush(corpus.KindCode)
			} else {
				flush(corpus.KindPara)
			}
			inCode = !inCode
		case inCode:
			buf = append(buf, line)
		case trimmed == "":
			flush(corpus.KindPara)
		case strings.HasPrefix(trimmed, "#"):
			flush(corpus.KindPara)
			level := len(trimmed) - len(strings.TrimLeft(trimmed, "#"))
			heading := strings.TrimSpace(strings.Trim(trimmed, "#"))
			if level >= 1 && level <= 6 && heading != "" {
				if title == "" {
					title = heading
				}
				levels[level-1] = heading
				for deeper := level; deeper < 6; deeper++ {
					levels[deeper] = ""
				}
			}
		default:
			buf = append(buf, trimmed)
		}
	}
	if inCode {
		flush(corpus.KindCode)
	} else {
		flush(corpus.KindPara)
	}

	passages = finalizePassages(passages)
	total := 0
	for _, passage := range passages {
		total += len(passage.Text)
	}
	if total < minDocumentBytes {
		return corpus.NewDocument{}, ErrNoContent
	}
	meta := pageMeta{title: title}
	doc := corpus.NewDocument{
		URL:      pageURL,
		Kind:     corpus.DocArticle,
		Title:    pickTitle(meta, "", pageURL),
		Site:     pickSite(meta, pageURL),
		Passages: passages,
	}
	for idx := range doc.Passages {
		doc.Passages[idx].Heading = trimHeadingPrefix(doc.Passages[idx].Heading, doc.Title)
	}
	return doc, nil
}

// ---- content extraction ----

type extractor struct {
	root         *html.Node
	textLen      map[*html.Node]int
	total        int
	passages     []corpus.NewPassage
	buf          strings.Builder
	levels       [6]string
	firstHeading string
	breaks       int
	quoteDepth   int
}

func newExtractor(root *html.Node) *extractor {
	ex := &extractor{root: root, textLen: map[*html.Node]int{}}
	ex.total = ex.measure(root)
	return ex
}

// measure records, for every element, how many bytes of non-link prose it
// contains. Navigation is mostly link text, so it scores near zero.
func (ex *extractor) measure(n *html.Node) int {
	switch n.Type {
	case html.TextNode:
		return len(strings.TrimSpace(n.Data))
	case html.ElementNode:
		if ignoredTags[n.DataAtom] || isHidden(n) {
			return 0
		}
		if n.DataAtom == atom.A {
			return 0
		}
	case html.DocumentNode:
	default:
		return 0
	}
	sum := 0
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		sum += ex.measure(child)
	}
	if n.Type == html.ElementNode {
		ex.textLen[n] = sum
	}
	return sum
}

func (ex *extractor) isBoilerplate(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if ignoredTags[n.DataAtom] || isHidden(n) {
		return true
	}
	// Class names like "has-sidebar" sit on wrappers too, so an element is
	// only treated as chrome when it holds a minority of the page's prose.
	if ex.textLen[n]*5 >= ex.total*2 {
		return false
	}
	switch attr(n, "role") {
	case "navigation", "banner", "contentinfo", "complementary", "search", "dialog":
		return true
	}
	return boilerplateRE.MatchString(attr(n, "class")) || boilerplateRE.MatchString(attr(n, "id"))
}

// contentRoot descends to the smallest element that still holds most of the
// page's prose.
func (ex *extractor) contentRoot() *html.Node {
	node := findElement(ex.root, atom.Body)
	if node == nil {
		node = ex.root
	}
	threshold := ex.total * 3 / 5
	for {
		var next *html.Node
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == html.ElementNode && !ex.isBoilerplate(child) && ex.textLen[child] >= threshold && ex.textLen[child] > 0 {
				next = child
				break
			}
		}
		if next == nil || !blockTags[next.DataAtom] || next.DataAtom == atom.P || next.DataAtom == atom.Li {
			return node
		}
		node = next
	}
}

func (ex *extractor) walk(n *html.Node) {
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		ex.visit(child)
	}
}

func (ex *extractor) visit(n *html.Node) {
	switch n.Type {
	case html.TextNode:
		if strings.TrimSpace(n.Data) != "" {
			ex.breaks = 0
		}
		ex.buf.WriteString(n.Data)
		return
	case html.ElementNode:
	default:
		return
	}
	if len(ex.passages) >= maxPassagesPerDoc || ex.isBoilerplate(n) {
		return
	}

	switch n.DataAtom {
	case atom.Br:
		ex.breaks++
		if ex.breaks >= 2 {
			ex.flush()
		} else {
			ex.buf.WriteByte(' ')
		}
		return
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		ex.flush()
		ex.setHeading(int(n.Data[1]-'0'), collapseSpace(innerText(n)))
		return
	case atom.Pre:
		ex.flush()
		ex.emit(corpus.KindCode, strings.Trim(strings.ReplaceAll(rawText(n), "\r\n", "\n"), "\n"))
		return
	case atom.Ul, atom.Ol:
		ex.flush()
		if items, ok := simpleListItems(n); ok {
			if ex.textLen[n] > 0 && linkDensity(n, ex.textLen[n]) < 0.6 {
				ex.emitList(items)
			}
			return
		}
		ex.walk(n)
		ex.flush()
		return
	case atom.Blockquote:
		ex.flush()
		ex.quoteDepth++
		ex.walk(n)
		ex.flush()
		ex.quoteDepth--
		return
	case atom.Table:
		ex.flush()
		if rows, ok := dataTableRows(n); ok {
			ex.emit(corpus.KindTable, strings.Join(rows, "\n"))
			return
		}
		ex.walk(n)
		ex.flush()
		return
	case atom.Sup:
		if footnoteRefRE.MatchString(strings.ToLower(strings.TrimSpace(rawText(n)))) {
			return
		}
	case atom.Img, atom.Picture, atom.Source, atom.Hr:
		if n.DataAtom == atom.Hr {
			ex.flush()
		}
		return
	}

	if blockTags[n.DataAtom] {
		ex.flush()
		ex.walk(n)
		ex.flush()
		return
	}
	ex.walk(n)
}

func (ex *extractor) setHeading(level int, text string) {
	if text == "" || level < 1 || level > 6 {
		return
	}
	if len(text) > 160 {
		text = text[:160]
	}
	if ex.firstHeading == "" {
		ex.firstHeading = text
	}
	ex.levels[level-1] = text
	for deeper := level; deeper < 6; deeper++ {
		ex.levels[deeper] = ""
	}
}

func (ex *extractor) flush() {
	text := collapseSpace(ex.buf.String())
	ex.buf.Reset()
	ex.breaks = 0
	if text == "" {
		return
	}
	kind := corpus.KindPara
	if ex.quoteDepth > 0 {
		kind = corpus.KindQuote
	}
	ex.emit(kind, text)
}

func (ex *extractor) emit(kind, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	if kind == corpus.KindCode && len(text) > maxCodeBytes {
		text = text[:cutAtRune(text, maxCodeBytes)]
	}
	ex.passages = append(ex.passages, corpus.NewPassage{
		Kind:          kind,
		Heading:       headingPath(ex.levels),
		Text:          text,
		ParentOrdinal: -1,
	})
}

func (ex *extractor) emitList(items []string) {
	var (
		chunk []string
		size  int
	)
	for _, item := range items {
		if size+len(item) > targetSplitBytes && len(chunk) > 0 {
			ex.emit(corpus.KindList, strings.Join(chunk, "\n"))
			chunk, size = nil, 0
		}
		chunk = append(chunk, item)
		size += len(item)
	}
	if len(chunk) > 0 {
		ex.emit(corpus.KindList, strings.Join(chunk, "\n"))
	}
}

// simpleListItems returns the items of a list whose entries are short inline
// text. Lists of paragraphs are walked as ordinary blocks instead.
func simpleListItems(list *html.Node) ([]string, bool) {
	var items []string
	for child := list.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode || child.DataAtom != atom.Li {
			continue
		}
		if hasDescendant(child, atom.P, atom.Pre, atom.Blockquote, atom.Table, atom.Div) {
			return nil, false
		}
		text := collapseSpace(innerText(child))
		if text == "" {
			continue
		}
		if len(text) > maxListItemBytes {
			return nil, false
		}
		items = append(items, text)
	}
	return items, len(items) > 0
}

// dataTableRows flattens a small table of plain cells into "a | b" lines.
// Layout tables that wrap whole pages are rejected.
func dataTableRows(table *html.Node) ([]string, bool) {
	if hasDescendant(table, atom.Table, atom.P, atom.Div, atom.Pre, atom.Ul, atom.Ol, atom.Blockquote, atom.H1, atom.H2, atom.H3) {
		return nil, false
	}
	var rows []string
	var visit func(n *html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && n.DataAtom == atom.Tr {
			var cells []string
			for cell := n.FirstChild; cell != nil; cell = cell.NextSibling {
				if cell.Type == html.ElementNode && (cell.DataAtom == atom.Td || cell.DataAtom == atom.Th) {
					if text := collapseSpace(innerText(cell)); text != "" {
						cells = append(cells, text)
					}
				}
			}
			if len(cells) > 0 {
				rows = append(rows, strings.Join(cells, " | "))
			}
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(table)
	if len(rows) < 2 || len(rows) > 40 {
		return nil, false
	}
	return rows, true
}

// finalizePassages drops noise, splits oversized paragraphs at sentence
// boundaries and removes repeats.
func finalizePassages(in []corpus.NewPassage) []corpus.NewPassage {
	seen := map[string]bool{}
	out := make([]corpus.NewPassage, 0, len(in))
	for _, passage := range in {
		passage.Text = strings.TrimSpace(passage.Text)
		if !worthKeeping(passage) || isReferenceSection(passage.Heading) {
			continue
		}
		for _, piece := range splitLongPassage(passage) {
			key := corpus.TextHash(piece.Text)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, piece)
			if len(out) >= maxPassagesPerDoc {
				return out
			}
		}
	}
	return out
}

func worthKeeping(passage corpus.NewPassage) bool {
	text := passage.Text
	if text == "" {
		return false
	}
	switch passage.Kind {
	case corpus.KindCode:
		return len(text) >= 8
	case corpus.KindList, corpus.KindTable:
		return len(text) >= 20
	}
	letters := 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	if letters < 12 {
		return false
	}
	// Short fragments without sentence punctuation are labels, bylines and
	// button text rather than prose.
	if len(text) < 40 && !strings.ContainsAny(text, ".!?:") {
		return false
	}
	return true
}

func splitLongPassage(passage corpus.NewPassage) []corpus.NewPassage {
	if len(passage.Text) <= maxPassageBytes || passage.Kind == corpus.KindCode || passage.Kind == corpus.KindTable {
		return []corpus.NewPassage{passage}
	}
	spans := corpus.SplitSentences(passage.Text, passage.Kind)
	if len(spans) < 2 {
		return []corpus.NewPassage{passage}
	}
	var (
		out   []corpus.NewPassage
		start = spans[0].Start
	)
	for idx, span := range spans {
		last := idx == len(spans)-1
		if span.End-start >= targetSplitBytes || last {
			// Leave a short tail attached rather than orphaning it.
			if !last && len(passage.Text)-span.End < targetSplitBytes/3 {
				continue
			}
			piece := passage
			piece.Text = strings.TrimSpace(passage.Text[start:span.End])
			out = append(out, piece)
			if !last {
				start = spans[idx+1].Start
			}
		}
	}
	return out
}

// ---- metadata ----

func readMeta(root *html.Node, pageURL string) pageMeta {
	var meta pageMeta
	base, _ := url.Parse(pageURL)

	var visit func(n *html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.DataAtom {
			case atom.Title:
				if meta.title == "" && n.Parent != nil && n.Parent.DataAtom == atom.Head {
					meta.title = collapseSpace(innerText(n))
				}
			case atom.H1:
				if meta.h1 == "" {
					meta.h1 = collapseSpace(innerText(n))
				}
			case atom.Meta:
				key := strings.ToLower(firstNonEmpty(attr(n, "property"), attr(n, "name"), attr(n, "itemprop")))
				value := collapseSpace(attr(n, "content"))
				if value == "" {
					break
				}
				switch key {
				case "og:title":
					meta.ogTitle = value
				case "og:site_name":
					meta.siteName = value
				case "author", "article:author", "parsely-author", "citation_author", "dc.creator", "twitter:creator":
					if meta.author == "" && !strings.Contains(value, "://") {
						meta.author = strings.TrimPrefix(value, "@")
					}
				case "article:published_time", "date", "dc.date", "citation_publication_date", "parsely-pub-date", "datepublished", "pubdate":
					if meta.published.IsZero() {
						meta.published = parseDate(value)
					}
				}
			case atom.Link:
				rel := strings.ToLower(attr(n, "rel"))
				href := attr(n, "href")
				switch {
				case rel == "canonical" && meta.canonical == "":
					meta.canonical = resolveSameSite(base, href)
				case rel == "alternate" && meta.feedURL == "" && isFeedType(attr(n, "type")):
					meta.feedURL = resolveURL(base, href)
				}
			case atom.Time:
				if meta.published.IsZero() {
					meta.published = parseDate(attr(n, "datetime"))
				}
			case atom.Script:
				if strings.EqualFold(attr(n, "type"), "application/ld+json") {
					readJSONLD(rawText(n), &meta)
				}
			case atom.A:
				if meta.author == "" && strings.EqualFold(attr(n, "rel"), "author") {
					meta.author = collapseSpace(innerText(n))
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(root)
	if len(meta.author) > 80 || strings.Contains(strings.ToLower(meta.author), "contributors") {
		meta.author = ""
	}
	return meta
}

func readJSONLD(raw string, meta *pageMeta) {
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return
	}
	var visit func(v any, depth int)
	visit = func(v any, depth int) {
		if depth > 4 {
			return
		}
		switch node := v.(type) {
		case []any:
			for _, item := range node {
				visit(item, depth+1)
			}
		case map[string]any:
			if graph, ok := node["@graph"]; ok {
				visit(graph, depth+1)
			}
			if meta.published.IsZero() {
				if date, ok := node["datePublished"].(string); ok {
					meta.published = parseDate(date)
				}
			}
			if meta.author == "" {
				meta.author = jsonLDName(node["author"])
			}
		}
	}
	visit(value, 0)
}

func jsonLDName(v any) string {
	switch node := v.(type) {
	case string:
		if !strings.Contains(node, "://") {
			return collapseSpace(node)
		}
	case map[string]any:
		if name, ok := node["name"].(string); ok {
			return collapseSpace(name)
		}
	case []any:
		for _, item := range node {
			if name := jsonLDName(item); name != "" {
				return name
			}
		}
	}
	return ""
}

func pickTitle(meta pageMeta, firstHeading, pageURL string) string {
	title := firstNonEmpty(meta.ogTitle, meta.title, firstHeading)
	// "Post title | Site name" → "Post title".
	if meta.siteName != "" {
		for _, sep := range titleSeparators {
			title = strings.TrimSuffix(title, sep+meta.siteName)
		}
	}
	// "Okapi BM25 - Wikipedia" → "Okapi BM25" when the page's own heading
	// says so.
	if rest, ok := strings.CutPrefix(title, firstHeading); ok && firstHeading != "" {
		for _, sep := range titleSeparators {
			if strings.HasPrefix(rest, sep) {
				title = firstHeading
				break
			}
		}
	}
	if title = strings.TrimSpace(title); title != "" {
		return title
	}
	if u, err := url.Parse(pageURL); err == nil {
		return strings.TrimPrefix(u.Hostname(), "www.") + u.Path
	}
	return pageURL
}

func pickSite(meta pageMeta, pageURL string) string {
	if meta.siteName != "" {
		return meta.siteName
	}
	if u, err := url.Parse(pageURL); err == nil {
		return strings.TrimPrefix(u.Hostname(), "www.")
	}
	return ""
}

var titleSeparators = []string{" | ", " - ", " — ", " – ", " · ", " :: ", ": "}

// sections that list pointers elsewhere rather than explain anything.
var referenceHeadings = map[string]bool{
	"references": true, "external links": true, "see also": true, "notes": true,
	"further reading": true, "bibliography": true, "citations": true, "footnotes": true,
	"general references": true, "sources": true,
}

func isReferenceSection(heading string) bool {
	for _, part := range strings.Split(heading, " › ") {
		if referenceHeadings[strings.ToLower(strings.TrimSpace(part))] {
			return true
		}
	}
	return false
}

var dateLayouts = []string{
	time.RFC3339, "2006-01-02T15:04:05Z0700", "2006-01-02T15:04:05", "2006-01-02 15:04:05",
	time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822,
	"Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST", "2 Jan 2006 15:04:05 -0700",
	"2006-01-02", "2006/01/02", "January 2, 2006", "Jan 2, 2006", "2 January 2006",
}

func parseDate(value string) time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}
	}
	for _, layout := range dateLayouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			if parsed.Year() < 1990 || parsed.After(time.Now().Add(48*time.Hour)) {
				return time.Time{}
			}
			return parsed.UTC()
		}
	}
	return time.Time{}
}

// ---- node helpers ----

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func isHidden(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	for _, a := range n.Attr {
		switch a.Key {
		case "hidden":
			return true
		case "aria-hidden":
			if a.Val == "true" {
				return true
			}
		case "style":
			style := strings.ReplaceAll(strings.ToLower(a.Val), " ", "")
			if strings.Contains(style, "display:none") || strings.Contains(style, "visibility:hidden") {
				return true
			}
		}
	}
	return false
}

func findElement(n *html.Node, tag atom.Atom) *html.Node {
	if n.Type == html.ElementNode && n.DataAtom == tag {
		return n
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if found := findElement(child, tag); found != nil {
			return found
		}
	}
	return nil
}

func hasDescendant(n *html.Node, tags ...atom.Atom) bool {
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode {
			continue
		}
		for _, tag := range tags {
			if child.DataAtom == tag {
				return true
			}
		}
		if hasDescendant(child, tags...) {
			return true
		}
	}
	return false
}

// innerText returns visible text with block boundaries turned into spaces.
func innerText(n *html.Node) string {
	var b strings.Builder
	var visit func(n *html.Node)
	visit = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			b.WriteString(n.Data)
		case html.ElementNode:
			if ignoredTags[n.DataAtom] || isHidden(n) {
				return
			}
			if n.DataAtom == atom.Sup && footnoteRefRE.MatchString(strings.ToLower(strings.TrimSpace(rawText(n)))) {
				return
			}
			if n.DataAtom == atom.Br || blockTags[n.DataAtom] {
				b.WriteByte(' ')
			}
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				visit(child)
			}
			if blockTags[n.DataAtom] {
				b.WriteByte(' ')
			}
		}
	}
	visit(n)
	return b.String()
}

// rawText returns text exactly as written, for code blocks and scripts.
func rawText(n *html.Node) string {
	var b strings.Builder
	var visit func(n *html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			return
		}
		if n.Type == html.ElementNode && n.DataAtom == atom.Br {
			b.WriteByte('\n')
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(n)
	return b.String()
}

func linkDensity(n *html.Node, proseLen int) float64 {
	linked := 0
	var visit func(n *html.Node, inLink bool)
	visit = func(n *html.Node, inLink bool) {
		if n.Type == html.TextNode && inLink {
			linked += len(strings.TrimSpace(n.Data))
		}
		if n.Type == html.ElementNode && n.DataAtom == atom.A {
			inLink = true
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child, inLink)
		}
	}
	visit(n, false)
	if linked+proseLen == 0 {
		return 0
	}
	return float64(linked) / float64(linked+proseLen)
}

func collapseSpace(text string) string {
	text = strings.ReplaceAll(text, "\n", " ")
	return strings.TrimSpace(spaceRunRE.ReplaceAllString(text, " "))
}

func headingPath(levels [6]string) string {
	var parts []string
	for _, level := range levels {
		if level != "" {
			parts = append(parts, level)
		}
	}
	return strings.Join(parts, " › ")
}

func trimHeadingPrefix(heading, title string) string {
	if heading == title {
		return ""
	}
	return strings.TrimPrefix(heading, title+" › ")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func cutAtRune(text string, limit int) int {
	if limit >= len(text) {
		return len(text)
	}
	for limit > 0 && text[limit]&0xC0 == 0x80 {
		limit--
	}
	return limit
}

func isFeedType(value string) bool {
	value = strings.ToLower(value)
	return strings.Contains(value, "rss+xml") || strings.Contains(value, "atom+xml")
}

func resolveURL(base *url.URL, href string) string {
	href = strings.TrimSpace(href)
	if href == "" || base == nil {
		return ""
	}
	ref, err := url.Parse(href)
	if err != nil {
		return ""
	}
	resolved := base.ResolveReference(ref)
	if resolved.Scheme != "http" && resolved.Scheme != "https" {
		return ""
	}
	return resolved.String()
}

// resolveSameSite accepts a canonical link only when it stays on the page's
// own host, so a page cannot claim to be someone else's URL.
func resolveSameSite(base *url.URL, href string) string {
	resolved := resolveURL(base, href)
	if resolved == "" {
		return ""
	}
	u, err := url.Parse(resolved)
	if err != nil || base == nil {
		return ""
	}
	if strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") != strings.TrimPrefix(strings.ToLower(base.Hostname()), "www.") {
		return ""
	}
	normalized, err := NormalizeURL(resolved)
	if err != nil {
		return ""
	}
	return normalized
}
