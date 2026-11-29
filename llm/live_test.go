package llm

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveOpenRouterFree streams a real reply from OpenRouter's free router.
// It runs only with SEEK_LIVE=1 and OPENROUTER_API_KEY set.
func TestLiveOpenRouterFree(t *testing.T) {
	key := os.Getenv("OPENROUTER_API_KEY")
	if os.Getenv("SEEK_LIVE") == "" || key == "" {
		t.Skip("set SEEK_LIVE=1 and OPENROUTER_API_KEY to run")
	}
	preset, _ := LookupPreset("openrouter")
	client, err := NewClient(ClientConfig{Provider: preset.Name, Label: preset.Label, BaseURL: preset.BaseURL, APIKey: key, Model: preset.Model})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	start := time.Now()
	var first time.Duration
	var reasoning int
	full, err := client.StreamChat(ctx, []Message{{Role: "user", Content: "Reply with exactly: seek works"}}, func(d Delta) {
		if first == 0 {
			first = time.Since(start)
		}
		reasoning += len(d.Reasoning)
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("first delta %s, total %s, reasoning chars %d, reply %q", first, time.Since(start), reasoning, full)
	if !strings.Contains(strings.ToLower(full), "seek works") {
		t.Fatalf("unexpected reply %q", full)
	}
}
