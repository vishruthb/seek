package engine

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"seek/compose"
	"seek/corpus"
	"seek/llm"
)

// routedLLM answers according to which of the pipeline's prompts it is given.
type routedLLM struct {
	mu       sync.Mutex
	editor   func(user string) (string, error)
	verifier func(user string) (string, error)
	resolver func(user string) (string, error)
	planner  func(user string) (string, error)
	delay    time.Duration

	roles []string
	users map[string][]string
}

func (r *routedLLM) Name() string { return "fake/routed" }

func (r *routedLLM) StreamChat(_ context.Context, messages []llm.Message, _ llm.StreamCallback) (string, error) {
	system, user := messages[0].Content, messages[len(messages)-1].Content
	role, handler := "unknown", (func(string) (string, error))(nil)
	switch {
	case strings.Contains(system, "fact-checking editor"):
		role, handler = "verifier", r.verifier
	case strings.Contains(system, "You are an editor"):
		role, handler = "editor", r.editor
	case strings.Contains(system, "Rewrite the user's latest question"):
		role, handler = "resolver", r.resolver
	case strings.Contains(system, "search queries"):
		role, handler = "planner", r.planner
	}
	r.mu.Lock()
	r.roles = append(r.roles, role)
	if r.users == nil {
		r.users = map[string][]string{}
	}
	r.users[role] = append(r.users[role], user)
	r.mu.Unlock()

	if r.delay > 0 {
		time.Sleep(r.delay)
	}
	if handler == nil {
		return "", errors.New("routedLLM: no handler for " + role)
	}
	return handler(user)
}

func (r *routedLLM) called(role string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.users[role])
}

func (r *routedLLM) lastUser(role string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.users[role]) == 0 {
		return ""
	}
	return r.users[role][len(r.users[role])-1]
}

func reply(text string) func(string) (string, error) {
	return func(string) (string, error) { return text, nil }
}

const (
	twoQuotes = `{"blocks":[{"type":"quote","sentences":["P1.S1"],"emphasize":["P1.S1"]},{"type":"connection","text":"Another account differs."},{"type":"quote","sentences":["P2.S1"]}],"gap":""}`
	allFine   = `{"blocks":[],"answers_question":"yes","gap":""}`
	question  = "What breaks when a small team adopts microservices?"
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

func seededStore(t *testing.T) *corpus.Store {
	t.Helper()
	store := openStore(t)
	sourceID, err := store.EnsureSource(corpus.SourcePage, "https://example.com/", "Example")
	if err != nil {
		t.Fatal(err)
	}
	docs := []corpus.NewDocument{
		{
			URL: "https://www.example.com/leaving", Title: "Leaving microservices", Author: "Ada", Site: "example.com",
			PublishedAt: time.Date(2021, 3, 4, 0, 0, 0, 0, time.UTC),
			Passages: []corpus.NewPassage{
				{Text: "We adopted microservices with a small team of five engineers, mostly because the conference talks made it sound like the obvious way to build software.", ParentOrdinal: -1},
				{Text: "What breaks first is the deploy: every release needed coordination across twelve repositories, and the small team could not keep up with the work.", ParentOrdinal: -1, Heading: "What went wrong"},
			},
		},
		{
			URL: "https://news.example.org/item?id=1", Kind: corpus.DocThread, Title: "Ask: microservices for small teams?", Site: "Example News",
			Passages: []corpus.NewPassage{
				{Text: "For a small team microservices mostly add operational overhead, in my experience, because nobody has the time to run the platform they depend on.", Kind: corpus.KindComment, Group: 1, ParentOrdinal: -1, Author: "alice", Permalink: "https://news.example.org/item?id=11"},
				{Text: "We found the opposite: a small team that adopts microservices does fine when the platform underneath is fully managed by someone else.", Kind: corpus.KindComment, Group: 2, ParentOrdinal: 0, Author: "bob", Permalink: "https://news.example.org/item?id=12"},
			},
		},
	}
	for _, doc := range docs {
		if _, err := store.UpsertDocument(sourceID, doc); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func stages(events []Event) []string {
	out := make([]string, len(events))
	for idx, event := range events {
		out[idx] = event.Stage
	}
	return out
}

func TestAskLocalPipeline(t *testing.T) {
	model := &routedLLM{editor: reply(twoQuotes), verifier: reply(allFine), delay: 3 * time.Millisecond}
	eng := &Engine{Store: seededStore(t), LLM: model, Config: Config{Web: WebNever, Verify: true}}

	var events []Event
	result, err := eng.Ask(context.Background(), Request{Question: "  " + question + "  "}, func(event Event) { events = append(events, event) })
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{StageLocal, StageCompose, StageVerify, StageDone}; !reflect.DeepEqual(stages(events), want) {
		t.Errorf("stages = %v, want %v", stages(events), want)
	}
	for _, event := range events {
		if event.Message == "" {
			t.Errorf("event without a message: %+v", event)
		}
	}
	if !reflect.DeepEqual(model.roles, []string{"editor", "verifier"}) {
		t.Errorf("the normal path is one editorial call and one verification call, got %v", model.roles)
	}

	if result.Question != question || result.Resolved != question || result.Model != "fake/routed" || result.Embedding != "" {
		t.Errorf("result header = %q / %q / %q / %q", result.Question, result.Resolved, result.Model, result.Embedding)
	}
	if result.Web.Used {
		t.Errorf("web must not be read when it is set to never: %+v", result.Web)
	}
	if len(result.Passages) < 2 {
		t.Fatalf("passages = %+v", result.Passages)
	}
	for idx, hit := range result.Passages {
		if hit.ID == 0 || hit.Text == "" || hit.Title == "" || hit.URL == "" || hit.Permalink == "" || hit.Domain == "" {
			t.Errorf("incomplete passage hit: %+v", hit)
		}
		if hit.Label != "P"+string(rune('1'+idx)) {
			t.Errorf("label = %q at %d", hit.Label, idx)
		}
	}

	answer := result.Answer
	if answer == nil || answer.Empty() || answer.Question != question {
		t.Fatalf("answer = %+v", answer)
	}
	if !answer.Check.Verified || len(answer.Blocks) != 3 || len(answer.Sources) == 0 {
		t.Errorf("answer = %+v", answer)
	}
	// Excerpts come from the corpus, word for word.
	quoted := answer.Blocks[0].Sentences[0].Text
	if !strings.Contains(result.Passages[0].Text, quoted) {
		t.Errorf("excerpt %q is not part of passage P1 %q", quoted, result.Passages[0].Text)
	}

	timing := result.Timing
	if timing.ComposeMs < 1 || timing.VerifyMs < 1 || timing.WebMs != 0 || timing.ResolveMs != 0 {
		t.Errorf("timing = %+v", timing)
	}
	if timing.TotalMs < timing.ComposeMs+timing.VerifyMs {
		t.Errorf("total %dms is less than its parts: %+v", timing.TotalMs, timing)
	}
	if result.Retrieval.Lexical == 0 {
		t.Errorf("retrieval stats = %+v", result.Retrieval)
	}
}

func TestAskSkipsVerification(t *testing.T) {
	store := seededStore(t)

	off := &routedLLM{editor: reply(twoQuotes)}
	result, err := (&Engine{Store: store, LLM: off, Config: Config{Web: WebNever, Verify: false}}).Ask(context.Background(), Request{Question: question}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if off.called("verifier") != 0 || result.Answer.Check.Verified || result.Timing.VerifyMs != 0 {
		t.Errorf("verify=false still verified: roles=%v check=%+v", off.roles, result.Answer.Check)
	}

	perRequest := &routedLLM{editor: reply(twoQuotes)}
	var events []Event
	result, err = (&Engine{Store: store, LLM: perRequest, Config: Config{Web: WebNever, Verify: true}}).
		Ask(context.Background(), Request{Question: question, NoVerify: true}, func(event Event) { events = append(events, event) })
	if err != nil {
		t.Fatal(err)
	}
	if perRequest.called("verifier") != 0 || result.Answer.Check.Verified {
		t.Errorf("NoVerify still verified: %v", perRequest.roles)
	}
	if want := []string{StageLocal, StageCompose, StageDone}; !reflect.DeepEqual(stages(events), want) {
		t.Errorf("stages = %v", stages(events))
	}
	if result.Answer.Question != question {
		t.Errorf("answer question = %q", result.Answer.Question)
	}
}

func TestAskResolvesFollowUps(t *testing.T) {
	const resolved = "What breaks when small teams adopt microservices?"
	model := &routedLLM{
		resolver: reply(`{"question":"  What breaks when small teams   adopt microservices? "}`),
		editor:   reply(twoQuotes),
		verifier: reply(allFine),
	}
	eng := &Engine{Store: seededStore(t), LLM: model, Config: Config{Web: WebNever, Verify: true}}

	var events []Event
	result, err := eng.Ask(context.Background(), Request{
		Question: "what breaks for small teams?",
		History:  []Exchange{{Question: "What are microservices?"}, {Question: "Who uses them?"}},
	}, func(event Event) { events = append(events, event) })
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{StageResolve, StageLocal, StageCompose, StageVerify, StageDone}; !reflect.DeepEqual(stages(events), want) {
		t.Errorf("stages = %v", stages(events))
	}
	if result.Question != "what breaks for small teams?" || result.Resolved != resolved {
		t.Errorf("question = %q, resolved = %q", result.Question, result.Resolved)
	}
	if result.Answer.Question != "what breaks for small teams?" {
		t.Errorf("the answer should carry the question as the user asked it: %q", result.Answer.Question)
	}

	resolverPrompt := model.lastUser("resolver")
	for _, want := range []string{"- What are microservices?", "- Who uses them?", "Latest question: what breaks for small teams?"} {
		if !strings.Contains(resolverPrompt, want) {
			t.Errorf("resolver prompt is missing %q:\n%s", want, resolverPrompt)
		}
	}
	if !strings.Contains(model.lastUser("editor"), "QUESTION: "+resolved) {
		t.Errorf("the editor should see the standalone question:\n%s", model.lastUser("editor"))
	}
	if !strings.Contains(model.lastUser("verifier"), "QUESTION: "+resolved) {
		t.Errorf("the verifier should see the standalone question:\n%s", model.lastUser("verifier"))
	}
	// "microservices" only reaches retrieval through the rewritten question.
	if len(result.Passages) == 0 {
		t.Error("retrieval should use the standalone question")
	}
}

func TestAskFollowUpFallsBackToQuestionAsAsked(t *testing.T) {
	store := seededStore(t)
	history := []Exchange{{Question: "What are microservices?"}}

	for name, resolver := range map[string]func(string) (string, error){
		"model error":   func(string) (string, error) { return "", errors.New("overloaded") },
		"not json":      reply("It already stands alone."),
		"empty rewrite": reply(`{"question":"   "}`),
		"runaway":       reply(`{"question":"` + strings.Repeat("very long ", 60) + `"}`),
	} {
		t.Run(name, func(t *testing.T) {
			model := &routedLLM{resolver: resolver, editor: reply(twoQuotes), verifier: reply(allFine)}
			eng := &Engine{Store: store, LLM: model, Config: Config{Web: WebNever, Verify: true}}
			result, err := eng.Ask(context.Background(), Request{Question: question, History: history}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if result.Resolved != question {
				t.Errorf("resolved = %q", result.Resolved)
			}
		})
	}

	// Without history the resolver is never consulted.
	model := &routedLLM{editor: reply(twoQuotes), verifier: reply(allFine)}
	if _, err := (&Engine{Store: store, LLM: model, Config: Config{Web: WebNever, Verify: true}}).Ask(context.Background(), Request{Question: question}, nil); err != nil {
		t.Fatal(err)
	}
	if model.called("resolver") != 0 {
		t.Error("a first question needs no rewriting")
	}
}

func TestAskResolverOnlySeesRecentHistory(t *testing.T) {
	model := &routedLLM{resolver: reply(`{"question":"` + question + `"}`), editor: reply(twoQuotes)}
	eng := &Engine{Store: seededStore(t), LLM: model, Config: Config{Web: WebNever}}
	var history []Exchange
	for _, q := range []string{"first old question", "second old question", "third", "fourth", "fifth", "sixth"} {
		history = append(history, Exchange{Question: q})
	}
	if _, err := eng.Ask(context.Background(), Request{Question: "and now?", History: history}, nil); err != nil {
		t.Fatal(err)
	}
	prompt := model.lastUser("resolver")
	if strings.Contains(prompt, "first old question") || strings.Contains(prompt, "second old question") || !strings.Contains(prompt, "- sixth") || !strings.Contains(prompt, "- third") {
		t.Errorf("only the last four questions should be sent:\n%s", prompt)
	}
}

func TestAskComposeErrorStillReturnsPassages(t *testing.T) {
	model := &routedLLM{editor: func(string) (string, error) { return "", errors.New("model unavailable") }}
	eng := &Engine{Store: seededStore(t), LLM: model, Config: Config{Web: WebNever, Verify: true}}

	var events []Event
	result, err := eng.Ask(context.Background(), Request{Question: question}, func(event Event) { events = append(events, event) })
	if err == nil || err.Error() != "model unavailable" {
		t.Fatalf("err = %v", err)
	}
	if result == nil || len(result.Passages) == 0 {
		t.Fatalf("a failed model call should still return what retrieval found: %+v", result)
	}
	if result.Answer != nil {
		t.Errorf("no answer was composed: %+v", result.Answer)
	}
	if got := stages(events); got[len(got)-1] == StageDone {
		t.Errorf("a failed run must not report done: %v", got)
	}
	if result.Timing.TotalMs < 0 || result.Question != question {
		t.Errorf("partial result = %+v", result)
	}

	malformed := &routedLLM{editor: reply("no plan here")}
	result, err = (&Engine{Store: eng.Store, LLM: malformed, Config: Config{Web: WebNever}}).Ask(context.Background(), Request{Question: question}, nil)
	if err == nil || result == nil || len(result.Passages) == 0 {
		t.Errorf("an unreadable plan: err=%v result=%+v", err, result)
	}
	if malformed.called("editor") != 2 {
		t.Errorf("editor calls = %d, want one retry", malformed.called("editor"))
	}
}

func TestAskWithoutModelReturnsPassages(t *testing.T) {
	eng := &Engine{Store: seededStore(t), Config: Config{Web: WebNever}}
	result, err := eng.Ask(context.Background(), Request{Question: question, History: []Exchange{{Question: "earlier"}}}, nil)
	if err == nil || !strings.Contains(err.Error(), "no language model") {
		t.Fatalf("err = %v", err)
	}
	if result == nil || len(result.Passages) == 0 || result.Model != "" {
		t.Errorf("result = %+v", result)
	}
}

func TestAskRejectsEmptyQuestion(t *testing.T) {
	eng := &Engine{Store: seededStore(t), LLM: &routedLLM{}, Config: Config{Web: WebNever}}
	if result, err := eng.Ask(context.Background(), Request{Question: "   "}, nil); err == nil || result != nil {
		t.Errorf("result=%+v err=%v", result, err)
	}
}

func TestAskEmptyCorpusOffline(t *testing.T) {
	model := &routedLLM{editor: reply(twoQuotes), verifier: reply(allFine)}
	eng := &Engine{Store: openStore(t), LLM: model, Config: Config{Web: WebNever, Verify: true}}
	result, err := eng.Ask(context.Background(), Request{Question: question}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(model.roles) != 0 {
		t.Errorf("with nothing to read there is nothing to ask a model: %v", model.roles)
	}
	if result.Answer == nil || !result.Answer.Empty() || result.Answer.Gap == "" || len(result.Passages) != 0 {
		t.Errorf("result = %+v answer = %+v", result, result.Answer)
	}
	if result.Web.Used {
		t.Error("web is off")
	}
}

func TestAskDoesNotReadWebWithoutFetcher(t *testing.T) {
	// Web is "auto" and the editor finds nothing, but there is no fetcher:
	// the engine must answer from the corpus alone rather than fail.
	model := &routedLLM{editor: reply(`{"blocks":[],"gap":"No source covers this."}`)}
	eng := &Engine{Store: seededStore(t), LLM: model, Config: Config{Web: WebAuto, Verify: true}}
	result, err := eng.Ask(context.Background(), Request{Question: question}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Web.Used || model.called("planner") != 0 || model.called("editor") != 1 {
		t.Errorf("web=%+v roles=%v", result.Web, model.roles)
	}
	if result.Answer.Gap != "No source covers this." {
		t.Errorf("gap = %q", result.Answer.Gap)
	}
}

func TestAskRequestWebOverridesConfig(t *testing.T) {
	// The request says "never", so the engine's "always" (with a nil
	// fetcher that would make reading impossible anyway) is not consulted.
	model := &routedLLM{editor: reply(twoQuotes)}
	eng := &Engine{Store: seededStore(t), LLM: model, Config: Config{Web: WebAlways}}
	result, err := eng.Ask(context.Background(), Request{Question: question, Web: "NEVER"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Web.Used {
		t.Errorf("web = %+v", result.Web)
	}
}

func TestSearchNeedsNoModel(t *testing.T) {
	eng := &Engine{Store: seededStore(t), Config: Config{Web: WebNever}}
	result, err := eng.Search(context.Background(), question)
	if err != nil {
		t.Fatal(err)
	}
	if result.Answer != nil || len(result.Passages) == 0 || result.Question != question || result.Resolved != question {
		t.Errorf("result = %+v", result)
	}
	if result.Timing.TotalMs != result.Timing.RetrieveMs {
		t.Errorf("timing = %+v", result.Timing)
	}

	none, err := eng.Search(context.Background(), "lattice chromodynamics")
	if err != nil || len(none.Passages) != 0 || none.Passages == nil {
		t.Errorf("no matches should be an empty, non-nil list: %+v %v", none.Passages, err)
	}
}

func TestHitsCarryContextAndProvenance(t *testing.T) {
	eng := &Engine{Store: seededStore(t), Config: Config{Web: WebNever}}
	result, err := eng.Search(context.Background(), question)
	if err != nil {
		t.Fatal(err)
	}
	byAuthor := map[string]PassageHit{}
	for _, hit := range result.Passages {
		byAuthor[hit.Author+"|"+hit.Section] = hit
	}
	bob, ok := byAuthor["bob|"]
	if !ok {
		t.Fatalf("bob's comment not retrieved: %+v", result.Passages)
	}
	if bob.DocKind != corpus.DocThread || bob.Kind != corpus.KindComment || bob.Permalink != "https://news.example.org/item?id=12" || bob.Domain != "news.example.org" {
		t.Errorf("bob = %+v", bob)
	}
	if !strings.HasPrefix(bob.Parent, "For a small team microservices") {
		t.Errorf("a reply should carry the comment it answers: %q", bob.Parent)
	}
	deploy, ok := byAuthor["Ada|What went wrong"]
	if !ok {
		t.Fatalf("article passage not retrieved: %+v", result.Passages)
	}
	if deploy.Domain != "example.com" || deploy.Published != "2021-03-04" || deploy.Permalink != "https://www.example.com/leaving" {
		t.Errorf("article hit = %+v", deploy)
	}
	if !strings.HasPrefix(deploy.Before, "We adopted microservices") || deploy.After != "" {
		t.Errorf("context = %q / %q", deploy.Before, deploy.After)
	}
}

func TestNeedsMore(t *testing.T) {
	quote := compose.Block{Type: compose.BlockQuote}
	connection := compose.Block{Type: compose.BlockConnection}
	cases := []struct {
		name   string
		answer compose.Answer
		want   bool
	}{
		{"nothing", compose.Answer{}, true},
		{"only a connection", compose.Answer{Blocks: []compose.Block{connection}}, true},
		{"one excerpt with a gap", compose.Answer{Blocks: []compose.Block{quote}, Gap: "missing"}, true},
		{"one excerpt, no gap", compose.Answer{Blocks: []compose.Block{quote}}, false},
		{"two excerpts with a gap", compose.Answer{Blocks: []compose.Block{quote, connection, quote}, Gap: "missing"}, false},
	}
	for _, tc := range cases {
		if got := needsMore(&tc.answer); got != tc.want {
			t.Errorf("%s: needsMore = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestRecentlyDiscovered(t *testing.T) {
	store := openStore(t)
	eng := &Engine{Store: store}
	stems := []string{"break", "small", "team", "adopt", "microservic"}

	if eng.recentlyDiscovered(stems) {
		t.Fatal("nothing has been discovered yet")
	}
	if err := store.RecordDiscovery(question, stems); err != nil {
		t.Fatal(err)
	}
	if !eng.recentlyDiscovered(stems) {
		t.Error("the same question should be remembered")
	}
	if !eng.recentlyDiscovered([]string{"small", "team", "adopt", "microservic"}) {
		t.Error("a close rewording (4 of 5 terms) should be remembered")
	}
	if eng.recentlyDiscovered([]string{"small", "team", "kubernete", "cost", "budget"}) {
		t.Error("a different question sharing two words is not the same question")
	}
	if eng.recentlyDiscovered([]string{"sourdough", "starter"}) {
		t.Error("an unrelated question was matched")
	}
	if eng.recentlyDiscovered(nil) {
		t.Error("a question with no content words matches nothing")
	}
}
