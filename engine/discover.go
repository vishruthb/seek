package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"seek/corpus"
	"seek/ingest"
	"seek/llm"
	"seek/retrieve"
)

const (
	maxDiscoverThreads = 5
	maxDiscoverURLs    = 12
	maxWebResults      = 5
	minHNComments      = 10
	questionsPerSite   = 2
)

// hosts whose pages are not readable prose for seek's extractor.
var unreadableHosts = []string{
	"youtube.com", "youtu.be", "twitter.com", "x.com", "vimeo.com", "facebook.com", "instagram.com",
	"linkedin.com", "tiktok.com", "spotify.com",
}

var unreadableSuffixes = []string{".pdf", ".mp4", ".mp3", ".png", ".jpg", ".jpeg", ".gif", ".zip", ".ppt", ".pptx", ".doc", ".docx"}

var planSystemPrompt = `You turn a question into search queries that will find first-hand explanations: essays, engineering write-ups, forum discussions and expert answers.

Return one JSON object and nothing else:
{"keywords":["...","..."],"web":"...","sites":["..."]}

"keywords": two different keyword queries of 2 to 4 words for search engines that match words literally. Put the single most important term first. Use the words people writing about the topic would use, not the words of the question.
"web": one natural-language query for a general web search engine.
"sites": up to two Stack Exchange sites where this question is on topic, chosen only from this list, or [] if none fits: ` + siteList() + `.`

func siteList() string {
	sites := make([]string, 0, len(ingest.StackExchangeSites))
	for site := range ingest.StackExchangeSites {
		sites = append(sites, site)
	}
	sort.Strings(sites)
	return strings.Join(sites, ", ")
}

type searchPlan struct {
	Keywords []string `json:"keywords"`
	Web      string   `json:"web"`
	Sites    []string `json:"sites"`
}

// discover reads the web for a question: it plans search queries, asks the
// discovery providers for promising pages, threads and answers, and stores
// them in the local corpus within a fixed time budget. Whatever it reads
// stays in the corpus, so the next question on the topic is answered locally.
func (e *Engine) discover(ctx context.Context, question string, stems []string, reason string, emit func(Event)) WebReport {
	report := WebReport{Used: true, Reason: reason}
	emit(Event{Stage: StageDiscover, Message: "Reading the web: " + reason})

	plan := e.planSearch(ctx, question)
	report.Queries = append([]string{}, plan.Keywords...)
	if e.WebSearch != nil && plan.Web != "" {
		report.Queries = append(report.Queries, plan.Web)
	}
	emit(Event{Stage: StageDiscover, Message: "Searching for " + strings.Join(quoteAll(report.Queries), ", ")})

	budget := e.Config.WebTimeout
	if budget <= 0 {
		budget = defaultWebTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	sourceID, err := e.Store.DiscoveredSource()
	if err != nil {
		report.Read = append(report.Read, ReadDoc{Error: err.Error()})
		return report
	}

	var (
		mu   sync.Mutex
		read int
	)
	note := func(entry ReadDoc) {
		mu.Lock()
		defer mu.Unlock()
		report.Read = append(report.Read, entry)
		if entry.Error == "" {
			read++
			emit(Event{Stage: StageRead, Message: fmt.Sprintf("Read %s", shorten(firstNonEmpty(entry.Title, entry.URL), 72))})
		}
	}

	var wg sync.WaitGroup

	// Expert answers arrive through an API, already structured.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for _, doc := range e.findAnswers(ctx, plan) {
			stored, err := e.Store.UpsertDocument(sourceID, doc)
			entry := ReadDoc{URL: doc.URL, Title: doc.Title, Passages: stored.Passages, New: stored.Created}
			if err != nil {
				entry.Error = err.Error()
			}
			note(entry)
		}
	}()

	// Essays and discussion threads are fetched and extracted.
	wg.Add(1)
	go func() {
		defer wg.Done()
		urls := e.findURLs(ctx, plan)
		if len(urls) == 0 {
			return
		}
		emit(Event{Stage: StageRead, Message: fmt.Sprintf("Reading %d pages and discussions", len(urls))})
		ingester := &ingest.Ingester{Store: e.Store, Fetcher: e.Fetcher}
		ingester.IngestURLs(ctx, sourceID, urls, ingest.DiscoverFreshness(), func(doc ingest.DocResult) {
			entry := ReadDoc{URL: doc.URL, Title: doc.Title, Passages: doc.Passages, New: doc.Created}
			if doc.Err != nil {
				entry.Error = doc.Err.Error()
			}
			note(entry)
		})
	}()
	wg.Wait()

	if read == 0 {
		emit(Event{Stage: StageDiscover, Message: "No new sources found"})
		return report
	}
	_ = e.Store.RecordDiscovery(question, stems)
	return report
}

func (e *Engine) planSearch(ctx context.Context, question string) searchPlan {
	fallback := fallbackPlan(question)
	if e.LLM == nil {
		return fallback
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var plan searchPlan
	if !e.askJSON(ctx, planSystemPrompt, "QUESTION: "+question+"\n\nReturn the JSON object.", &plan) {
		return fallback
	}
	cleaned := searchPlan{Web: strings.Join(strings.Fields(plan.Web), " ")}
	for _, keywords := range plan.Keywords {
		keywords = strings.Join(strings.Fields(strings.Trim(strings.TrimSpace(keywords), "\"'“”")), " ")
		if keywords != "" && len(cleaned.Keywords) < 2 && len(strings.Fields(keywords)) <= 6 {
			cleaned.Keywords = append(cleaned.Keywords, keywords)
		}
	}
	if len(cleaned.Keywords) == 0 {
		cleaned.Keywords = fallback.Keywords
	}
	if cleaned.Web == "" || len(cleaned.Web) > 300 {
		cleaned.Web = fallback.Web
	}
	for _, site := range plan.Sites {
		site = strings.ToLower(strings.TrimSpace(site))
		if _, ok := ingest.StackExchangeSites[site]; ok && len(cleaned.Sites) < 2 {
			cleaned.Sites = append(cleaned.Sites, site)
		}
	}
	return cleaned
}

// fallbackPlan builds queries without a model: the longest content words of
// a question are usually its most specific ones.
func fallbackPlan(question string) searchPlan {
	terms := retrieve.ParseQuery(question).Terms
	ranked := append([]string(nil), terms...)
	sort.SliceStable(ranked, func(i, j int) bool { return len(ranked[i]) > len(ranked[j]) })
	if len(ranked) > 3 {
		ranked = ranked[:3]
	}
	plan := searchPlan{Web: question}
	if len(ranked) > 0 {
		plan.Keywords = []string{strings.Join(ranked, " ")}
	}
	return plan
}

func (e *Engine) askJSON(ctx context.Context, system, user string, out any) bool {
	raw, err := llm.CompleteJSON(ctx, e.LLM, []llm.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	})
	if err != nil || raw == "" {
		return false
	}
	return json.Unmarshal([]byte(raw), out) == nil
}

// findAnswers searches the chosen Stack Exchange sites.
func (e *Engine) findAnswers(ctx context.Context, plan searchPlan) []corpus.NewDocument {
	if len(plan.Sites) == 0 || len(plan.Keywords) == 0 {
		return nil
	}
	var (
		wg   sync.WaitGroup
		docs = make([][]corpus.NewDocument, len(plan.Sites))
	)
	for idx, site := range plan.Sites {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, query := range plan.Keywords {
				found, err := e.Fetcher.SearchStackExchange(ctx, site, query, questionsPerSite)
				if err == nil && len(found) > 0 {
					docs[idx] = found
					return
				}
			}
		}()
	}
	wg.Wait()

	var out []corpus.NewDocument
	for _, found := range docs {
		out = append(out, found...)
	}
	return out
}

// findURLs asks the page-level providers in parallel and interleaves what
// they return, so no single provider dominates the reading list.
func (e *Engine) findURLs(ctx context.Context, plan searchPlan) []string {
	var (
		wg    sync.WaitGroup
		lists = make([][]string, 2)
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		lists[0] = e.findHN(ctx, plan.Keywords)
	}()
	if e.WebSearch != nil && plan.Web != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results, err := e.WebSearch.Search(ctx, plan.Web, maxWebResults)
			if err != nil {
				return
			}
			for _, result := range results {
				lists[1] = append(lists[1], result.URL)
			}
		}()
	}
	wg.Wait()

	seen := map[string]bool{}
	var urls []string
	for idx := 0; len(urls) < maxDiscoverURLs; idx++ {
		advanced := false
		for _, list := range lists {
			if idx >= len(list) {
				continue
			}
			advanced = true
			normalized, err := ingest.NormalizeURL(list[idx])
			if err != nil || seen[normalized] || !readable(normalized) {
				continue
			}
			seen[normalized] = true
			urls = append(urls, normalized)
			if len(urls) >= maxDiscoverURLs {
				break
			}
		}
		if !advanced {
			break
		}
	}
	return urls
}

// findHN returns discussion threads, each followed by the article it is about.
// Stories whose title matches come first; stories that only match through
// their comments fill the remaining slots, and only when several comments
// agree, since a single matching comment says little about a thread.
func (e *Engine) findHN(ctx context.Context, keywords []string) []string {
	if len(keywords) > 2 {
		keywords = keywords[:2]
	}
	var (
		wg        sync.WaitGroup
		byTitle   = make([][]ingest.HNStory, len(keywords))
		byComment = make([][]ingest.HNStory, len(keywords))
	)
	for idx, query := range keywords {
		wg.Add(2)
		go func() {
			defer wg.Done()
			byTitle[idx], _ = e.Fetcher.SearchHN(ctx, query, minHNComments, 6)
		}()
		go func() {
			defer wg.Done()
			stories, _ := e.Fetcher.SearchHNComments(ctx, query, 40)
			for _, story := range stories {
				if story.Comments >= 2 {
					byComment[idx] = append(byComment[idx], story)
				}
			}
		}()
	}
	wg.Wait()

	seen := map[int64]bool{}
	var urls []string
	threads := 0
	take := func(batches [][]ingest.HNStory, limit int) {
		for pos := 0; threads < limit; pos++ {
			advanced := false
			for _, batch := range batches {
				if pos >= len(batch) || threads >= limit {
					continue
				}
				advanced = true
				story := batch[pos]
				if seen[story.ID] {
					continue
				}
				seen[story.ID] = true
				threads++
				urls = append(urls, ingest.HNThreadURL(story.ID))
				if strings.TrimSpace(story.URL) != "" {
					urls = append(urls, story.URL)
				}
			}
			if !advanced {
				return
			}
		}
	}
	take(byTitle, maxDiscoverThreads-1)
	take(byComment, maxDiscoverThreads)
	take(byTitle, maxDiscoverThreads)
	return urls
}

func readable(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	for _, blocked := range unreadableHosts {
		if host == blocked || strings.HasSuffix(host, "."+blocked) {
			return false
		}
	}
	for _, suffix := range unreadableSuffixes {
		if strings.HasSuffix(strings.ToLower(u.Path), suffix) {
			return false
		}
	}
	return true
}

func quoteAll(values []string) []string {
	out := make([]string, len(values))
	for idx, value := range values {
		out[idx] = "“" + value + "”"
	}
	return out
}

func shorten(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + "…"
}
