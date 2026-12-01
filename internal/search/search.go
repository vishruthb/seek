package search

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type SearchResult struct {
	Title   string
	URL     string
	Content string
	Score   float64
}

// Depths are Tavily's search depths, fastest first. "ultra-fast" and "fast"
// trade some relevance for latency; "advanced" is the slowest and costs 2
// credits instead of 1.
var Depths = []string{"ultra-fast", "fast", "basic", "advanced"}

// DefaultDepth is used when no depth is configured.
const DefaultDepth = "fast"

// NormalizeDepth returns the canonical depth name, or "" if depth is not one.
func NormalizeDepth(depth string) string {
	depth = strings.TrimSpace(strings.ToLower(depth))
	for _, known := range Depths {
		if depth == known {
			return known
		}
	}
	return ""
}

// DepthList is the depths as prose, for usage and error messages.
func DepthList() string {
	return strings.Join(Depths[:len(Depths)-1], ", ") + " or " + Depths[len(Depths)-1]
}

type SearchProvider interface {
	Search(ctx context.Context, query string, maxResults int) ([]SearchResult, error)
}

type APIError struct {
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
