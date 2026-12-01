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
