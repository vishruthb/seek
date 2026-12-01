package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (fn roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func sseResponse(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func newTestClient(t *testing.T, cfg ClientConfig, rt roundTripperFunc) *Client {
	t.Helper()
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	client.httpClient = &http.Client{Transport: rt}
	return client
}

func TestStreamChatStreamsContentAndReasoning(t *testing.T) {
	var seen chatRequest
	client := newTestClient(t, ClientConfig{Provider: "openrouter", BaseURL: "https://openrouter.ai/api/v1", APIKey: "k", Model: "openrouter/free"},
		func(req *http.Request) (*http.Response, error) {
			if req.URL.String() != "https://openrouter.ai/api/v1/chat/completions" {
				t.Fatalf("unexpected url %s", req.URL)
			}
			if req.Header.Get("Authorization") != "Bearer k" {
				t.Fatalf("missing auth header")
			}
			_ = json.NewDecoder(req.Body).Decode(&seen)
			return sseResponse("data: {\"choices\":[{\"delta\":{\"reasoning\":\"think \"}}]}\n\n" +
				"data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"more\"}}]}\n\n" +
				"data: {\"choices\":[{\"delta\":{\"content\":\"hello \"}}]}\n\n" +
				"data: {\"choices\":[{\"delta\":{\"content\":\"world\"}}]}\n\n" +
				"data: [DONE]\n\n"), nil
		})
	var content, reasoning strings.Builder
	full, err := client.StreamChat(context.Background(), []Message{{Role: "user", Content: "hi"}}, func(d Delta) {
		content.WriteString(d.Content)
		reasoning.WriteString(d.Reasoning)
	})
	if err != nil {
		t.Fatal(err)
	}
	if full != "hello world" || content.String() != "hello world" || reasoning.String() != "think more" {
		t.Fatalf("full=%q content=%q reasoning=%q", full, content.String(), reasoning.String())
	}
	if seen.Model != "openrouter/free" || !seen.Stream {
		t.Fatalf("unexpected request %+v", seen)
	}
	if client.Name() != "openrouter/free" {
		t.Fatalf("Name() = %q", client.Name())
	}
}

func TestStreamChatSurfacesMidStreamError(t *testing.T) {
	client := newTestClient(t, ClientConfig{Provider: "openrouter", BaseURL: "https://openrouter.ai/api/v1", APIKey: "k", Model: "m"},
		func(req *http.Request) (*http.Response, error) {
			return sseResponse("data: {\"choices\":[{\"delta\":{\"content\":\"par\"}}]}\n\ndata: {\"error\":{\"message\":\"upstream overloaded\"}}\n\n"), nil
		})
	full, err := client.StreamChat(context.Background(), nil, nil)
	if err == nil || !strings.Contains(err.Error(), "upstream overloaded") || full != "par" {
		t.Fatalf("full=%q err=%v", full, err)
	}
}

func TestReadAPIErrorParsesShapesAndRetryAfter(t *testing.T) {
	for body, want := range map[string]string{
		`{"error":{"message":"slow down"}}`: "slow down",
		`{"error":"model 'foo' not found"}`: "model 'foo' not found",
		`{"detail":"Not authenticated"}`:    "Not authenticated",
		`Missing API key`:                   "Missing API key",
	} {
		resp := &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": []string{"5"}}, Body: io.NopCloser(strings.NewReader(body))}
		apiErr, ok := readAPIError(resp, "groq").(*APIError)
		if !ok || apiErr.Message != want || apiErr.RetryAfter.Seconds() != 5 {
			t.Fatalf("body %s: got %#v", body, apiErr)
		}
	}
}

func TestEndpointURLHandlesVersionSegments(t *testing.T) {
	for base, want := range map[string]string{
		"https://openrouter.ai/api/v1":                            "https://openrouter.ai/api/v1/chat/completions",
		"https://api.groq.com/openai":                             "https://api.groq.com/openai/v1/chat/completions",
		"https://api.groq.com/openai/v1/":                         "https://api.groq.com/openai/v1/chat/completions",
		"https://api.deepinfra.com/v1/openai":                     "https://api.deepinfra.com/v1/openai/chat/completions",
		"https://api.novita.ai/v3/openai":                         "https://api.novita.ai/v3/openai/chat/completions",
		"https://generativelanguage.googleapis.com/v1beta/openai": "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions",
		"http://localhost:11434":                                  "http://localhost:11434/v1/chat/completions",
		"https://example.com/v1x/api":                             "https://example.com/v1x/api/v1/chat/completions",
	} {
		if got := endpointURL(base, "chat/completions"); got != want {
			t.Errorf("%s: got %s, want %s", base, got, want)
		}
	}
}

func TestNewClientBaseURLRules(t *testing.T) {
	if c, err := NewClient(ClientConfig{BaseURL: "api.groq.com/openai", Model: "m"}); err != nil || c.baseURL != "https://api.groq.com/openai" || c.provider != "groq" {
		t.Fatalf("scheme-less remote: %+v %v", c, err)
	}
	if _, err := NewClient(ClientConfig{BaseURL: "http://api.groq.com/openai"}); err == nil {
		t.Fatalf("remote http must be rejected")
	}
	for _, local := range []string{"http://127.0.0.1:4000/v1", "192.168.1.5:11434", "ollama.local:11434", "0.0.0.0:11434", "localhost:1234/v1"} {
		c, err := NewClient(ClientConfig{BaseURL: local})
		if err != nil || !c.local || !strings.HasPrefix(c.baseURL, "http://") {
			t.Fatalf("%s: %+v %v", local, c, err)
		}
	}
}

func TestLocalEndpointNeedsNoKeyAndExplainsConnectionErrors(t *testing.T) {
	client := newTestClient(t, ClientConfig{Provider: "ollama", Label: "Ollama", BaseURL: "http://localhost:11434", Model: "llama3.1:8b", Local: true},
		func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("Authorization") != "" {
				t.Fatalf("local endpoint must not get an auth header")
			}
			return nil, &url.Error{Op: "Post", URL: req.URL.String(), Err: errors.New("connection refused")}
		})
	_, err := client.StreamChat(context.Background(), nil, nil)
	if err == nil || !strings.Contains(err.Error(), "Cannot connect to Ollama at localhost:11434") || !strings.Contains(err.Error(), "ollama serve") {
		t.Fatalf("got %v", err)
	}
}

func TestHostedEndpointWithoutKeyOrModelFailsClearly(t *testing.T) {
	c, _ := NewClient(ClientConfig{Provider: "groq", Label: "Groq", BaseURL: "https://api.groq.com/openai/v1", Model: "m"})
	if _, err := c.StreamChat(context.Background(), nil, nil); err == nil || !strings.Contains(err.Error(), "GROQ_API_KEY") {
		t.Fatalf("got %v", err)
	}
	c, _ = NewClient(ClientConfig{Provider: "groq", Label: "Groq", BaseURL: "https://api.groq.com/openai/v1", APIKey: "k"})
	if _, err := c.StreamChat(context.Background(), nil, nil); err == nil || !strings.Contains(err.Error(), "seek --models") {
		t.Fatalf("got %v", err)
	}
}

func TestModelsSortsFreeFirst(t *testing.T) {
	client := newTestClient(t, ClientConfig{Provider: "openrouter", BaseURL: "https://openrouter.ai/api/v1"},
		func(req *http.Request) (*http.Response, error) {
			body := `{"data":[{"id":"b/paid","pricing":{"prompt":"0.000001","completion":"0.000002"}},{"id":"a/zero","pricing":{"prompt":"0","completion":"0"}},{"id":"c/x:free"},{"id":""}]}`
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
	models, err := client.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 3 || !models[0].Free || !models[1].Free || models[2].ID != "b/paid" || models[2].Free {
		t.Fatalf("unexpected %#v", models)
	}
}

func TestPresetsAreConsistent(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Presets {
		if seen[p.Name] {
			t.Fatalf("duplicate preset %s", p.Name)
		}
		seen[p.Name] = true
		if _, err := NewClient(ClientConfig{Provider: p.Name, BaseURL: p.BaseURL, Local: p.Local}); err != nil {
			t.Fatalf("%s: %v", p.Name, err)
		}
		if !p.Local && len(p.KeyEnv) == 0 {
			t.Fatalf("hosted preset %s has no key env var", p.Name)
		}
		if got, ok := PresetForBaseURL(p.BaseURL); !p.Local && (!ok || got.Name != p.Name) {
			t.Fatalf("PresetForBaseURL(%s) = %v %v", p.BaseURL, got.Name, ok)
		}
	}
}
