package llm

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Delta is one streamed piece of a reply. Reasoning models send their
// thinking as Reasoning before any Content.
type Delta struct {
	Content   string
	Reasoning string
}

type StreamCallback func(Delta)

type LLMProvider interface {
	StreamChat(ctx context.Context, messages []Message, onDelta StreamCallback) (string, error)
	Name() string
}

// ModelClient is a provider seek can also list models from and warm up.
type ModelClient interface {
	LLMProvider
	Provider() string
	Model() string
	Models(ctx context.Context) ([]ModelInfo, error)
	Preconnect(ctx context.Context)
}

// New returns the client for cfg.Provider: the Messages API for Anthropic,
// the OpenAI-compatible API for everything else.
func New(cfg ClientConfig) (ModelClient, error) {
	if strings.EqualFold(strings.TrimSpace(cfg.Provider), AnthropicPreset) {
		return NewAnthropicClient(cfg)
	}
	return NewClient(cfg)
}

type APIError struct {
	Provider   string
	StatusCode int
	Message    string
	RetryAfter time.Duration
	// Upstream names the host behind a router such as OpenRouter when that
	// host is the one that failed. SharedPool is set when the limit hit is
	// capacity the router shares between all its users.
	Upstream   string
	SharedPool bool
}

func (e *APIError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("%s (retry in %s)", e.Message, e.RetryAfter.Round(time.Second))
	}
	return e.Message
}
