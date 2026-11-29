package engine

import (
	"context"
	"errors"
	"testing"

	"seek/llm"
)

// failingEmbedder proves that a code path never asks for an embedding.
type failingEmbedder struct{ calls int }

func (f *failingEmbedder) Name() string { return "fake/failing" }

func (f *failingEmbedder) Embed(context.Context, []string, llm.EmbedKind) ([][]float32, error) {
	f.calls++
	return nil, errors.New("embedding backend should not be called")
}

// Peek runs on every keystroke, so it must stay on the lexical index: no
// model, no embedding request, nothing sent anywhere.
func TestPeekIsLexicalOnly(t *testing.T) {
	embedder := &failingEmbedder{}
	eng := &Engine{Store: seededStore(t), Embedder: embedder, Config: Config{Web: WebAlways}}

	result, err := eng.Peek(context.Background(), question)
	if err != nil {
		t.Fatal(err)
	}
	if embedder.calls != 0 {
		t.Errorf("peek made %d embedding calls", embedder.calls)
	}
	if len(result.Passages) == 0 || len(result.Passages) > 4 || result.Answer != nil || result.Web.Used {
		t.Errorf("peek result = %d passages, answer %v, web %+v", len(result.Passages), result.Answer, result.Web)
	}
	seen := map[string]bool{}
	for _, passage := range result.Passages {
		if seen[passage.URL] {
			t.Errorf("peek should show one passage per document, saw %s twice", passage.URL)
		}
		seen[passage.URL] = true
	}

	none, err := eng.Peek(context.Background(), "lattice chromodynamics")
	if err != nil || none.Passages == nil || len(none.Passages) != 0 {
		t.Errorf("no matches should be an empty, non-nil list: %+v %v", none.Passages, err)
	}
}

// The passages are handed to the caller before the editor runs, so a reader
// has the evidence in front of them while the answer is composed.
func TestAskSharesPassagesBeforeComposing(t *testing.T) {
	model := &routedLLM{editor: reply(twoQuotes), verifier: reply(allFine)}
	eng := &Engine{Store: seededStore(t), LLM: model, Config: Config{Web: WebNever, Verify: true}}

	var early []PassageHit
	result, err := eng.Ask(context.Background(), Request{Question: question}, func(event Event) {
		if event.Stage == StageCompose {
			early = event.Passages
		} else if len(event.Passages) != 0 {
			t.Errorf("only the compose stage carries passages, %q did too", event.Stage)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(early) == 0 || len(early) != len(result.Passages) || early[0].ID != result.Passages[0].ID {
		t.Errorf("compose-stage passages = %d, final = %d", len(early), len(result.Passages))
	}
}
