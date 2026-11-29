package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"seek/corpus"
)

const (
	hnAPI              = "https://hn.algolia.com/api/v1"
	hnMaxComments      = 120
	hnMaxDepth         = 3
	hnMinCommentBytes  = 80
	hnRepliesPerParent = 6
)

var hnItemRE = regexp.MustCompile(`^(?:https?://)?news\.ycombinator\.com/item\?id=(\d+)`)

// HNItem mirrors the Algolia item API: a story or comment with its replies.
type HNItem struct {
	ID        int64    `json:"id"`
	Type      string   `json:"type"`
	Author    string   `json:"author"`
	Title     string   `json:"title"`
	URL       string   `json:"url"`
	Text      string   `json:"text"`
	CreatedAt string   `json:"created_at"`
	Points    int      `json:"points"`
	Children  []HNItem `json:"children"`
}

// HNStoryID extracts the story id from "hn:123" or an item URL.
func HNStoryID(ref string) (int64, bool) {
	ref = strings.TrimSpace(ref)
	if rest, ok := strings.CutPrefix(strings.ToLower(ref), "hn:"); ok {
		id, err := strconv.ParseInt(rest, 10, 64)
		return id, err == nil && id > 0
	}
	if match := hnItemRE.FindStringSubmatch(ref); match != nil {
		id, err := strconv.ParseInt(match[1], 10, 64)
		return id, err == nil && id > 0
	}
	return 0, false
}

func HNThreadURL(id int64) string {
	return "https://news.ycombinator.com/item?id=" + strconv.FormatInt(id, 10)
}

// FetchHNThread loads a Hacker News discussion through the public Algolia API.
func (f *Fetcher) FetchHNThread(ctx context.Context, storyID int64) (corpus.NewDocument, string, error) {
	body, err := f.GetJSON(ctx, fmt.Sprintf("%s/items/%d", hnAPI, storyID))
	if err != nil {
		return corpus.NewDocument{}, "", err
	}
	var item HNItem
	if err := json.Unmarshal(body, &item); err != nil {
		return corpus.NewDocument{}, "", fmt.Errorf("decode HN item %d: %w", storyID, err)
	}
	doc, err := ThreadFromHN(item)
	return doc, strings.TrimSpace(item.URL), err
}

// ThreadFromHN flattens a discussion into passages. Each paragraph of a
// comment is a passage that remembers its author, its permalink and the
// comment it replies to, so a quoted reply can be shown with what prompted it.
func ThreadFromHN(story HNItem) (corpus.NewDocument, error) {
	if story.ID == 0 {
		return corpus.NewDocument{}, errors.New("HN item has no id")
	}
	doc := corpus.NewDocument{
		URL:         HNThreadURL(story.ID),
		Kind:        corpus.DocThread,
		Title:       collapseSpace(story.Title),
		Author:      story.Author,
		Site:        "Hacker News",
		PublishedAt: parseDate(story.CreatedAt),
	}
	if doc.Title == "" {
		doc.Title = "Hacker News discussion " + strconv.FormatInt(story.ID, 10)
	}

	seen := map[string]bool{}
	comments := 0
	add := func(item HNItem, parentOrdinal int) int {
		first := -1
		for _, block := range postBlocks(item.Text, corpus.KindComment) {
			key := corpus.TextHash(block.Text)
			if seen[key] {
				continue
			}
			seen[key] = true
			block.Group = int(item.ID)
			block.Author = item.Author
			block.Permalink = HNThreadURL(item.ID)
			block.ParentOrdinal = parentOrdinal
			if first < 0 {
				first = len(doc.Passages)
			}
			doc.Passages = append(doc.Passages, block)
		}
		return first
	}

	// "Ask HN" style posts carry their own text.
	add(story, -1)

	var visit func(items []HNItem, parentOrdinal, depth int)
	visit = func(items []HNItem, parentOrdinal, depth int) {
		kept := 0
		for _, item := range items {
			if comments >= hnMaxComments || len(doc.Passages) >= maxPassagesPerDoc {
				return
			}
			if depth > 0 && kept >= hnRepliesPerParent {
				return
			}
			if strings.TrimSpace(item.Author) == "" || len(item.Text) < hnMinCommentBytes {
				continue
			}
			first := add(item, parentOrdinal)
			if first < 0 {
				continue
			}
			comments++
			kept++
			if depth+1 < hnMaxDepth {
				visit(item.Children, first, depth+1)
			}
		}
	}
	visit(story.Children, -1, 0)

	if len(doc.Passages) == 0 {
		return corpus.NewDocument{}, ErrNoContent
	}
	return doc, nil
}

// postBlocks parses the HTML of one forum post (a comment, a question, an
// answer) into passages of the given kind.
func postBlocks(fragment, kind string) []corpus.NewPassage {
	if strings.TrimSpace(fragment) == "" {
		return nil
	}
	context := &html.Node{Type: html.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := html.ParseFragment(bytes.NewReader([]byte(fragment)), context)
	if err != nil {
		return nil
	}
	root := &html.Node{Type: html.ElementNode, DataAtom: atom.Div, Data: "div"}
	for _, node := range nodes {
		root.AppendChild(node)
	}

	ex := newExtractor(root)
	ex.walk(root)
	ex.flush()

	// Posts are short and conversational, so consecutive paragraphs are kept
	// together as one passage. Text a post quotes from someone else ("> ..."
	// lines, block quotes) is dropped: it is not the poster's own words and
	// would be misattributed.
	var (
		out    []corpus.NewPassage
		merged []string
		size   int
	)
	flush := func() {
		if len(merged) > 0 {
			out = append(out, corpus.NewPassage{Kind: kind, Text: strings.Join(merged, "\n"), ParentOrdinal: -1})
		}
		merged, size = nil, 0
	}
	for _, passage := range ex.passages {
		text := strings.TrimSpace(passage.Text)
		if text == "" || passage.Kind == corpus.KindQuote || strings.HasPrefix(text, ">") || strings.HasPrefix(text, "&gt;") {
			continue
		}
		if passage.Kind == corpus.KindCode {
			flush()
			passage.Heading = ""
			out = append(out, passage)
			continue
		}
		for _, piece := range splitLongPassage(corpus.NewPassage{Kind: corpus.KindPara, Text: text}) {
			if size+len(piece.Text) > targetSplitBytes && len(merged) > 0 {
				flush()
			}
			merged = append(merged, piece.Text)
			size += len(piece.Text)
		}
	}
	flush()

	kept := out[:0]
	for _, passage := range out {
		if passage.Kind == corpus.KindCode || len(passage.Text) >= 40 {
			kept = append(kept, passage)
		}
	}
	return kept
}

// HNStory is a search hit from the Algolia story index.
type HNStory struct {
	ID       int64
	Title    string
	URL      string
	Points   int
	Comments int
}

// SearchHN finds discussed stories matching the query. Algolia requires every
// query word to match unless it is listed as optional, so all words after the
// first are optional: results must be about the lead term and are ranked
// higher the more of the rest they mention.
func (f *Fetcher) SearchHN(ctx context.Context, query string, minComments, limit int) ([]HNStory, error) {
	words := strings.Fields(query)
	if len(words) == 0 {
		return nil, nil
	}
	params := url.Values{}
	params.Set("query", query)
	params.Set("tags", "story")
	params.Set("hitsPerPage", strconv.Itoa(limit))
	if len(words) > 1 {
		params.Set("optionalWords", strings.Join(words[1:], " "))
	}
	if minComments > 0 {
		params.Set("numericFilters", "num_comments>"+strconv.Itoa(minComments))
	}
	body, err := f.GetJSON(ctx, hnAPI+"/search?"+params.Encode())
	if err != nil {
		return nil, err
	}
	var resp struct {
		Hits []struct {
			ObjectID    string `json:"objectID"`
			Title       string `json:"title"`
			URL         string `json:"url"`
			Points      int    `json:"points"`
			NumComments int    `json:"num_comments"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode HN search: %w", err)
	}
	stories := make([]HNStory, 0, len(resp.Hits))
	for _, hit := range resp.Hits {
		id, err := strconv.ParseInt(hit.ObjectID, 10, 64)
		if err != nil {
			continue
		}
		stories = append(stories, HNStory{ID: id, Title: hit.Title, URL: hit.URL, Points: hit.Points, Comments: hit.NumComments})
	}
	return stories, nil
}

// SearchHNComments finds stories whose comments discuss the query, ordered by
// how many matching comments each has. First-hand accounts often live in the
// comments of a story whose title never mentions the topic.
func (f *Fetcher) SearchHNComments(ctx context.Context, query string, limit int) ([]HNStory, error) {
	params := url.Values{}
	params.Set("query", query)
	params.Set("tags", "comment")
	params.Set("hitsPerPage", strconv.Itoa(limit))
	body, err := f.GetJSON(ctx, hnAPI+"/search?"+params.Encode())
	if err != nil {
		return nil, err
	}
	var resp struct {
		Hits []struct {
			StoryID    int64  `json:"story_id"`
			StoryTitle string `json:"story_title"`
			StoryURL   string `json:"story_url"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode HN comment search: %w", err)
	}
	var (
		order  []int64
		byID   = map[int64]*HNStory{}
		counts = map[int64]int{}
	)
	for _, hit := range resp.Hits {
		if hit.StoryID == 0 {
			continue
		}
		if byID[hit.StoryID] == nil {
			byID[hit.StoryID] = &HNStory{ID: hit.StoryID, Title: hit.StoryTitle, URL: hit.StoryURL}
			order = append(order, hit.StoryID)
		}
		counts[hit.StoryID]++
	}
	sort.SliceStable(order, func(i, j int) bool { return counts[order[i]] > counts[order[j]] })
	stories := make([]HNStory, 0, len(order))
	for _, id := range order {
		story := *byID[id]
		story.Comments = counts[id]
		stories = append(stories, story)
	}
	return stories, nil
}
