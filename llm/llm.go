package llm

import (
	"context"
	"fmt"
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

type APIError struct {
	Provider   string
	StatusCode int
	Message    string
	RetryAfter time.Duration
}

func (e *APIError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("%s (retry in %s)", e.Message, e.RetryAfter.Round(time.Second))
	}
	return e.Message
}
