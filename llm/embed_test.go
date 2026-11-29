package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

func TestPrepareEmbedInputsPrefixes(t *testing.T) {
	cases := []struct {
		model     string
		wantDoc   string
		wantQuery string
	}{
		{"nomic-embed-text", "search_document: hello", "search_query: hello"},
		{"nomic-embed-text:v1.5", "search_document: hello", "search_query: hello"},
		{"embeddinggemma", "title: none | text: hello", "task: search result | query: hello"},
		{"mxbai-embed-large", "hello", "Represent this sentence for searching relevant passages: hello"},
		{"snowflake-arctic-embed2", "hello", "Represent this sentence for searching relevant passages: hello"},
		{"bge-m3", "hello", "hello"},
		{"BAAI/bge-large-en-v1.5", "hello", "Represent this sentence for searching relevant passages: hello"},
		{"intfloat/multilingual-e5-large", "passage: hello", "query: hello"},
		{"text-embedding-3-small", "hello", "hello"},
		{"all-minilm", "hello", "hello"},
	}
	for _, tc := range cases {
		if got := prepareEmbedInputs(tc.model, []string{"  hello  "}, EmbedDocument)[0]; got != tc.wantDoc {
			t.Errorf("%s document input = %q, want %q", tc.model, got, tc.wantDoc)
		}
		if got := prepareEmbedInputs(tc.model, []string{"hello"}, EmbedQuery)[0]; got != tc.wantQuery {
			t.Errorf("%s query input = %q, want %q", tc.model, got, tc.wantQuery)
		}
	}
}

func TestPrepareEmbedInputsTruncatesAndFillsBlanks(t *testing.T) {
	long := "a" + strings.Repeat("é", maxEmbedChars) // forces a cut inside a two-byte rune
	out := prepareEmbedInputs("text-embedding-3-small", []string{long, "", "   ", "kept"}, EmbedDocument)
	if len(out) != 4 {
		t.Fatalf("outputs = %d", len(out))
	}
	if len(out[0]) > maxEmbedChars || len(out[0]) < maxEmbedChars-4 {
		t.Errorf("truncated length = %d, cap is %d", len(out[0]), maxEmbedChars)
	}
	if !utf8.ValidString(out[0]) {
		t.Error("truncation left a broken rune")
	}
	if out[1] != "-" || out[2] != "-" {
		t.Errorf("blank inputs need a placeholder so the batch stays aligned: %q %q", out[1], out[2])
	}
	if out[3] != "kept" {
		t.Errorf("out[3] = %q", out[3])
	}

	prefixed := prepareEmbedInputs("nomic-embed-text", []string{""}, EmbedQuery)
	if prefixed[0] != "search_query: -" {
		t.Errorf("prefixed blank = %q", prefixed[0])
	}
}

type embedRequest struct {
	Model    string   `json:"model"`
	Input    []string `json:"input"`
	Truncate *bool    `json:"truncate"`
}

// openAIEmbedServer answers with one vector per input, [n] for input "t<n>",
// listing the data in reverse order to exercise index handling.
func openAIEmbedServer(t *testing.T, requests *[]embedRequest, mu *sync.Mutex) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" {
			http.Error(w, "wrong path "+r.URL.Path, http.StatusNotFound)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			http.Error(w, `{"error":{"message":"bad key"}}`, http.StatusUnauthorized)
			return
		}
		var req embedRequest
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		mu.Lock()
		*requests = append(*requests, req)
		mu.Unlock()

		type item struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		}
		var data []item
		for idx := len(req.Input) - 1; idx >= 0; idx-- {
			n, _ := strconv.Atoi(strings.TrimPrefix(req.Input[idx], "t"))
			data = append(data, item{Index: idx, Embedding: []float32{float32(n), 1}})
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestOpenAIEmbedderBatchesAndOrders(t *testing.T) {
	var (
		requests []embedRequest
		mu       sync.Mutex
	)
	srv := openAIEmbedServer(t, &requests, &mu)

	embedder, err := NewOpenAIEmbedder(" test-key ", srv.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(embedder.Name(), "/text-embedding-3-small") {
		t.Errorf("default model name = %q", embedder.Name())
	}

	texts := make([]string, 100)
	for idx := range texts {
		texts[idx] = fmt.Sprintf("t%d", idx)
	}
	vectors, err := embedder.Embed(context.Background(), texts, EmbedDocument)
	if err != nil {
		t.Fatal(err)
	}
	if len(vectors) != 100 {
		t.Fatalf("vectors = %d", len(vectors))
	}
	for idx, vec := range vectors {
		if len(vec) != 2 || vec[0] != float32(idx) {
			t.Fatalf("vector %d = %v: results must follow input order whatever order the API lists them in", idx, vec)
		}
	}
	if len(requests) != 2 || len(requests[0].Input) != 96 || len(requests[1].Input) != 4 {
		t.Errorf("batching: %d requests", len(requests))
	}
	if requests[0].Model != "text-embedding-3-small" {
		t.Errorf("model = %q", requests[0].Model)
	}

	if out, err := embedder.Embed(context.Background(), nil, EmbedDocument); err != nil || len(out) != 0 {
		t.Errorf("no inputs: %v, %v", out, err)
	}
}

func TestOpenAIEmbedderAcceptsV1BaseURL(t *testing.T) {
	var (
		requests []embedRequest
		mu       sync.Mutex
	)
	srv := openAIEmbedServer(t, &requests, &mu)
	embedder, err := NewOpenAIEmbedder("test-key", srv.URL+"/v1/", "custom-model")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := embedder.Embed(context.Background(), []string{"t7"}, EmbedQuery); err != nil {
		t.Fatalf("a base URL ending in /v1 should not double the path: %v", err)
	}
	if len(requests) != 1 || requests[0].Model != "custom-model" {
		t.Errorf("requests = %+v", requests)
	}
}

func TestOpenAIEmbedderErrors(t *testing.T) {
	respond := func(status int, body string) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			io.WriteString(w, body)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	ctx := context.Background()

	noKey, err := NewOpenAIEmbedder("", "https://api.openai.com", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := noKey.Embed(ctx, []string{"x"}, EmbedDocument); err == nil || !strings.Contains(err.Error(), "no API key") {
		t.Errorf("missing key: %v", err)
	}
	if _, err := NewOpenAIEmbedder("k", "http://api.example.com", ""); err == nil {
		t.Error("a remote endpoint over plain HTTP should be refused")
	}

	short := respond(http.StatusOK, `{"data":[{"index":0,"embedding":[1,2]}]}`)
	embedder, _ := NewOpenAIEmbedder("k", short.URL, "")
	if _, err := embedder.Embed(ctx, []string{"a", "b"}, EmbedDocument); err == nil || !strings.Contains(err.Error(), "1 embeddings for 2 inputs") {
		t.Errorf("count mismatch: %v", err)
	}

	outOfRange := respond(http.StatusOK, `{"data":[{"index":0,"embedding":[1]},{"index":5,"embedding":[2]}]}`)
	embedder, _ = NewOpenAIEmbedder("k", outOfRange.URL, "")
	if _, err := embedder.Embed(ctx, []string{"a", "b"}, EmbedDocument); err == nil || !strings.Contains(err.Error(), "out of range") {
		t.Errorf("bad index: %v", err)
	}

	missing := respond(http.StatusNotFound, `{"error":{"message":"The model does not exist"}}`)
	embedder, _ = NewOpenAIEmbedder("k", missing.URL, "nope")
	_, err = embedder.Embed(ctx, []string{"a"}, EmbedDocument)
	apiErr, ok := err.(*APIError)
	if !ok || apiErr.StatusCode != http.StatusNotFound || apiErr.Message != "The model does not exist" {
		t.Errorf("API error = %#v", err)
	}

	garbage := respond(http.StatusOK, `<html>gateway</html>`)
	embedder, _ = NewOpenAIEmbedder("k", garbage.URL, "")
	if _, err := embedder.Embed(ctx, []string{"a"}, EmbedDocument); err == nil {
		t.Error("an unparseable body should be an error")
	}
}

func TestOpenAIEmbedderRejectsRepeatedIndex(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"index":0,"embedding":[1]},{"index":0,"embedding":[2]}]}`)
	}))
	defer srv.Close()
	embedder, _ := NewOpenAIEmbedder("k", srv.URL, "")
	vectors, err := embedder.Embed(context.Background(), []string{"a", "b"}, EmbedDocument)
	if err == nil {
		for idx, vec := range vectors {
			if len(vec) == 0 {
				t.Errorf("input %d got no vector and no error was reported", idx)
			}
		}
	}
}

func TestOllamaEmbedder(t *testing.T) {
	var (
		requests []embedRequest
		mu       sync.Mutex
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/embed" || r.Method != http.MethodPost {
			http.Error(w, "wrong route", http.StatusNotFound)
			return
		}
		var req embedRequest
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &req)
		mu.Lock()
		requests = append(requests, req)
		mu.Unlock()
		out := make([][]float32, len(req.Input))
		for idx, input := range req.Input {
			n, _ := strconv.Atoi(input[strings.LastIndex(input, "t")+1:])
			out[idx] = []float32{float32(n), 0.5}
		}
		json.NewEncoder(w).Encode(map[string]any{"embeddings": out})
	}))
	defer srv.Close()

	embedder := NewOllamaEmbedder(srv.URL, "")
	if embedder.Name() != "ollama/nomic-embed-text" {
		t.Errorf("default name = %q", embedder.Name())
	}
	texts := make([]string, 20)
	for idx := range texts {
		texts[idx] = fmt.Sprintf("t%d", idx)
	}
	vectors, err := embedder.Embed(context.Background(), texts, EmbedDocument)
	if err != nil {
		t.Fatal(err)
	}
	if len(vectors) != 20 {
		t.Fatalf("vectors = %d", len(vectors))
	}
	for idx, vec := range vectors {
		if vec[0] != float32(idx) {
			t.Fatalf("vector %d = %v", idx, vec)
		}
	}
	if len(requests) != 2 || len(requests[0].Input) != 16 || len(requests[1].Input) != 4 {
		t.Fatalf("batching: %+v", requests)
	}
	if requests[0].Model != "nomic-embed-text" || requests[0].Truncate == nil || !*requests[0].Truncate {
		t.Errorf("request = %+v", requests[0])
	}
	if requests[0].Input[0] != "search_document: t0" {
		t.Errorf("document prefix missing: %q", requests[0].Input[0])
	}

	if _, err := embedder.Embed(context.Background(), []string{"t3"}, EmbedQuery); err != nil {
		t.Fatal(err)
	}
	if got := requests[len(requests)-1].Input[0]; got != "search_query: t3" {
		t.Errorf("query prefix missing: %q", got)
	}
}

func TestOllamaEmbedderErrors(t *testing.T) {
	ctx := context.Background()

	mismatch := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"embeddings":[[1,2]]}`)
	}))
	defer mismatch.Close()
	if _, err := NewOllamaEmbedder(mismatch.URL, "m").Embed(ctx, []string{"a", "b"}, EmbedDocument); err == nil || !strings.Contains(err.Error(), "1 embeddings for 2 inputs") {
		t.Errorf("count mismatch: %v", err)
	}

	notPulled := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"error":"model \"nomic-embed-text\" not found, try pulling it first"}`)
	}))
	defer notPulled.Close()
	_, err := NewOllamaEmbedder(notPulled.URL, "").Embed(ctx, []string{"a"}, EmbedDocument)
	if err == nil || !strings.Contains(err.Error(), "try pulling it first") {
		t.Errorf("a missing model should say how to fix it: %v", err)
	}

	gone := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := gone.URL
	gone.Close()
	_, err = NewOllamaEmbedder(url, "").Embed(ctx, []string{"a"}, EmbedDocument)
	if err == nil || !strings.Contains(err.Error(), "cannot connect to Ollama at "+strings.TrimPrefix(url, "http://")) {
		t.Errorf("connection error = %v", err)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := NewOllamaEmbedder(mismatch.URL, "m").Embed(cancelled, []string{"a"}, EmbedDocument); err == nil {
		t.Error("a cancelled context should fail")
	}
}
