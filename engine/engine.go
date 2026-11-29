// Package engine is seek's answer pipeline. One question takes one bounded
// path: search the local corpus, read the web only when the corpus is thin,
// let a model plan an arrangement of verbatim excerpts, check that plan, and
// return it with the passages it was built from.
package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"seek/compose"
	"seek/corpus"
	"seek/ingest"
	"seek/llm"
	"seek/retrieve"
	"seek/search"
)

const (
	WebAuto   = "auto"
	WebAlways = "always"
	WebNever  = "never"

	defaultWebTimeout = 10 * time.Second
)

type Config struct {
	Web        string        // WebAuto, WebAlways or WebNever
	WebTimeout time.Duration // budget for reading pages while answering
	Verify     bool
	Retrieve   retrieve.Options
}

type Engine struct {
	Store     *corpus.Store
	LLM       llm.LLMProvider
	Embedder  llm.Embedder          // optional; nil means lexical-only retrieval
	Fetcher   *ingest.Fetcher       // used when seek reads the web on its own
	WebSearch search.SearchProvider // optional general web search (Tavily)
	Config    Config
}

// Event is a progress update emitted while a question is being answered.
type Event struct {
	Stage   string `json:"stage"`
	Message string `json:"message"`
	// Passages is set once retrieval has settled, so a reader can start on
	// the raw evidence while the editor is still arranging it.
	Passages []PassageHit `json:"passages,omitempty"`
}

const (
	StageResolve  = "resolve"
	StageLocal    = "local"
	StageDiscover = "discover"
	StageRead     = "read"
	StageCompose  = "compose"
	StageVerify   = "verify"
	StageDone     = "done"
)

// Exchange is a previous question in the same conversation.
type Exchange struct {
	Question string `json:"question"`
}

type Request struct {
	Question string
	History  []Exchange
	Web      string // overrides Config.Web when set
	NoVerify bool
}

// PassageHit is a retrieved passage in a form suitable for display.
type PassageHit struct {
	ID        int64   `json:"id"`
	Label     string  `json:"label"`
	Text      string  `json:"text"`
	Kind      string  `json:"kind"`
	Section   string  `json:"section,omitempty"`
	Author    string  `json:"author,omitempty"`
	Title     string  `json:"title"`
	URL       string  `json:"url"`
	Permalink string  `json:"permalink"`
	Domain    string  `json:"domain"`
	Published string  `json:"published,omitempty"`
	DocKind   string  `json:"doc_kind"`
	Score     float64 `json:"score"`
	Before    string  `json:"before,omitempty"`
	After     string  `json:"after,omitempty"`
	Parent    string  `json:"parent,omitempty"`
}

type ReadDoc struct {
	URL      string `json:"url"`
	Title    string `json:"title,omitempty"`
	Passages int    `json:"passages"`
	New      bool   `json:"new"`
	Error    string `json:"error,omitempty"`
}

type WebReport struct {
	Used    bool      `json:"used"`
	Reason  string    `json:"reason,omitempty"`
	Queries []string  `json:"queries,omitempty"`
	Read    []ReadDoc `json:"read,omitempty"`
}

type Timing struct {
	ResolveMs  int64 `json:"resolve_ms"`
	RetrieveMs int64 `json:"retrieve_ms"`
	WebMs      int64 `json:"web_ms"`
	ComposeMs  int64 `json:"compose_ms"`
	VerifyMs   int64 `json:"verify_ms"`
	TotalMs    int64 `json:"total_ms"`
}

type Result struct {
	Question  string            `json:"question"` // as asked
	Resolved  string            `json:"resolved"` // standalone form used for retrieval
	Answer    *compose.Answer   `json:"answer"`
	Passages  []PassageHit      `json:"passages"`
	Web       WebReport         `json:"web"`
	Coverage  retrieve.Coverage `json:"coverage"`
	Retrieval retrieve.Stats    `json:"retrieval"`
	Timing    Timing            `json:"timing"`
	Model     string            `json:"model,omitempty"`
	Embedding string            `json:"embedding,omitempty"`
}

func (e *Engine) retriever() *retrieve.Retriever {
	return &retrieve.Retriever{Store: e.Store, Embedder: e.Embedder}
}

// Search returns the best local passages for a question without calling a
// language model. It is the instant, read-it-yourself view of the corpus.
func (e *Engine) Search(ctx context.Context, question string) (*Result, error) {
	started := time.Now()
	found, err := e.retriever().Search(ctx, question, e.Config.Retrieve)
	if err != nil {
		return nil, err
	}
	result := &Result{Question: question, Resolved: question, Coverage: found.Coverage, Retrieval: found.Stats}
	result.Passages = hits(found.Evidence)
	result.Timing.RetrieveMs = time.Since(started).Milliseconds()
	result.Timing.TotalMs = result.Timing.RetrieveMs
	e.describe(result)
	return result, nil
}

// Peek returns the passages that match a question's words, using only the
// lexical index: no model, no embedding call, no network. It is fast enough
// to run on every keystroke.
func (e *Engine) Peek(ctx context.Context, question string) (*Result, error) {
	started := time.Now()
	lexical := &retrieve.Retriever{Store: e.Store}
	found, err := lexical.Search(ctx, question, retrieve.Options{SelectK: 4, PerDoc: 1, RerankK: 20, LexicalK: 40})
	if err != nil {
		return nil, err
	}
	result := &Result{Question: question, Resolved: question, Coverage: found.Coverage, Retrieval: found.Stats}
	result.Passages = hits(found.Evidence)
	result.Timing.RetrieveMs = time.Since(started).Milliseconds()
	result.Timing.TotalMs = result.Timing.RetrieveMs
	return result, nil
}

// Ask answers a question. emit may be nil. When composing fails the partial
// result (question, passages, web report) is returned alongside the error so
// callers can still show what was found.
func (e *Engine) Ask(ctx context.Context, req Request, emit func(Event)) (*Result, error) {
	if emit == nil {
		emit = func(Event) {}
	}
	question := strings.TrimSpace(req.Question)
	if question == "" {
		return nil, errors.New("question is empty")
	}
	started := time.Now()
	result := &Result{Question: question, Resolved: question}
	e.describe(result)
	defer func() { result.Timing.TotalMs = time.Since(started).Milliseconds() }()

	// 1. Fold conversational context into a standalone question.
	if len(req.History) > 0 && e.LLM != nil {
		emit(Event{Stage: StageResolve, Message: "Reading the question in context"})
		start := time.Now()
		result.Resolved = e.resolve(ctx, req.History, question)
		result.Timing.ResolveMs = time.Since(start).Milliseconds()
	}

	// 2. Search what seek has already read.
	emit(Event{Stage: StageLocal, Message: "Searching your library"})
	start := time.Now()
	found, err := e.retriever().Search(ctx, result.Resolved, e.Config.Retrieve)
	if err != nil {
		return result, err
	}
	result.Timing.RetrieveMs = time.Since(start).Milliseconds()
	e.record(result, found)

	// 3. Read the web first only when the corpus clearly has nothing, or
	// when asked to. Otherwise the corpus gets the first attempt.
	mode := strings.ToLower(firstNonEmpty(req.Web, e.Config.Web, WebAuto))
	webAllowed := e.Fetcher != nil && mode != WebNever
	remembered := e.recentlyDiscovered(found.Query.Stems)
	readWeb := func(reason string) error {
		start := time.Now()
		result.Web = e.discover(ctx, result.Resolved, found.Query.Stems, reason, emit)
		result.Timing.WebMs += time.Since(start).Milliseconds()
		if err := ctx.Err(); err != nil {
			return err
		}
		start = time.Now()
		again, err := e.retriever().Search(ctx, result.Resolved, e.Config.Retrieve)
		if err != nil {
			return err
		}
		found = again
		result.Timing.RetrieveMs += time.Since(start).Milliseconds()
		e.record(result, found)
		return nil
	}
	switch {
	case !webAllowed:
	case mode == WebAlways:
		if err := readWeb("web reading is set to always"); err != nil {
			return result, err
		}
	case !found.Coverage.Sufficient && !remembered:
		reason := fmt.Sprintf("your library has only %d on-topic passage(s)", found.Coverage.Strong)
		if found.Coverage.Strong == 0 {
			reason = "nothing in your library covers this yet"
		}
		if err := readWeb(reason); err != nil {
			return result, err
		}
	}

	if e.LLM == nil {
		return result, errors.New("no language model configured")
	}

	// 4. One editorial call: plan the arrangement of excerpts.
	plan := func() (*compose.Pack, error) {
		emit(Event{
			Stage:    StageCompose,
			Message:  fmt.Sprintf("Choosing sentences from %d passages", len(found.Evidence)),
			Passages: result.Passages,
		})
		start := time.Now()
		pack := compose.NewPack(found.Evidence)
		answer, err := compose.Plan(ctx, e.LLM, result.Resolved, pack)
		result.Timing.ComposeMs += time.Since(start).Milliseconds()
		if err != nil {
			return nil, err
		}
		result.Answer = answer
		return pack, nil
	}
	pack, err := plan()
	if err != nil {
		return result, err
	}

	// The editor is the real judge of coverage. If the corpus could not
	// answer and the web has not been read for this question, read it once
	// and compose again.
	if webAllowed && mode == WebAuto && !result.Web.Used && !remembered && needsMore(result.Answer) {
		if err := readWeb("your library did not answer this"); err != nil {
			return result, err
		}
		if pack, err = plan(); err != nil {
			return result, err
		}
	}
	answer := result.Answer

	// 5. One verification call: check the composition against its sources.
	if e.Config.Verify && !req.NoVerify && !answer.Empty() {
		emit(Event{Stage: StageVerify, Message: "Checking the answer against its sources"})
		start = time.Now()
		compose.Verify(ctx, e.LLM, answer, pack)
		result.Timing.VerifyMs = time.Since(start).Milliseconds()
		if err := ctx.Err(); err != nil {
			return result, err
		}
	}
	answer.Question = question

	emit(Event{Stage: StageDone, Message: "Done"})
	return result, nil
}

func (e *Engine) record(result *Result, found *retrieve.Result) {
	result.Coverage = found.Coverage
	result.Retrieval = found.Stats
	result.Passages = hits(found.Evidence)
}

// needsMore reports whether an answer is thin enough to justify reading the
// web: no excerpts at all, or a single excerpt with an acknowledged gap.
func needsMore(answer *compose.Answer) bool {
	quotes := 0
	for _, block := range answer.Blocks {
		if block.Type == compose.BlockQuote {
			quotes++
		}
	}
	return quotes == 0 || (quotes < 2 && answer.Gap != "")
}

func (e *Engine) describe(result *Result) {
	if e.LLM != nil {
		result.Model = e.LLM.Name()
	}
	if e.Embedder != nil {
		result.Embedding = e.Embedder.Name()
	}
}

// recentlyDiscovered reports whether the web was already read for a similar
// question while those pages are still fresh. Reading again would fetch the
// same pages; the corpus is the faster place to look.
func (e *Engine) recentlyDiscovered(stems []string) bool {
	if len(stems) == 0 {
		return false
	}
	past, err := e.Store.RecentDiscoveries(time.Now().Add(-ingest.DiscoverFreshness()))
	if err != nil {
		return false
	}
	want := map[string]bool{}
	for _, stem := range stems {
		want[stem] = true
	}
	for _, other := range past {
		shared := 0
		for _, stem := range other {
			if want[stem] {
				shared++
			}
		}
		union := len(want) + len(other) - shared
		if union > 0 && float64(shared)/float64(union) >= 0.6 {
			return true
		}
	}
	return false
}

const resolveSystemPrompt = `Rewrite the user's latest question so it can be understood without the earlier questions. Keep it one sentence, keep the user's wording where possible, and add only what is needed to resolve references such as "it", "that" or "what about". If the latest question already stands alone, return it unchanged. Return one JSON object: {"question":"..."}`

func (e *Engine) resolve(ctx context.Context, history []Exchange, question string) string {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	var b strings.Builder
	b.WriteString("Earlier questions:\n")
	start := max(0, len(history)-4)
	for _, exchange := range history[start:] {
		fmt.Fprintf(&b, "- %s\n", strings.TrimSpace(exchange.Question))
	}
	fmt.Fprintf(&b, "\nLatest question: %s\n\nReturn the JSON object.", question)

	var reply struct {
		Question string `json:"question"`
	}
	if !e.askJSON(ctx, resolveSystemPrompt, b.String(), &reply) {
		return question
	}
	resolved := strings.Join(strings.Fields(reply.Question), " ")
	if resolved == "" || len(resolved) > 400 {
		return question
	}
	return resolved
}

func hits(evidence []retrieve.Evidence) []PassageHit {
	out := make([]PassageHit, 0, len(evidence))
	for idx, ev := range evidence {
		hit := PassageHit{
			ID:        ev.Passage.ID,
			Label:     fmt.Sprintf("P%d", idx+1),
			Text:      ev.Passage.Text,
			Kind:      ev.Passage.Kind,
			Section:   ev.Passage.Heading,
			Author:    firstNonEmpty(ev.Passage.Author, ev.Doc.Author),
			Title:     ev.Doc.Title,
			URL:       ev.Doc.URL,
			Permalink: firstNonEmpty(ev.Passage.Permalink, ev.Doc.URL),
			Domain:    hostOf(ev.Doc.URL),
			DocKind:   ev.Doc.Kind,
			Score:     ev.Score,
			Before:    retrieve.ContextSnippet(ev.Prev, true),
			After:     retrieve.ContextSnippet(ev.Next, false),
			Parent:    retrieve.ContextSnippet(ev.Parent, false),
		}
		if !ev.Doc.PublishedAt.IsZero() {
			hit.Published = ev.Doc.PublishedAt.Format("2006-01-02")
		}
		out = append(out, hit)
	}
	return out
}

func hostOf(raw string) string {
	if _, rest, ok := strings.Cut(raw, "://"); ok {
		host, _, _ := strings.Cut(rest, "/")
		return strings.TrimPrefix(host, "www.")
	}
	return raw
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
