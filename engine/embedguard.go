package engine

import (
	"context"
	"fmt"
	"sync"
	"time"

	"seek/llm"
)

const embedPause = 5 * time.Minute

// guardedEmbedder stops calling an embedding backend that keeps failing, so a
// missing model or an API without embeddings costs one slow request instead
// of one per question. Retrieval falls back to lexical search meanwhile.
type guardedEmbedder struct {
	inner llm.Embedder

	mu          sync.Mutex
	failures    int
	pausedUntil time.Time
	lastErr     error
}

// GuardEmbedder wraps an embedder with a circuit breaker. A nil embedder
// stays nil.
func GuardEmbedder(inner llm.Embedder) llm.Embedder {
	if inner == nil {
		return nil
	}
	return &guardedEmbedder{inner: inner}
}

func (g *guardedEmbedder) Name() string { return g.inner.Name() }

func (g *guardedEmbedder) Embed(ctx context.Context, texts []string, kind llm.EmbedKind) ([][]float32, error) {
	g.mu.Lock()
	if time.Now().Before(g.pausedUntil) {
		err := g.lastErr
		g.mu.Unlock()
		return nil, fmt.Errorf("semantic search paused: %w", err)
	}
	g.mu.Unlock()

	out, err := g.inner.Embed(ctx, texts, kind)

	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case err == nil:
		g.failures = 0
	case ctx.Err() != nil:
		// The caller gave up; that says nothing about the backend.
	default:
		g.failures++
		g.lastErr = err
		if g.failures >= 2 {
			g.pausedUntil = time.Now().Add(embedPause)
		}
	}
	return out, err
}
