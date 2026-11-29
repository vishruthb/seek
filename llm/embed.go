package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type EmbedKind int

const (
	EmbedDocument EmbedKind = iota
	EmbedQuery
)

const maxEmbedChars = 4000

// Embedder turns text into vectors for semantic retrieval.
type Embedder interface {
	Embed(ctx context.Context, texts []string, kind EmbedKind) ([][]float32, error)
	// Name identifies the model; vectors from different names never mix.
	Name() string
}

// embedPrefixes are the task prefixes specific embedding models are trained
// with. Using the wrong (or no) prefix quietly hurts retrieval quality.
var embedPrefixes = []struct {
	match    string
	document string
	query    string
}{
	{"nomic-embed", "search_document: ", "search_query: "},
	{"embeddinggemma", "title: none | text: ", "task: search result | query: "},
	{"mxbai-embed", "", "Represent this sentence for searching relevant passages: "},
	{"snowflake-arctic-embed", "", "Represent this sentence for searching relevant passages: "},
	{"bge-m3", "", ""},
	{"bge-", "", "Represent this sentence for searching relevant passages: "},
	{"e5", "passage: ", "query: "},
}

func prepareEmbedInputs(model string, texts []string, kind EmbedKind) []string {
	prefix := ""
	lower := strings.ToLower(model)
	for _, entry := range embedPrefixes {
		if strings.Contains(lower, entry.match) {
			prefix = entry.document
			if kind == EmbedQuery {
				prefix = entry.query
			}
			break
		}
	}
	out := make([]string, len(texts))
	for idx, text := range texts {
		text = strings.TrimSpace(text)
		if len(text) > maxEmbedChars {
			text = strings.ToValidUTF8(text[:maxEmbedChars], "")
		}
		if text == "" {
			text = "-"
		}
		out[idx] = prefix + text
	}
	return out
}

func newEmbedHTTPClient() *http.Client {
	client := newStreamingHTTPClient()
	if transport, ok := client.Transport.(*http.Transport); ok {
		transport.ResponseHeaderTimeout = 90 * time.Second
	}
	return client
}

// ---- OpenAI-compatible ----

type OpenAIEmbedder struct {
	apiKey     string
	baseURL    string
	model      string
	provider   string
	httpClient *http.Client
}

func NewOpenAIEmbedder(apiKey, baseURL, model string) (*OpenAIEmbedder, error) {
	baseURL, parsed, err := validateBaseURL(baseURL, "https://api.openai.com", "openai_base_url", true)
	if err != nil {
		return nil, err
	}
	return &OpenAIEmbedder{
		apiKey:     strings.TrimSpace(apiKey),
		baseURL:    strings.TrimRight(baseURL, "/"),
		model:      fallback(model, "text-embedding-3-small"),
		provider:   inferProviderName(parsed.Hostname()),
		httpClient: newEmbedHTTPClient(),
	}, nil
}

func (e *OpenAIEmbedder) Name() string { return e.provider + "/" + e.model }

func (e *OpenAIEmbedder) Embed(ctx context.Context, texts []string, kind EmbedKind) ([][]float32, error) {
	if e.apiKey == "" {
		return nil, fmt.Errorf("no API key set for %s embeddings", e.provider)
	}
	endpoint := e.baseURL + "/v1/embeddings"
	if strings.HasSuffix(e.baseURL, "/v1") {
		endpoint = e.baseURL + "/embeddings"
	}

	inputs := prepareEmbedInputs(e.model, texts, kind)
	out := make([][]float32, 0, len(inputs))
	for start := 0; start < len(inputs); start += 96 {
		batch := inputs[start:min(start+96, len(inputs))]
		var resp struct {
			Data []struct {
				Index     int       `json:"index"`
				Embedding []float32 `json:"embedding"`
			} `json:"data"`
		}
		err := postJSON(ctx, e.httpClient, endpoint, e.provider, map[string]string{"Authorization": "Bearer " + e.apiKey},
			map[string]any{"model": e.model, "input": batch}, &resp)
		if err != nil {
			return nil, err
		}
		if len(resp.Data) != len(batch) {
			return nil, fmt.Errorf("%s returned %d embeddings for %d inputs", e.provider, len(resp.Data), len(batch))
		}
		vectors := make([][]float32, len(batch))
		for _, item := range resp.Data {
			if item.Index < 0 || item.Index >= len(batch) {
				return nil, errors.New("embedding index out of range")
			}
			vectors[item.Index] = item.Embedding
		}
		// A repeated index would leave another input without a vector.
		for idx, vector := range vectors {
			if len(vector) == 0 {
				return nil, fmt.Errorf("%s returned no embedding for input %d", e.provider, start+idx)
			}
		}
		out = append(out, vectors...)
	}
	return out, nil
}

// ---- Ollama ----

type OllamaEmbedder struct {
	baseURL    string
	model      string
	httpClient *http.Client
}

func NewOllamaEmbedder(baseURL, model string) *OllamaEmbedder {
	return &OllamaEmbedder{
		baseURL:    normalizeBaseURL(baseURL, "http://localhost:11434"),
		model:      fallback(model, "nomic-embed-text"),
		httpClient: newEmbedHTTPClient(),
	}
}

func (e *OllamaEmbedder) Name() string { return "ollama/" + e.model }

func (e *OllamaEmbedder) Embed(ctx context.Context, texts []string, kind EmbedKind) ([][]float32, error) {
	inputs := prepareEmbedInputs(e.model, texts, kind)
	out := make([][]float32, 0, len(inputs))
	for start := 0; start < len(inputs); start += 16 {
		batch := inputs[start:min(start+16, len(inputs))]
		var resp struct {
			Embeddings [][]float32 `json:"embeddings"`
		}
		err := postJSON(ctx, e.httpClient, strings.TrimRight(e.baseURL, "/")+"/api/embed", "ollama", nil,
			map[string]any{"model": e.model, "input": batch, "truncate": true}, &resp)
		if err != nil {
			if isConnectionError(err) && ctx.Err() == nil {
				return nil, fmt.Errorf("cannot connect to Ollama at %s for embeddings", strings.TrimPrefix(e.baseURL, "http://"))
			}
			return nil, err
		}
		if len(resp.Embeddings) != len(batch) {
			return nil, fmt.Errorf("ollama returned %d embeddings for %d inputs", len(resp.Embeddings), len(batch))
		}
		out = append(out, resp.Embeddings...)
	}
	return out, nil
}

func postJSON(ctx context.Context, client *http.Client, endpoint, provider string, headers map[string]string, payload, out any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return readAPIError(resp, provider)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
