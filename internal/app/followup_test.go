package app

import (
	"strings"
	"testing"

	searchpkg "seek/internal/search"
)

func TestRefersToLastAnswer(t *testing.T) {
	reuse := []string{
		"resummarize the prior answer",
		"summarize",
		"tl;dr",
		"shorter please",
		"explain that last part",
		"can you simplify that",
		"put this as a table",
		"say that again in other words",
		"what do you mean",
		"continue",
		"elaborate on that",
		"explain it in 2 sentences",
		"make that shorter",
		"eli5",
	}
	search := []string{
		"",
		"what is a goroutine leak",
		"summarize the raft paper",    // names a new topic
		"explain kubernetes ingress",  // names a new topic
		"is that safe in production?", // points back, but asks something new
		"explain that with the latest release notes", // wants current information
		"search for a shorter version of that",
		"summarize @[main.go]",
		"explain https://example.com/that",
		"can you explain that again but this time walk through every single step in order please", // too long to be a quick reshape
		"how does it compare to tokio",
		"explain dns step by step",
		"rewrite that in rust", // needs knowledge the sources may not have
	}
	for _, question := range reuse {
		if !refersToLastAnswer(question) {
			t.Errorf("%q should reuse the last sources", question)
		}
	}
	for _, question := range search {
		if refersToLastAnswer(question) {
			t.Errorf("%q should search", question)
		}
	}
}

func TestFollowUpThatReshapesTheAnswerReusesItsSources(t *testing.T) {
	clearProviderEnv(t)
	search := &fakeSearchProvider{results: map[string][]searchpkg.SearchResult{
		"what is a goroutine leak": {{Title: "Leaks", URL: "https://go.dev/leaks", Content: "A leak is a goroutine that never exits."}},
	}}
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{
		"what is a goroutine leak": "A goroutine that never exits [1].",
		"make that shorter":        "It never exits [1].",
		"what about channels":      "Channels can block.",
	}}
	m := newTestModel(t, DefaultConfig(), search, llm, ModelOptions{})

	ask(t, m, "what is a goroutine leak")
	ask(t, m, "make that shorter")
	if len(search.calls) != 1 {
		t.Fatalf("the reshaping follow-up searched: %v", search.calls)
	}
	followUp := m.turns[1]
	if !followUp.reused || len(followUp.Sources) != 1 || followUp.Sources[0].URL != "https://go.dev/leaks" || followUp.Response != "It never exits [1]." {
		t.Fatalf("unexpected follow-up turn: %+v", followUp)
	}
	// The model got the first turn's source text again, so [1] still means something.
	if prompt := llm.calls[1][len(llm.calls[1])-1].Content; !strings.Contains(prompt, "A leak is a goroutine that never exits.") {
		t.Fatalf("the reused sources were not sent:\n%s", prompt)
	}
	m.lastTiming = SearchTiming{LLMMs: 1200, TotalMs: 1200}
	if hint := m.idleHint(); !strings.Contains(hint, "Reused the last sources") || !strings.Contains(hint, "/retry") {
		t.Fatalf("status = %q", hint)
	}

	// A failed turn does not show the previous answer's timing.
	m.turns[1].Error = "rate limited"
	if hint := m.idleHint(); strings.Contains(hint, "answered in") {
		t.Fatalf("a failed turn showed timing: %q", hint)
	}
	m.turns[1].Error = ""

	// /retry searches for real.
	drive(m, m.retryLastTurn())
	if len(search.calls) != 2 || m.turns[1].reused {
		t.Fatalf("retry did not search: calls=%v reused=%v", search.calls, m.turns[1].reused)
	}

	// A new topic searches.
	ask(t, m, "what about channels")
	if len(search.calls) != 3 || m.turns[2].reused {
		t.Fatalf("a new question did not search: %v", search.calls)
	}
}

func TestFollowUpSearchesWhenThereIsNothingToReuse(t *testing.T) {
	clearProviderEnv(t)
	search := &fakeSearchProvider{}
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"summarize": "ok", "shorter": "ok"}}
	m := newTestModel(t, DefaultConfig(), search, llm, ModelOptions{})

	// First question of a chat: nothing came before it.
	ask(t, m, "summarize")
	if len(search.calls) != 1 || m.turns[0].reused {
		t.Fatalf("the first question must search: %v", search.calls)
	}
	// A chat reopened from history has no search results in memory.
	m.turns[0].results, m.turns[0].resultsKept = nil, false
	ask(t, m, "shorter")
	if len(search.calls) != 2 || m.turns[1].reused {
		t.Fatalf("expected a search with no results kept: %v", search.calls)
	}
}

func TestModelAndProviderCommandsSaveTheChoice(t *testing.T) {
	clearProviderEnv(t)
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model"}, ModelOptions{})

	drive(m, m.runSlashCommand("/provider groq llama-3.3-70b-versatile"))
	cfg, err := loadConfigFile(ConfigPath())
	if err != nil || cfg.Provider != "groq" || cfg.Model != "llama-3.3-70b-versatile" {
		t.Fatalf("provider not saved: provider=%q model=%q err=%v", cfg.Provider, cfg.Model, err)
	}

	drive(m, m.runSlashCommand("/model other-model"))
	cfg, _ = loadConfigFile(ConfigPath())
	if cfg.Provider != "groq" || cfg.Model != "other-model" || m.config.Model != "other-model" {
		t.Fatalf("model not saved: provider=%q model=%q session=%q", cfg.Provider, cfg.Model, m.config.Model)
	}

	// A provider that came from a flag is saved with the model picked for it.
	m.config.Provider = "cerebras"
	drive(m, m.runSlashCommand("/model llama-4"))
	cfg, _ = loadConfigFile(ConfigPath())
	if cfg.Provider != "cerebras" || cfg.Model != "llama-4" {
		t.Fatalf("expected the session's provider saved with its model, got provider=%q model=%q", cfg.Provider, cfg.Model)
	}
}

func TestLeansOnContext(t *testing.T) {
	for question, want := range map[string]bool{
		"what about python?":                      true,
		"and in rust":                             true,
		"why?":                                    true,
		"in go":                                   true,
		"is it thread safe":                       true,
		"how does that work":                      true,
		"what are its limitations":                true,
		"does this work on windows":               true,
		"how do i do it in python":                true,
		"vs tokio":                                true,
		"what is a transformer":                   false,
		"docker compose volumes":                  false,
		"postgres vacuum full":                    false,
		"a library that parses json in go":        false,
		"how do i read a file line by line in go": false,
		"explain the raft consensus algorithm in distributed systems with examples": false,
		"explain @[main.go]":                false,
		"what is https://example.com about": false,
		"":                                  false,
	} {
		if got := leansOnContext(question); got != want {
			t.Errorf("leansOnContext(%q) = %v, want %v", question, got, want)
		}
	}
}

func TestContextualSearchQueryCapsTheCarriedQuery(t *testing.T) {
	long := strings.Repeat("word ", 40)
	got := contextualSearchQuery(Turn{SearchQuery: long}, "and this")
	if n := len(strings.Fields(got)); n != maxCarriedWords+2 {
		t.Fatalf("expected %d words, got %d: %q", maxCarriedWords+2, n, got)
	}
	if got := contextualSearchQuery(Turn{Query: "rust async"}, "why"); got != "rust async why" {
		t.Fatalf("falls back to the previous question, got %q", got)
	}
}

func TestFollowUpSearchCarriesThePreviousTopic(t *testing.T) {
	search := &fakeSearchProvider{}
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{
		"rust async runtimes":                     "tokio and smol [1]",
		"which is fastest?":                       "it depends",
		"is it thread safe":                       "yes",
		"how do i read a file line by line in go": "use bufio",
	}}
	m := newTestModel(t, DefaultConfig(), search, llm, ModelOptions{})
	ask(t, m, "rust async runtimes")
	ask(t, m, "which is fastest?")
	ask(t, m, "is it thread safe")
	ask(t, m, "how do i read a file line by line in go")
	want := []string{
		"rust async runtimes",
		"rust async runtimes which is fastest?",
		"rust async runtimes which is fastest? is it thread safe",
		"how do i read a file line by line in go",
	}
	if len(search.calls) != len(want) {
		t.Fatalf("expected %d searches, got %#v", len(want), search.calls)
	}
	for i, call := range search.calls {
		if call.Query != want[i] {
			t.Errorf("search %d: got %q, want %q", i, call.Query, want[i])
		}
	}
	// The model still gets the question as typed.
	if got := extractQuestion(llm.calls[2][len(llm.calls[2])-1].Content); got != "is it thread safe" {
		t.Fatalf("the model should see the question as typed, got %q", got)
	}

	// /retry of a follow-up searches with the topic again.
	drive(m, m.retryLastTurn())
	if got := search.calls[len(search.calls)-1].Query; got != want[3] {
		t.Fatalf("retry of a standalone question should search it alone, got %q", got)
	}
	llm.responses["why"] = "because"
	ask(t, m, "why")
	drive(m, m.retryLastTurn())
	if got := search.calls[len(search.calls)-1].Query; got != "how do i read a file line by line in go why" {
		t.Fatalf("retry of a follow-up should carry the topic, got %q", got)
	}
}
