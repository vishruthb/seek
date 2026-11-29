package main

import (
	"net/url"
	"strings"

	"seek/corpus"
	"seek/engine"
	"seek/ingest"
	"seek/llm"
	"seek/search"
)

func userAgent() string {
	return "seek/" + strings.TrimPrefix(version, "v")
}

// newLLMProvider builds the answer model without requiring a search key.
func newLLMProvider(cfg Config) (llm.LLMProvider, error) {
	if cfg.LLMBackend == "openai" {
		return llm.NewOpenAI(cfg.OpenAIAPIKey, cfg.OpenAIBaseURL, cfg.OpenAIModel)
	}
	return llm.NewOllama(cfg.OllamaURL, cfg.OllamaModel), nil
}

// newEmbedder picks the embedding backend. "auto" follows the answer backend,
// except for hosts known not to serve embeddings.
func newEmbedder(cfg Config) llm.Embedder {
	backend := cfg.EmbedBackend
	if backend == "auto" {
		backend = cfg.LLMBackend
		if backend == "openai" && !servesEmbeddings(cfg.OpenAIBaseURL) {
			return nil
		}
	}
	switch backend {
	case "ollama":
		return engine.GuardEmbedder(llm.NewOllamaEmbedder(cfg.OllamaURL, cfg.EmbedModel))
	case "openai":
		if strings.TrimSpace(cfg.OpenAIAPIKey) == "" {
			return nil
		}
		embedder, err := llm.NewOpenAIEmbedder(cfg.OpenAIAPIKey, cfg.OpenAIBaseURL, cfg.EmbedModel)
		if err != nil {
			return nil
		}
		return engine.GuardEmbedder(embedder)
	}
	return nil
}

func servesEmbeddings(baseURL string) bool {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	for _, without := range []string{"groq.com", "anthropic.com", "cerebras.ai"} {
		if host == without || strings.HasSuffix(host, "."+without) {
			return false
		}
	}
	return true
}

// newEngine assembles the excerpt engine over an open corpus.
func newEngine(cfg Config, store *corpus.Store, model llm.LLMProvider) *engine.Engine {
	eng := &engine.Engine{
		Store:    store,
		LLM:      model,
		Embedder: newEmbedder(cfg),
		Fetcher:  ingest.NewFetcher(userAgent()),
		Config: engine.Config{
			Web:    cfg.Web,
			Verify: cfg.Verify,
		},
	}
	if strings.TrimSpace(cfg.TavilyAPIKey) != "" {
		if tavily, err := search.NewTavily(cfg.TavilyAPIKey, cfg.SearchDepth, cfg.MaxResults); err == nil {
			eng.WebSearch = tavily
		}
	}
	return eng
}

// newPullIngester builds the ingester for sources the user names explicitly.
// Those may live on a private network (a docs server on localhost, an
// intranet wiki), which seek never reaches for on its own.
func newPullIngester(store *corpus.Store, allowPrivate bool) *ingest.Ingester {
	fetcher := ingest.NewFetcher(userAgent())
	fetcher.AllowPrivate = allowPrivate
	return &ingest.Ingester{Store: store, Fetcher: fetcher}
}
