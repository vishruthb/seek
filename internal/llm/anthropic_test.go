package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func sse(events ...string) string {
	var b strings.Builder
	for _, event := range events {
		var probe struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal([]byte(event), &probe)
		b.WriteString("event: " + probe.Type + "\ndata: " + event + "\n\n")
	}
	return b.String()
}

func newAnthropicTestClient(t *testing.T, model string, handler http.HandlerFunc) *AnthropicClient {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewAnthropicClient(ClientConfig{Provider: AnthropicPreset, BaseURL: server.URL, APIKey: "sk-ant-test", Model: model})
	if err != nil {
		t.Fatalf("NewAnthropicClient: %v", err)
	}
	return client
}

func TestAnthropicStreamChatSendsMessagesAPIRequestAndStreamsDeltas(t *testing.T) {
	var (
		body   map[string]any
		header http.Header
		path   string
	)
	client := newAnthropicTestClient(t, "claude-sonnet-5-5", func(w http.ResponseWriter, r *http.Request) {
		path, header = r.URL.Path, r.Header.Clone()
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sse(
			`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-5-5","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":10,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Checking the sources."}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Use "}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"context [1]."}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":12}}`,
			`{"type":"message_stop"}`,
		))
	})

	var content, reasoning strings.Builder
	answer, err := client.StreamChat(context.Background(), []Message{
		{Role: "system", Content: "Be concise."},
		{Role: "user", Content: "first question"},
		{Role: "assistant", Content: "first answer"},
		{Role: "user", Content: "second question"},
	}, func(delta Delta) {
		content.WriteString(delta.Content)
		reasoning.WriteString(delta.Reasoning)
	})
	if err != nil {
		t.Fatalf("StreamChat: %v", err)
	}
	if answer != "Use context [1]." || content.String() != answer || reasoning.String() != "Checking the sources." {
		t.Fatalf("answer=%q content=%q reasoning=%q", answer, content.String(), reasoning.String())
	}

	if path != "/v1/messages" || header.Get("Authorization") != "Bearer sk-ant-test" {
		t.Fatalf("path=%q authorization set=%v", path, header.Get("Authorization") != "")
	}
	if !strings.Contains(header.Get("Anthropic-Beta"), "server-side-fallback-2026-07-01") || body["fallbacks"] != "default" {
		t.Fatalf("expected the refusal fallback opt-in, beta=%q fallbacks=%v", header.Get("Anthropic-Beta"), body["fallbacks"])
	}
	if body["model"] != "claude-sonnet-5-5" || body["stream"] != true || body["max_tokens"] != float64(anthropicMaxTokens) {
		t.Fatalf("unexpected request: %v", body)
	}
	thinking, _ := body["thinking"].(map[string]any)
	output, _ := body["output_config"].(map[string]any)
	if thinking["type"] != "adaptive" || thinking["display"] != "summarized" || output["effort"] != "low" {
		t.Fatalf("thinking=%v output_config=%v", thinking, output)
	}
	system, _ := body["system"].([]any)
	messages, _ := body["messages"].([]any)
	if len(system) != 1 || len(messages) != 3 {
		t.Fatalf("system=%v messages=%v", system, messages)
	}
	for i, want := range []string{"user", "assistant", "user"} {
		if role := messages[i].(map[string]any)["role"]; role != want {
			t.Fatalf("message %d role = %v, want %s", i, role, want)
		}
	}
}

// Older models reject adaptive thinking, effort and the fallback parameter.
func TestAnthropicStreamChatOmitsNewParametersForOlderModels(t *testing.T) {
	for model, wantFallback := range map[string]bool{"claude-haiku-4-5": false, "claude-haiku-5-5": false, "claude-opus-5-5": true} {
		var body map[string]any
		var beta string
		client := newAnthropicTestClient(t, model, func(w http.ResponseWriter, r *http.Request) {
			beta = r.Header.Get("Anthropic-Beta")
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, sse(`{"type":"message_stop"}`))
		})
		if _, err := client.StreamChat(context.Background(), []Message{{Role: "user", Content: "q"}}, nil); err != nil {
			t.Fatalf("%s: %v", model, err)
		}
		_, hasFallback := body["fallbacks"]
		if hasFallback != wantFallback || (beta != "") != wantFallback {
			t.Fatalf("%s: fallbacks=%v beta=%q, want fallback %v", model, body["fallbacks"], beta, wantFallback)
		}
		_, hasThinking := body["thinking"]
		if wantThinking := model != "claude-haiku-4-5"; hasThinking != wantThinking {
			t.Fatalf("%s: thinking sent = %v, want %v", model, hasThinking, wantThinking)
		}
	}
}

func TestAnthropicStreamChatReportsRefusal(t *testing.T) {
	client := newAnthropicTestClient(t, "claude-sonnet-5-5", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sse(
			`{"type":"message_delta","delta":{"stop_reason":"refusal","stop_sequence":null,"stop_details":{"type":"refusal","category":"cyber","explanation":"This request was blocked."}},"usage":{"output_tokens":0}}`,
			`{"type":"message_stop"}`,
		))
	})
	_, err := client.StreamChat(context.Background(), []Message{{Role: "user", Content: "q"}}, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || !strings.Contains(apiErr.Message, "declined") || !strings.Contains(apiErr.Message, "This request was blocked.") {
		t.Fatalf("expected a refusal error, got %v", err)
	}
}

func TestAnthropicErrorsBecomeAPIErrors(t *testing.T) {
	client := newAnthropicTestClient(t, "claude-sonnet-5-5", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`)
	})
	_, err := client.StreamChat(context.Background(), []Message{{Role: "user", Content: "q"}}, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 401 || apiErr.Provider != AnthropicPreset || apiErr.Message != "invalid x-api-key" {
		t.Fatalf("expected a 401 APIError, got %#v", err)
	}
}

func TestAnthropicModelsKeepAPIOrder(t *testing.T) {
	client := newAnthropicTestClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"type":"model","id":"claude-sonnet-5-5","display_name":"Claude Sonnet 5.5","created_at":"2026-09-01T00:00:00Z"},{"type":"model","id":"claude-haiku-5-5","display_name":"Claude Haiku 5.5","created_at":"2026-08-01T00:00:00Z"}],"has_more":false,"first_id":"claude-sonnet-5-5","last_id":"claude-haiku-5-5"}`)
	})
	models, err := client.Models(context.Background())
	if err != nil || len(models) != 2 || models[0].ID != "claude-sonnet-5-5" || models[1].ID != "claude-haiku-5-5" {
		t.Fatalf("models=%v err=%v", models, err)
	}
	if models[0].PriceLabel() != "" {
		t.Fatalf("Anthropic reports no prices, got %q", models[0].PriceLabel())
	}
}

func TestNewPicksTheClientByProvider(t *testing.T) {
	// An ANTHROPIC_BASE_URL in the environment must not redirect requests.
	t.Setenv("ANTHROPIC_BASE_URL", "https://elsewhere.example.com")
	native, err := New(ClientConfig{Provider: "anthropic", BaseURL: "https://api.anthropic.com/v1", Model: "claude-sonnet-5-5"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	claude, ok := native.(*AnthropicClient)
	if !ok || native.Name() != "anthropic/claude-sonnet-5-5" {
		t.Fatalf("expected the native client, got %T %q", native, native.Name())
	}
	if claude.baseURL != "https://api.anthropic.com" {
		t.Fatalf("base URL = %q", claude.baseURL)
	}
	compatible, err := New(ClientConfig{Provider: "groq", BaseURL: "https://api.groq.com/openai/v1"})
	if _, ok := compatible.(*Client); err != nil || !ok {
		t.Fatalf("expected the OpenAI-compatible client, got %T, %v", compatible, err)
	}
}

func TestModelPricesAndOrder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":[
			{"id":"b/unpriced"},
			{"id":"z/pricey","pricing":{"prompt":"0.000003","completion":"0.000015"}},
			{"id":"a/cheap","pricing":{"prompt":"0.00000015","completion":"0.0000006"}},
			{"id":"m/free","pricing":{"prompt":"0","completion":"0"}},
			{"id":"a/unpriced"}
		]}`)
	}))
	defer server.Close()
	client, err := NewClient(ClientConfig{Provider: "openrouter", BaseURL: server.URL, APIKey: "k"})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	models, err := client.Models(context.Background())
	if err != nil {
		t.Fatalf("Models: %v", err)
	}
	var got []string
	for _, info := range models {
		got = append(got, info.ID+"="+info.PriceLabel())
	}
	want := []string{
		"m/free=free",
		"a/cheap=$0.15 in, $0.60 out per 1M tokens",
		"z/pricey=$3 in, $15 out per 1M tokens",
		"a/unpriced=",
		"b/unpriced=",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
}

func TestAnthropicMissingKeyIsOneSentence(t *testing.T) {
	for _, name := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_PROFILE", "ANTHROPIC_FEDERATION_RULE_ID"} {
		t.Setenv(name, "")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	client, err := NewAnthropicClient(ClientConfig{Provider: AnthropicPreset, Model: "claude-sonnet-5-5"})
	if err != nil {
		t.Fatalf("NewAnthropicClient: %v", err)
	}
	_, err = client.StreamChat(context.Background(), []Message{{Role: "user", Content: "q"}}, nil)
	if err == nil || err.Error() != "No API key set for Anthropic. Add it under [keys] in the config or export ANTHROPIC_API_KEY." {
		t.Fatalf("unexpected error: %v", err)
	}
}
