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

func TestExtractJSON(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"bare object", `{"a":1}`, `{"a":1}`},
		{"surrounding whitespace", "\n  {\"a\":1}\n", `{"a":1}`},
		{"code fence", "```json\n{\"a\":1}\n```", `{"a":1}`},
		{"prose around", `Here is the plan: {"a":1} Hope that helps!`, `{"a":1}`},
		{"nested", `{"blocks":[{"type":"quote","ids":{"p":1}}],"gap":""} trailing`, `{"blocks":[{"type":"quote","ids":{"p":1}}],"gap":""}`},
		{"braces in strings", `{"text":"a } b { c","n":1}`, `{"text":"a } b { c","n":1}`},
		{"escaped quotes", `{"text":"say \"}\" now","n":1}`, `{"text":"say \"}\" now","n":1}`},
		{"escaped backslash before quote", `{"path":"C:\\","n":{"x":1}}`, `{"path":"C:\\","n":{"x":1}}`},
		{"reasoning tags", `<think>{"draft":1} maybe not</think>{"final":2}`, `{"final":2}`},
		{"first of two objects", `{"a":1} {"b":2}`, `{"a":1}`},
		{"stray closer first", `oops } then {"a":1}`, `{"a":1}`},
		{"multiline", "{\n  \"a\": [\n    1,\n    2\n  ]\n}", "{\n  \"a\": [\n    1,\n    2\n  ]\n}"},
		{"no object", `I cannot comply.`, ``},
		{"array only", `[1,2,3]`, ``},
		{"empty", ``, ``},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExtractJSON(tc.in); got != tc.want {
				t.Errorf("ExtractJSON(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestExtractJSONRejectsTruncatedObject(t *testing.T) {
	truncated := `{"blocks":[{"type":"quote","sentences":["P1.S1"]},{"type":"conn`
	if got := ExtractJSON(truncated); got != "" {
		t.Errorf("a reply cut off mid-object has no complete JSON, got %q", got)
	}
}

type plainProvider struct {
	reply string
	err   error
	calls int
}

func (p *plainProvider) Name() string { return "fake/plain" }

func (p *plainProvider) StreamChat(_ context.Context, _ []Message, _ StreamCallback) (string, error) {
	p.calls++
	return p.reply, p.err
}

type jsonProvider struct {
	plainProvider
	jsonReply string
	jsonErr   error
	jsonCalls int
}

func (p *jsonProvider) ChatJSON(_ context.Context, _ []Message) (string, error) {
	p.jsonCalls++
	return p.jsonReply, p.jsonErr
}

func TestCompleteJSON(t *testing.T) {
	ctx := context.Background()
	messages := []Message{{Role: "user", Content: "Return JSON."}}

	if _, err := CompleteJSON(ctx, nil, messages); err == nil {
		t.Error("a nil provider should be an error, not a panic")
	}

	native := &jsonProvider{jsonReply: "```json\n{\"a\":1}\n```"}
	got, err := CompleteJSON(ctx, native, messages)
	if err != nil || got != `{"a":1}` {
		t.Errorf("native JSON mode: %q, %v", got, err)
	}
	if native.jsonCalls != 1 || native.calls != 0 {
		t.Errorf("JSON mode should be preferred: json=%d plain=%d", native.jsonCalls, native.calls)
	}

	plain := &plainProvider{reply: `Sure: {"b":2}`}
	got, err = CompleteJSON(ctx, plain, messages)
	if err != nil || got != `{"b":2}` || plain.calls != 1 {
		t.Errorf("plain provider: %q, %v, calls=%d", got, err, plain.calls)
	}

	failing := &plainProvider{err: errors.New("boom")}
	if _, err := CompleteJSON(ctx, failing, messages); err == nil || err.Error() != "boom" {
		t.Errorf("plain error = %v", err)
	}

	prose := &plainProvider{reply: "I would rather not."}
	if got, err := CompleteJSON(ctx, prose, messages); err != nil || got != "" {
		t.Errorf("a reply without JSON is empty, not an error: %q, %v", got, err)
	}
}

func TestCompleteJSONFallsBackWhenJSONModeIsRejected(t *testing.T) {
	ctx := context.Background()
	messages := []Message{{Role: "user", Content: "Return JSON."}}

	rejected := &jsonProvider{
		plainProvider: plainProvider{reply: `{"via":"plain"}`},
		jsonErr:       &APIError{Provider: "x", StatusCode: http.StatusBadRequest, Message: "response_format is not supported"},
	}
	got, err := CompleteJSON(ctx, rejected, messages)
	if err != nil || got != `{"via":"plain"}` {
		t.Errorf("HTTP 400 from JSON mode should fall back to plain chat: %q, %v", got, err)
	}
	if rejected.jsonCalls != 1 || rejected.calls != 1 {
		t.Errorf("calls: json=%d plain=%d", rejected.jsonCalls, rejected.calls)
	}

	for name, jsonErr := range map[string]error{
		"server error":  &APIError{Provider: "x", StatusCode: http.StatusInternalServerError, Message: "overloaded"},
		"rate limit":    &APIError{Provider: "x", StatusCode: http.StatusTooManyRequests, Message: "slow down"},
		"unauthorized":  &APIError{Provider: "x", StatusCode: http.StatusUnauthorized, Message: "bad key"},
		"network error": errors.New("connection reset"),
	} {
		provider := &jsonProvider{plainProvider: plainProvider{reply: `{"via":"plain"}`}, jsonErr: jsonErr}
		if _, err := CompleteJSON(ctx, provider, messages); !errors.Is(err, jsonErr) {
			t.Errorf("%s: err = %v, want the original error", name, err)
		}
		if provider.calls != 0 {
			t.Errorf("%s: only a rejected request format justifies a second call", name)
		}
	}
}

func TestOpenAIChatJSONRequestsJSONMode(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(raw, &body)
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"{\\\"ok\\\":\"}}]}\n\n")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"true}\"}}]}\n\n")
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	client, err := NewOpenAI("test-key", srv.URL, "test-model")
	if err != nil {
		t.Fatal(err)
	}
	messages := []Message{{Role: "user", Content: "Return JSON."}}

	got, err := client.ChatJSON(context.Background(), messages)
	if err != nil || got != `{"ok":true}` {
		t.Fatalf("ChatJSON = %q, %v", got, err)
	}
	if _, err := client.StreamChat(context.Background(), messages, nil); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 {
		t.Fatalf("requests = %d", len(bodies))
	}
	format, _ := bodies[0]["response_format"].(map[string]any)
	if format["type"] != "json_object" || bodies[0]["stream"] != true {
		t.Errorf("JSON mode request = %v", bodies[0])
	}
	if _, present := bodies[1]["response_format"]; present {
		t.Errorf("ordinary chat must not ask for JSON: %v", bodies[1])
	}

	var viaHelper JSONProvider = client
	if _, ok := viaHelper.(LLMProvider); !ok {
		t.Error("OpenAI should satisfy both interfaces")
	}
}

func TestOllamaChatJSONRequestsJSONMode(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(raw, &body)
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "application/x-ndjson")
		io.WriteString(w, "{\"message\":{\"role\":\"assistant\",\"content\":\"{\\\"ok\\\":\"},\"done\":false}\n")
		io.WriteString(w, "{\"message\":{\"role\":\"assistant\",\"content\":\"true}\"},\"done\":true}\n")
	}))
	defer srv.Close()

	client := NewOllama(srv.URL, "test-model")
	messages := []Message{{Role: "user", Content: "Return JSON."}}

	got, err := client.ChatJSON(context.Background(), messages)
	if err != nil || got != `{"ok":true}` {
		t.Fatalf("ChatJSON = %q, %v", got, err)
	}
	if _, err := client.StreamChat(context.Background(), messages, nil); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 {
		t.Fatalf("requests = %d", len(bodies))
	}
	options, _ := bodies[0]["options"].(map[string]any)
	if bodies[0]["format"] != "json" || options["temperature"] != float64(0) {
		t.Errorf("JSON mode request = %v", bodies[0])
	}
	if _, present := bodies[1]["format"]; present {
		t.Errorf("ordinary chat must not ask for JSON: %v", bodies[1])
	}
	if _, present := bodies[1]["options"]; present {
		t.Errorf("ordinary chat should leave sampling options alone: %v", bodies[1])
	}
}

func TestCompleteJSONThroughRealClientFallback(t *testing.T) {
	// A server that rejects response_format, as some OpenAI-compatible
	// backends do, and answers plain requests.
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), "response_format") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"message":"unknown field response_format"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Plan: {\\\"blocks\\\":[]}\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()

	client, err := NewOpenAI("test-key", srv.URL, "test-model")
	if err != nil {
		t.Fatal(err)
	}
	got, err := CompleteJSON(context.Background(), client, []Message{{Role: "user", Content: "Return JSON."}})
	if err != nil || got != `{"blocks":[]}` {
		t.Errorf("CompleteJSON = %q, %v", got, err)
	}
	if requests != 2 {
		t.Errorf("requests = %d, want the rejected JSON-mode call and one plain call", requests)
	}
}
