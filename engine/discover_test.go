package engine

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"seek/llm"
)

func TestFallbackPlan(t *testing.T) {
	plan := fallbackPlan(question)
	if plan.Web != question {
		t.Errorf("web query = %q", plan.Web)
	}
	if len(plan.Keywords) != 1 {
		t.Fatalf("keywords = %q", plan.Keywords)
	}
	words := strings.Fields(plan.Keywords[0])
	if len(words) != 3 || words[0] != "microservices" {
		t.Errorf("the longest content words should lead the query: %q", plan.Keywords[0])
	}
	for _, word := range words {
		if word == "what" || word == "when" || word == "a" {
			t.Errorf("stopword %q in keywords", word)
		}
	}
	if len(plan.Sites) != 0 {
		t.Errorf("without a model no Stack Exchange site is guessed: %v", plan.Sites)
	}

	empty := fallbackPlan("what is it?")
	if len(empty.Keywords) != 0 || empty.Web != "what is it?" {
		t.Errorf("plan for a question with no content words = %+v", empty)
	}
}

func TestPlanSearchCleansModelOutput(t *testing.T) {
	model := &routedLLM{planner: reply(`Sure! {"keywords":["\"microservices   small team\"", "", "one two three four five six seven", "monolith first", "a third query"],
		"web":"  what goes wrong   when small teams adopt microservices ",
		"sites":["softwareengineering","NotASite"," StackOverflow ","serverfault"]}`)}
	eng := &Engine{LLM: model}

	plan := eng.planSearch(context.Background(), question)
	if want := []string{"microservices small team", "monolith first"}; !reflect.DeepEqual(plan.Keywords, want) {
		t.Errorf("keywords = %q, want %q", plan.Keywords, want)
	}
	if plan.Web != "what goes wrong when small teams adopt microservices" {
		t.Errorf("web = %q", plan.Web)
	}
	if want := []string{"softwareengineering", "stackoverflow"}; !reflect.DeepEqual(plan.Sites, want) {
		t.Errorf("sites should be limited to two known ones: %q", plan.Sites)
	}
	if !strings.Contains(model.lastUser("planner"), "QUESTION: "+question) {
		t.Errorf("planner prompt = %q", model.lastUser("planner"))
	}
}

func TestPlanSearchStripsQuotesInsideWhitespace(t *testing.T) {
	model := &routedLLM{planner: reply(`{"keywords":[" \"microservices small team\" "],"web":"x"}`)}
	plan := (&Engine{LLM: model}).planSearch(context.Background(), question)
	if want := []string{"microservices small team"}; !reflect.DeepEqual(plan.Keywords, want) {
		t.Errorf("keywords = %q, want %q", plan.Keywords, want)
	}
}

func TestPlanSearchFallsBack(t *testing.T) {
	want := fallbackPlan(question)

	if got := (&Engine{}).planSearch(context.Background(), question); !reflect.DeepEqual(got, want) {
		t.Errorf("no model: %+v", got)
	}
	failing := &Engine{LLM: &routedLLM{planner: func(string) (string, error) { return "", errors.New("down") }}}
	if got := failing.planSearch(context.Background(), question); !reflect.DeepEqual(got, want) {
		t.Errorf("model error: %+v", got)
	}
	garbage := &Engine{LLM: &routedLLM{planner: reply("I would search for microservices.")}}
	if got := garbage.planSearch(context.Background(), question); !reflect.DeepEqual(got, want) {
		t.Errorf("unreadable plan: %+v", got)
	}

	partial := &Engine{LLM: &routedLLM{planner: reply(`{"keywords":[],"web":"","sites":["not-a-real-site"]}`)}}
	got := partial.planSearch(context.Background(), question)
	if !reflect.DeepEqual(got.Keywords, want.Keywords) || got.Web != want.Web || len(got.Sites) != 0 {
		t.Errorf("missing fields should be filled from the fallback: %+v", got)
	}
}

func TestFindAnswersNeedsSitesAndKeywords(t *testing.T) {
	eng := &Engine{}
	if docs := eng.findAnswers(context.Background(), searchPlan{Keywords: []string{"microservices"}}); docs != nil {
		t.Errorf("no sites: %+v", docs)
	}
	if docs := eng.findAnswers(context.Background(), searchPlan{Sites: []string{"stackoverflow"}}); docs != nil {
		t.Errorf("no keywords: %+v", docs)
	}
}

func TestReadable(t *testing.T) {
	cases := map[string]bool{
		"https://example.com/post":               true,
		"https://notx.com/essay":                 true,
		"https://example.com/paper.pdf.html":     true,
		"https://news.ycombinator.com/item?id=1": true,
		"https://www.youtube.com/watch?v=abc":    false,
		"https://m.youtube.com/watch?v=abc":      false,
		"https://youtu.be/abc":                   false,
		"https://x.com/someone/status/1":         false,
		"https://twitter.com/someone":            false,
		"https://example.com/paper.PDF":          false,
		"https://example.com/talk.mp4?t=10":      false,
		"https://example.com/slides.pptx":        false,
		"https://example.com/diagram.png":        false,
		"://bad url":                             false,
	}
	for raw, want := range cases {
		if got := readable(raw); got != want {
			t.Errorf("readable(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestSmallHelpers(t *testing.T) {
	if got := quoteAll([]string{"a b", "c"}); !reflect.DeepEqual(got, []string{"“a b”", "“c”"}) {
		t.Errorf("quoteAll = %q", got)
	}
	if got := shorten("  one   two\nthree ", 40); got != "one two three" {
		t.Errorf("shorten = %q", got)
	}
	if got := shorten("naïve café résumé", 8); got != "naïve c…" || len([]rune(got)) != 8 {
		t.Errorf("shorten should count runes, got %q", got)
	}
	if got := hostOf("https://www.example.com/a/b"); got != "example.com" {
		t.Errorf("hostOf = %q", got)
	}
	if got := hostOf("seek:discovered"); got != "seek:discovered" {
		t.Errorf("hostOf of a non-URL = %q", got)
	}
	if got := siteList(); !strings.Contains(got, "softwareengineering") || !strings.HasPrefix(got, "academia, ai, ") {
		t.Errorf("site list should be sorted and complete: %q", got)
	}
	if !strings.Contains(planSystemPrompt, siteList()) {
		t.Error("the planner prompt should name the allowed sites")
	}
}

// flakyEmbedder fails while failing is set.
type flakyEmbedder struct {
	mu      sync.Mutex
	failing bool
	calls   int
}

func (f *flakyEmbedder) Name() string { return "fake/flaky" }

func (f *flakyEmbedder) Embed(_ context.Context, texts []string, _ llm.EmbedKind) ([][]float32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.failing {
		return nil, errors.New("model not found")
	}
	return make([][]float32, len(texts)), nil
}

func (f *flakyEmbedder) set(failing bool) {
	f.mu.Lock()
	f.failing = failing
	f.mu.Unlock()
}

func (f *flakyEmbedder) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func TestGuardEmbedderPausesAfterRepeatedFailures(t *testing.T) {
	if GuardEmbedder(nil) != nil {
		t.Fatal("a nil embedder must stay nil so retrieval knows semantic search is off")
	}

	inner := &flakyEmbedder{failing: true}
	guarded := GuardEmbedder(inner)
	if guarded.Name() != "fake/flaky" {
		t.Errorf("name = %q", guarded.Name())
	}
	ctx := context.Background()

	for attempt := 1; attempt <= 2; attempt++ {
		if _, err := guarded.Embed(ctx, []string{"x"}, llm.EmbedQuery); err == nil || err.Error() != "model not found" {
			t.Fatalf("attempt %d: err = %v", attempt, err)
		}
	}
	// The breaker is open: the backend is not called again.
	inner.set(false)
	_, err := guarded.Embed(ctx, []string{"x"}, llm.EmbedQuery)
	if err == nil || !strings.Contains(err.Error(), "semantic search paused") || !strings.Contains(err.Error(), "model not found") {
		t.Errorf("err = %v", err)
	}
	if inner.count() != 2 {
		t.Errorf("a paused embedder should not be called, got %d calls", inner.count())
	}
}

func TestGuardEmbedderSuccessResetsFailures(t *testing.T) {
	inner := &flakyEmbedder{failing: true}
	guarded := GuardEmbedder(inner)
	ctx := context.Background()

	guarded.Embed(ctx, []string{"x"}, llm.EmbedDocument)
	inner.set(false)
	if out, err := guarded.Embed(ctx, []string{"x", "y"}, llm.EmbedDocument); err != nil || len(out) != 2 {
		t.Fatalf("out=%v err=%v", out, err)
	}
	inner.set(true)
	guarded.Embed(ctx, []string{"x"}, llm.EmbedDocument)
	inner.set(false)
	if _, err := guarded.Embed(ctx, []string{"x"}, llm.EmbedDocument); err != nil {
		t.Errorf("isolated failures must not open the breaker: %v", err)
	}
	if inner.count() != 4 {
		t.Errorf("calls = %d", inner.count())
	}
}

func TestGuardEmbedderIgnoresCancellation(t *testing.T) {
	inner := &flakyEmbedder{failing: true}
	guarded := GuardEmbedder(inner)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	for attempt := 0; attempt < 4; attempt++ {
		guarded.Embed(cancelled, []string{"x"}, llm.EmbedQuery)
	}
	if inner.count() != 4 {
		t.Fatalf("a caller giving up says nothing about the backend; calls = %d", inner.count())
	}
	inner.set(false)
	if _, err := guarded.Embed(context.Background(), []string{"x"}, llm.EmbedQuery); err != nil {
		t.Errorf("the embedder should still be usable: %v", err)
	}
}
