package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func answerOfSize(bytes int) string {
	unit := "## Section heading\n\nTransformers use **self-attention** to weigh tokens [1]. Each head projects queries, keys and values, then mixes them [2].\n\n- first point about `attention`\n- second point about heads\n\n```go\nfunc main() {\n\tfmt.Println(\"hello\")\n}\n```\n\n"
	return strings.Repeat(unit, bytes/len(unit)+1)[:bytes]
}

// streamCost streams answer in 4-byte tokens through Update the way Bubble
// Tea would: View after every message, and one render frame per
// tokensPerFrame tokens. It returns the CPU time per token.
func streamCost(t testing.TB, cfg Config, answer string, tokensPerFrame int) time.Duration {
	m := NewModelWithOptions(cfg, "", &fakeSearchProvider{}, &fakeLLMProvider{name: "x"}, ModelOptions{})
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.startTurn(Turn{Query: "q"}, false)
	m.phase = phaseReading

	start := time.Now()
	tokens := 0
	for i := 0; i < len(answer); i += 4 {
		m.Update(streamBatchMsg{RequestID: m.requestID, Text: answer[i:min(i+4, len(answer))]})
		_ = m.View()
		tokens++
		if tokens%tokensPerFrame == 0 {
			m.Update(renderFrameMsg{})
			_ = m.View()
		}
	}
	m.Update(streamBatchMsg{RequestID: m.requestID, Done: true})
	_ = m.View()
	elapsed := time.Since(start)
	if got := m.turns[0].Response; got != answer {
		t.Fatalf("streamed response mismatch: %d vs %d bytes", len(got), len(answer))
	}
	return elapsed / time.Duration(tokens)
}

// Baseline before this change, measured on the same machine with the same
// answers (render + View per token): 3 KB 15.6ms/token, 12 KB 153ms/token.
// The budget is 1ms per token, 150x under the old 12 KB cost, so the test
// stays meaningful on slow CI machines.
func TestStreamingRenderBudget(t *testing.T) {
	for _, tc := range []struct {
		name  string
		bytes int
	}{{"3KB", 3 * 1024}, {"12KB", 12 * 1024}} {
		// 8 tokens per 33ms frame is ~240 tokens/s; 1 is the worst case.
		for _, display := range []string{"inline", "fullscreen"} {
			cfg := DefaultConfig()
			cfg.Display = display
			for _, perFrame := range []int{8, 1} {
				cost := streamCost(t, cfg, answerOfSize(tc.bytes), perFrame)
				t.Logf("%s %s tokens/frame=%d: %s per token", tc.name, display, perFrame, cost)
				// The race detector slows everything about tenfold; only log then.
				if cost > time.Millisecond && !raceEnabled {
					t.Errorf("%s %s: %s per token is over the 1ms budget", tc.name, display, cost)
				}
			}
		}
	}
}

func TestStreamBatchCarriesTerminalEvent(t *testing.T) {
	sub := make(chan tea.Msg, 8)
	sub <- tokenMsg{RequestID: 3, Text: "a"}
	sub <- tokenMsg{RequestID: 3, Text: "b"}
	sub <- streamDoneMsg{RequestID: 3}
	sub <- tokenMsg{RequestID: 3, Text: "late"}
	batch := waitForStream(sub)().(streamBatchMsg)
	if batch.Text != "ab" || !batch.Done || batch.RequestID != 3 {
		t.Fatalf("unexpected batch %+v", batch)
	}
}
