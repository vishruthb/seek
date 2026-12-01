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
	"time"
)

func TestParseRateLimitsReadsBothHeaderStyles(t *testing.T) {
	header := http.Header{}
	header.Set("x-ratelimit-limit-requests", "50")
	header.Set("x-ratelimit-remaining-requests", "49")
	header.Set("x-ratelimit-reset-requests", "1m30s")
	header.Set("x-ratelimit-remaining-tokens", "5999")
	header.Set("X-RateLimit-Limit", "20")
	header.Set("anthropic-ratelimit-input-tokens-limit", "400000")
	header.Set("anthropic-ratelimit-input-tokens-remaining", "399000")
	header.Set("anthropic-ratelimit-input-tokens-reset", time.Now().Add(42*time.Second).UTC().Format(time.RFC3339))
	header.Set("x-request-id", "abc")

	got := map[string]RateLimit{}
	for _, limit := range ParseRateLimits(header) {
		got[limit.Name] = limit
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 limits, got %v", got)
	}
	// The suffixed and the bare x-ratelimit headers both describe requests.
	if requests := got["requests"]; requests.Remaining != 49 || !requests.HasLimit || requests.Reset != 90*time.Second {
		t.Fatalf("requests = %+v", requests)
	}
	if tokens := got["tokens"]; tokens.Remaining != 5999 || tokens.HasLimit {
		t.Fatalf("tokens = %+v", tokens)
	}
	if input := got["input tokens"]; input.Limit != 400000 || input.Remaining != 399000 || input.Reset < 35*time.Second || input.Reset > 45*time.Second {
		t.Fatalf("input tokens = %+v", input)
	}
}

func TestParseResetForms(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for value, want := range map[string]time.Duration{
		"":              0,
		"6m0s":          6 * time.Minute,
		"59.5":          59500 * time.Millisecond,
		"1800000030":    30 * time.Second,
		"1800000030000": 30 * time.Second,
		"1700000000":    0, // already past
		"garbage":       0,
	} {
		if got := parseReset(value, now); got != want {
			t.Errorf("parseReset(%q) = %v, want %v", value, got, want)
		}
	}
}

func TestStreamChatReportsUsageCostAndLimits(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("x-ratelimit-remaining-requests", "7")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n"+
			"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1200,\"completion_tokens\":34,\"cost\":0.00042}}\n\n"+
			"data: [DONE]\n\n")
	}))
	defer server.Close()
	client, _ := NewClient(ClientConfig{Provider: "openrouter", BaseURL: server.URL, APIKey: "k", Model: "m"})
	if answer, err := client.StreamChat(context.Background(), []Message{{Role: "user", Content: "q"}}, nil); err != nil || answer != "hi" {
		t.Fatalf("answer=%q err=%v", answer, err)
	}
	options, _ := body["stream_options"].(map[string]any)
	if options["include_usage"] != true {
		t.Fatalf("expected stream_options.include_usage, got %v", body)
	}
	report := client.LastUsage()
	if !report.HasUsage || report.Usage.InputTokens != 1200 || report.Usage.OutputTokens != 34 || !report.Usage.HasCost || report.Usage.Cost != 0.00042 {
		t.Fatalf("usage = %+v", report)
	}
	if len(report.Limits) != 1 || report.Limits[0].Remaining != 7 {
		t.Fatalf("limits = %+v", report.Limits)
	}
}

// An endpoint that rejects stream_options still answers, and is not asked
// again.
func TestStreamChatRetriesWithoutStreamOptions(t *testing.T) {
	var withOptions, without int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), "stream_options") {
			withOptions++
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, `{"message":"Extra inputs are not permitted"}`)
			return
		}
		without++
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	client, _ := NewClient(ClientConfig{Provider: "mistral", BaseURL: server.URL, APIKey: "k", Model: "m"})
	for i := 0; i < 2; i++ {
		if answer, err := client.StreamChat(context.Background(), []Message{{Role: "user", Content: "q"}}, nil); err != nil || answer != "ok" {
			t.Fatalf("round %d: answer=%q err=%v", i, answer, err)
		}
	}
	if withOptions != 1 || without != 2 {
		t.Fatalf("with stream_options %d times, without %d times; want 1 and 2", withOptions, without)
	}
	if client.LastUsage().HasUsage {
		t.Fatalf("no usage was sent, got %+v", client.LastUsage())
	}
}

// A real 400 is reported as it first came back, not as the retry's error.
func TestStreamChatKeepsTheFirstErrorWhenTheRetryAlsoFails(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusBadRequest)
		if calls == 1 {
			_, _ = io.WriteString(w, `{"error":{"message":"context length exceeded"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"error":{"message":"second failure"}}`)
	}))
	defer server.Close()
	client, _ := NewClient(ClientConfig{Provider: "groq", BaseURL: server.URL, APIKey: "k", Model: "m"})
	_, err := client.StreamChat(context.Background(), []Message{{Role: "user", Content: "q"}}, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Message != "context length exceeded" || calls != 2 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
	// The endpoint was not proven to reject stream_options, so it is sent again.
	if client.plainStream {
		t.Fatalf("stream_options was dropped after an unrelated error")
	}
}

func TestUpstreamRateLimitIsNamed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"Provider returned error","code":429,"metadata":{"raw":"m is temporarily rate-limited upstream.","provider_name":"Google AI Studio","limit_source":"upstream_provider_shared_pool"}}}`)
	}))
	defer server.Close()
	client, _ := NewClient(ClientConfig{Provider: "openrouter", BaseURL: server.URL, APIKey: "k", Model: "m"})
	_, err := client.StreamChat(context.Background(), []Message{{Role: "user", Content: "q"}}, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 429 || apiErr.Upstream != "Google AI Studio" || !apiErr.SharedPool {
		t.Fatalf("err = %#v", err)
	}
}

func TestOpenRouterAccountFacts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/key":
			_, _ = io.WriteString(w, `{"data":{"is_free_tier":true,"usage":1.5,"usage_daily":0.25,"usage_monthly":1.5,"limit":null,"limit_remaining":null,"expires_at":"2026-12-29T15:55:00.002Z","free_model_daily_requests":{"used":3,"limit":50,"remaining":47}}}`)
		case "/v1/credits":
			_, _ = io.WriteString(w, `{"data":{"total_credits":10,"total_usage":1.5}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client, _ := NewClient(ClientConfig{Provider: "openrouter", BaseURL: server.URL, APIKey: "k"})
	facts, err := client.Account(context.Background())
	if err != nil {
		t.Fatalf("Account: %v", err)
	}
	got := map[string]string{}
	for _, fact := range facts {
		got[fact.Label] = fact.Value
	}
	want := map[string]string{
		"Free model requests today": "47 of 50 left",
		"Plan":                      "free tier",
		"Spent":                     "$0.25 today, $1.50 this month, $1.50 in total",
		"Credits":                   "$8.50 left of $10",
	}
	for label, value := range want {
		if got[label] != value {
			t.Errorf("%s = %q, want %q", label, got[label], value)
		}
	}
	if got["Key expires"] == "" {
		t.Errorf("expected a key expiry, got %v", got)
	}

	other, _ := NewClient(ClientConfig{Provider: "groq", BaseURL: server.URL, APIKey: "k"})
	if facts, err := other.Account(context.Background()); err != nil || facts != nil {
		t.Fatalf("groq has no account endpoint, got %v %v", facts, err)
	}
}
