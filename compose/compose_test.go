package compose

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"seek/corpus"
	"seek/llm"
	"seek/retrieve"
)

// scriptedLLM replies with a fixed sequence of answers and records what it
// was asked.
type scriptedLLM struct {
	replies  []string
	err      error
	calls    int
	messages [][]llm.Message
}

func (s *scriptedLLM) Name() string { return "fake/scripted" }

func (s *scriptedLLM) StreamChat(_ context.Context, messages []llm.Message, _ llm.StreamCallback) (string, error) {
	s.calls++
	s.messages = append(s.messages, messages)
	if s.err != nil {
		return "", s.err
	}
	if len(s.replies) == 0 {
		return "", errors.New("scriptedLLM: no reply left")
	}
	reply := s.replies[0]
	s.replies = s.replies[1:]
	return reply, nil
}

func (s *scriptedLLM) lastUserMessage() string {
	if len(s.messages) == 0 {
		return ""
	}
	last := s.messages[len(s.messages)-1]
	return last[len(last)-1].Content
}

const (
	textArticle  = "We adopted microservices in 2019. There were only three engineers at the time. Every deploy needed coordination across repositories. In hindsight a monolith was enough."
	textBob      = "We found the opposite. A small team can run microservices when the platform is managed."
	textCarol    = "It depends on *who* runs the platform_team [sic]. Costs were #1 for us."
	textAnswer   = "Use a monolith first. Split later, when teams start to collide."
	textQuestion = "How do small teams manage many services? We have ten repositories for one product."
	textCode     = "docker compose up --build\nmake test"
	textAlice    = "For a small team microservices mostly add operational overhead."
)

func passage(id, docID int64, kind, author, permalink, text string) *corpus.Passage {
	return &corpus.Passage{
		ID: id, DocID: docID, Kind: kind, Author: author, Permalink: permalink,
		Text: text, Sentences: corpus.SplitSentences(text, kind), TextHash: corpus.TextHash(text),
	}
}

// testPack returns six labelled passages:
// P1 article paragraph (4 sentences), P2 thread comment by bob (with parent),
// P3 thread comment by carol, P4 Q&A answer, P5 Q&A question, P6 code.
func testPack() *Pack {
	article := &corpus.Document{
		ID: 1, URL: "https://www.example.com/leaving", Kind: corpus.DocArticle, Title: "Leaving microservices",
		Author: "Ada", Site: "Example Blog", PublishedAt: time.Date(2021, 3, 4, 0, 0, 0, 0, time.UTC), Version: 2,
	}
	thread := &corpus.Document{
		ID: 2, URL: "https://news.example.org/item?id=1", Kind: corpus.DocThread, Title: "Ask: microservices for small teams?",
		Site: "Example News", Version: 1,
	}
	qa := &corpus.Document{
		ID: 3, URL: "https://softwareengineering.stackexchange.com/questions/1/many-services", Kind: corpus.DocThread,
		Title: "How do small teams manage many services?", Site: "Software Engineering Stack Exchange",
		License: "CC BY-SA 4.0", PublishedAt: time.Date(2015, 12, 22, 0, 0, 0, 0, time.UTC), Version: 1,
	}
	readme := &corpus.Document{ID: 4, URL: "https://example.com/readme", Kind: corpus.DocArticle, Title: "Runbook", Version: 1}

	alice := passage(20, 2, corpus.KindComment, "alice", "https://news.example.org/item?id=11", textAlice)
	p1 := passage(10, 1, corpus.KindPara, "", "", textArticle)
	p1.Heading = "What went wrong"

	return NewPack([]retrieve.Evidence{
		{Candidate: retrieve.Candidate{Passage: p1, Doc: article},
			Prev: passage(9, 1, corpus.KindPara, "", "", "Some background on the company."),
			Next: passage(11, 1, corpus.KindPara, "", "", "What we did next.")},
		{Candidate: retrieve.Candidate{Passage: passage(21, 2, corpus.KindComment, "bob", "https://news.example.org/item?id=12", textBob), Doc: thread}, Parent: alice},
		{Candidate: retrieve.Candidate{Passage: passage(22, 2, corpus.KindComment, "carol", "https://news.example.org/item?id=13", textCarol), Doc: thread}},
		{Candidate: retrieve.Candidate{Passage: passage(31, 3, corpus.KindAnswer, "dana", "https://softwareengineering.stackexchange.com/a/2", textAnswer), Doc: qa}},
		{Candidate: retrieve.Candidate{Passage: passage(30, 3, corpus.KindQuestion, "erin", qa.URL, textQuestion), Doc: qa}},
		{Candidate: retrieve.Candidate{Passage: passage(40, 4, corpus.KindCode, "", "", textCode), Doc: readme}},
	})
}

func planWith(t *testing.T, reply string) *Answer {
	t.Helper()
	answer, err := Plan(context.Background(), &scriptedLLM{replies: []string{reply}}, "What breaks when a small team adopts microservices?", testPack())
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	return answer
}

func quoteBlocks(answer *Answer) []Block {
	var out []Block
	for _, block := range answer.Blocks {
		if block.Type == BlockQuote {
			out = append(out, block)
		}
	}
	return out
}

func sentenceTexts(block Block) []string {
	out := make([]string, len(block.Sentences))
	for idx, sentence := range block.Sentences {
		out[idx] = sentence.Text
	}
	return out
}

func hasNote(answer *Answer, fragment string) bool {
	for _, note := range answer.Check.Notes {
		if strings.Contains(note, fragment) {
			return true
		}
	}
	return false
}

func TestPlanExecutesValidPlan(t *testing.T) {
	model := &scriptedLLM{replies: []string{`{"blocks":[
		{"type":"quote","sentences":["P1.S1","P1.S2"],"emphasize":["P1.S2"]},
		{"type":"connection","text":"  A commenter describes   the opposite experience. ","supports":["P1","P2","P9"]},
		{"type":"quote","sentences":["P2.S1","P2.S2"],"emphasize":["P2.S2"]}
	],"gap":"  No source compares   costs. "}`}}
	question := "What breaks when a small team adopts microservices?"
	answer, err := Plan(context.Background(), model, question, testPack())
	if err != nil {
		t.Fatal(err)
	}
	if answer.Question != question || model.calls != 1 {
		t.Errorf("question=%q calls=%d", answer.Question, model.calls)
	}
	if len(answer.Blocks) != 3 {
		t.Fatalf("blocks = %+v", answer.Blocks)
	}

	first := answer.Blocks[0]
	if first.Type != BlockQuote || first.Source != 1 || first.PassageID != 10 {
		t.Errorf("first block = %+v", first)
	}
	if got := sentenceTexts(first); len(got) != 2 || got[0] != "We adopted microservices in 2019." || got[1] != "There were only three engineers at the time." {
		t.Errorf("sentences are not the stored text: %q", got)
	}
	for _, sentence := range first.Sentences {
		if !strings.Contains(textArticle, sentence.Text) {
			t.Errorf("quoted text %q is not verbatim", sentence.Text)
		}
		if sentence.GapBefore {
			t.Errorf("consecutive sentences have no gap: %+v", sentence)
		}
	}
	if first.Sentences[0].Emphasis || !first.Sentences[1].Emphasis {
		t.Errorf("emphasis = %+v", first.Sentences)
	}
	if first.Author != "Ada" || first.Permalink != "https://www.example.com/leaving" || first.Section != "What went wrong" || first.Kind != corpus.KindPara {
		t.Errorf("provenance = %+v", first)
	}

	connection := answer.Blocks[1]
	if connection.Type != BlockConnection || connection.Text != "A commenter describes the opposite experience." {
		t.Errorf("connection = %+v", connection)
	}
	if len(connection.Supports) != 2 || connection.Supports[0] != 1 || connection.Supports[1] != 2 {
		t.Errorf("supports should list the quoted sources it cites, ignoring unknown labels: %v", connection.Supports)
	}

	second := answer.Blocks[2]
	if second.Source != 2 || second.Author != "bob" || second.Permalink != "https://news.example.org/item?id=12" || second.Kind != corpus.KindComment {
		t.Errorf("second block = %+v", second)
	}

	if len(answer.Sources) != 2 {
		t.Fatalf("sources = %+v", answer.Sources)
	}
	src := answer.Sources[0]
	if src.N != 1 || src.Title != "Leaving microservices" || src.Author != "Ada" || src.Domain != "example.com" || src.Published != "2021-03-04" || src.Version != 2 || src.Kind != corpus.DocArticle {
		t.Errorf("source 1 = %+v", src)
	}
	if answer.Sources[1].Domain != "news.example.org" || answer.Sources[1].Published != "" {
		t.Errorf("source 2 = %+v", answer.Sources[1])
	}
	if answer.Gap != "No source compares costs." {
		t.Errorf("gap = %q", answer.Gap)
	}
	if answer.Empty() || answer.Check.Verified || answer.Check.Removed != 0 {
		t.Errorf("check = %+v", answer.Check)
	}
}

func TestPlanPromptCarriesEvidenceAndContext(t *testing.T) {
	model := &scriptedLLM{replies: []string{`{"blocks":[{"type":"quote","sentences":["P1.S1"]}]}`}}
	if _, err := Plan(context.Background(), model, "why?", testPack()); err != nil {
		t.Fatal(err)
	}
	if got := model.messages[0][0]; got.Role != "system" || !strings.Contains(got.Content, "You are an editor") {
		t.Errorf("system prompt = %q", got.Content)
	}
	prompt := model.lastUserMessage()
	for _, want := range []string{
		"QUESTION: why?",
		`[P1] "Leaving microservices" by Ada — Example Blog (2021) — section: What went wrong`,
		"context before: Some background on the company.",
		"P1.S1: We adopted microservices in 2019.",
		"P1.S4: In hindsight a monolith was enough.",
		"context after: What we did next.",
		`[P2] discussion "Ask: microservices for small teams?" on Example News — comment by bob`,
		"in reply to alice: For a small team microservices mostly add operational overhead.",
		"— answer by dana",
		"— the question as asked by erin",
		"P6.S1: docker compose up --build ⏎ make test",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt is missing %q\n---\n%s", want, prompt)
		}
	}
}

func TestPlanIgnoresInvalidReferences(t *testing.T) {
	answer := planWith(t, `{"blocks":[{"type":"quote","sentences":["P1.S1","P9.S1","P1.S99","the second sentence","P1.S0"],"emphasize":["P1.S7"]}]}`)
	blocks := quoteBlocks(answer)
	if len(blocks) != 1 || len(blocks[0].Sentences) != 1 || blocks[0].Sentences[0].Text != "We adopted microservices in 2019." {
		t.Fatalf("only the valid reference should survive: %+v", blocks)
	}
	if !hasNote(answer, "ignored 5 sentence reference(s) that do not exist") {
		t.Errorf("notes = %q", answer.Check.Notes)
	}

	nothing := planWith(t, `{"blocks":[{"type":"quote","sentences":["P7.S1"]},{"type":"quote","sentences":[]}],"gap":""}`)
	if !nothing.Empty() || len(nothing.Blocks) != 0 || nothing.Gap == "" {
		t.Errorf("a plan with no resolvable excerpt is an empty answer with a gap: %+v", nothing)
	}
}

func TestPlanNeverQuotesModelText(t *testing.T) {
	// A model that tries to smuggle its own wording into a quote block.
	answer := planWith(t, `{"blocks":[{"type":"quote","sentences":["P1.S1"],"text":"Microservices always fail.","author":"Somebody Famous"}]}`)
	for _, block := range answer.Blocks {
		if strings.Contains(block.Text, "always fail") || block.Author == "Somebody Famous" {
			t.Errorf("model-written text leaked into an excerpt: %+v", block)
		}
		for _, sentence := range block.Sentences {
			if !strings.Contains(textArticle, sentence.Text) {
				t.Errorf("non-verbatim sentence: %q", sentence.Text)
			}
		}
	}
}

func TestPlanSplitsMixedPassageBlocks(t *testing.T) {
	answer := planWith(t, `{"blocks":[{"type":"quote","sentences":["P1.S3","P2.S1","P1.S1"],"emphasize":["P2.S1"]}]}`)
	blocks := quoteBlocks(answer)
	if len(blocks) != 2 {
		t.Fatalf("a block mixing two passages should become two blocks: %+v", blocks)
	}
	if blocks[0].PassageID != 10 || blocks[1].PassageID != 21 {
		t.Errorf("blocks should keep the order passages first appear in: %d, %d", blocks[0].PassageID, blocks[1].PassageID)
	}
	got := sentenceTexts(blocks[0])
	if len(got) != 2 || got[0] != "We adopted microservices in 2019." || got[1] != "Every deploy needed coordination across repositories." {
		t.Errorf("sentences should be in original order: %q", got)
	}
	if blocks[0].Sentences[0].GapBefore || !blocks[0].Sentences[1].GapBefore {
		t.Errorf("the skipped sentence should be marked: %+v", blocks[0].Sentences)
	}
	if !blocks[1].Sentences[0].Emphasis {
		t.Errorf("emphasis should follow its sentence into the split block: %+v", blocks[1].Sentences)
	}
}

func TestPlanUnderstandsRanges(t *testing.T) {
	for _, ref := range []string{"P1.S2-S4", "P1.S2-4", "P1.S2 - P1.S4", "p1.s2–s4", "P1:S2-S4", "P1S2-S4"} {
		answer := planWith(t, `{"blocks":[{"type":"quote","sentences":["`+ref+`"]}]}`)
		blocks := quoteBlocks(answer)
		if len(blocks) != 1 || len(blocks[0].Sentences) != 3 {
			t.Errorf("%q should select three sentences, got %+v", ref, blocks)
			continue
		}
		if blocks[0].Sentences[0].Text != "There were only three engineers at the time." || blocks[0].Sentences[2].Text != "In hindsight a monolith was enough." {
			t.Errorf("%q selected %q", ref, sentenceTexts(blocks[0]))
		}
	}

	backwards := planWith(t, `{"blocks":[{"type":"quote","sentences":["P1.S3-S1"]}]}`)
	if blocks := quoteBlocks(backwards); len(blocks) != 1 || len(blocks[0].Sentences) != 1 || blocks[0].Sentences[0].Text != "Every deploy needed coordination across repositories." {
		t.Errorf("a backwards range should fall back to its first sentence: %+v", blocks)
	}
}

func TestPlanCapsEmphasis(t *testing.T) {
	short := planWith(t, `{"blocks":[{"type":"quote","sentences":["P1.S1","P1.S2","P1.S3"],"emphasize":["P1.S1","P1.S2","P1.S3"]}]}`)
	emphasized := 0
	for _, sentence := range quoteBlocks(short)[0].Sentences {
		if sentence.Emphasis {
			emphasized++
		}
	}
	if emphasized != 1 || !quoteBlocks(short)[0].Sentences[0].Emphasis {
		t.Errorf("a three-sentence block keeps one emphasis, the first asked for: %+v", quoteBlocks(short)[0].Sentences)
	}

	long := planWith(t, `{"blocks":[{"type":"quote","sentences":["P1.S1-S4"],"emphasize":["P1.S1","P1.S2","P1.S3","P1.S4"]}]}`)
	emphasized = 0
	for _, sentence := range quoteBlocks(long)[0].Sentences {
		if sentence.Emphasis {
			emphasized++
		}
	}
	if emphasized != 2 {
		t.Errorf("a four-sentence block keeps two emphases, got %d", emphasized)
	}

	outside := planWith(t, `{"blocks":[{"type":"quote","sentences":["P1.S1"],"emphasize":["P1.S2","P2.S1"]}]}`)
	blocks := quoteBlocks(outside)
	if len(blocks) != 1 || len(blocks[0].Sentences) != 1 || blocks[0].Sentences[0].Emphasis {
		t.Errorf("emphasis must not add sentences or passages: %+v", blocks)
	}
}

func TestPlanNormalizesStructure(t *testing.T) {
	t.Run("duplicate excerpt dropped", func(t *testing.T) {
		answer := planWith(t, `{"blocks":[
			{"type":"quote","sentences":["P1.S1","P1.S2"]},
			{"type":"quote","sentences":["P1.S2"]},
			{"type":"quote","sentences":["P1.S2","P1.S3"]}
		]}`)
		blocks := quoteBlocks(answer)
		if len(blocks) != 2 {
			t.Fatalf("a block that repeats quoted sentences adds nothing: %+v", blocks)
		}
		if len(blocks[1].Sentences) != 2 {
			t.Errorf("a block with one new sentence is kept: %+v", blocks[1])
		}
	})

	t.Run("consecutive connections collapse", func(t *testing.T) {
		answer := planWith(t, `{"blocks":[
			{"type":"quote","sentences":["P1.S1"]},
			{"type":"connection","text":"First connection."},
			{"type":"connection","text":"Second connection."},
			{"type":"quote","sentences":["P2.S1"]}
		]}`)
		if len(answer.Blocks) != 3 || answer.Blocks[1].Text != "Second connection." {
			t.Errorf("two connections in a row should leave the later one: %+v", answer.Blocks)
		}
	})

	t.Run("trailing connection dropped", func(t *testing.T) {
		answer := planWith(t, `{"blocks":[
			{"type":"connection","text":"An opening frame."},
			{"type":"quote","sentences":["P1.S1"]},
			{"type":"connection","text":"So microservices are always a mistake."}
		]}`)
		if len(answer.Blocks) != 2 || answer.Blocks[0].Type != BlockConnection || answer.Blocks[1].Type != BlockQuote {
			t.Errorf("an answer may open with a connection but never end with one: %+v", answer.Blocks)
		}
	})

	t.Run("over-long connection dropped", func(t *testing.T) {
		long := strings.TrimSpace(strings.Repeat("word ", maxConnectionWords+1))
		answer := planWith(t, `{"blocks":[
			{"type":"quote","sentences":["P1.S1"]},
			{"type":"connection","text":"`+long+`"},
			{"type":"quote","sentences":["P2.S1"]}
		]}`)
		if len(answer.Blocks) != 2 || answer.Check.Removed != 1 || !hasNote(answer, "over-long connection") {
			t.Errorf("blocks=%d check=%+v", len(answer.Blocks), answer.Check)
		}
	})

	t.Run("connections alone are not an answer", func(t *testing.T) {
		answer := planWith(t, `{"blocks":[{"type":"connection","text":"Microservices are hard."},{"type":"connection","text":"   "}]}`)
		if len(answer.Blocks) != 0 || !answer.Empty() || answer.Gap == "" {
			t.Errorf("generated text with no excerpts must not be presented as an answer: %+v", answer)
		}
	})

	t.Run("unknown block types ignored", func(t *testing.T) {
		answer := planWith(t, `{"blocks":[{"type":"summary","text":"Everything is fine."},{"type":"QUOTE","sentences":["P1.S1"]}]}`)
		if len(answer.Blocks) != 1 || answer.Blocks[0].Type != BlockQuote {
			t.Errorf("blocks = %+v", answer.Blocks)
		}
	})

	t.Run("quote blocks are capped", func(t *testing.T) {
		answer := planWith(t, `{"blocks":[
			{"type":"quote","sentences":["P1.S1"]},{"type":"quote","sentences":["P1.S2"]},{"type":"quote","sentences":["P1.S3"]},
			{"type":"quote","sentences":["P1.S4"]},{"type":"quote","sentences":["P2.S1"]},{"type":"quote","sentences":["P2.S2"]},
			{"type":"quote","sentences":["P3.S1"]},{"type":"quote","sentences":["P4.S1"]}
		]}`)
		if got := len(quoteBlocks(answer)); got != maxQuoteBlocks {
			t.Errorf("quote blocks = %d, want %d", got, maxQuoteBlocks)
		}
	})
}

func TestPlanNumbersSourcesByFirstAppearance(t *testing.T) {
	answer := planWith(t, `{"blocks":[
		{"type":"quote","sentences":["P3.S1"]},
		{"type":"quote","sentences":["P1.S1"]},
		{"type":"quote","sentences":["P2.S1"]},
		{"type":"quote","sentences":["P4.S1"]}
	]}`)
	blocks := quoteBlocks(answer)
	if len(answer.Sources) != 3 {
		t.Fatalf("two comments from one thread share a source: %+v", answer.Sources)
	}
	if blocks[0].Source != 1 || blocks[1].Source != 2 || blocks[2].Source != 1 || blocks[3].Source != 3 {
		t.Errorf("source numbers = %d %d %d %d", blocks[0].Source, blocks[1].Source, blocks[2].Source, blocks[3].Source)
	}
	if answer.Sources[0].Title != "Ask: microservices for small teams?" || answer.Sources[2].License != "CC BY-SA 4.0" {
		t.Errorf("sources = %+v", answer.Sources)
	}
	if blocks[0].Author != "carol" || blocks[2].Author != "bob" {
		t.Errorf("each excerpt keeps its own commenter: %q, %q", blocks[0].Author, blocks[2].Author)
	}
}

func TestPlanEmptyPlanAndEmptyPack(t *testing.T) {
	withGap := planWith(t, `{"blocks":[],"gap":"No source covers this."}`)
	if !withGap.Empty() || withGap.Gap != "No source covers this." {
		t.Errorf("answer = %+v", withGap)
	}
	noGap := planWith(t, `{"blocks":[]}`)
	if noGap.Gap == "" {
		t.Error("an empty plan must explain itself")
	}

	model := &scriptedLLM{}
	answer, err := Plan(context.Background(), model, "anything", NewPack(nil))
	if err != nil {
		t.Fatal(err)
	}
	if model.calls != 0 {
		t.Error("no evidence means no model call")
	}
	if !answer.Empty() || answer.Gap == "" {
		t.Errorf("answer = %+v", answer)
	}
}

func TestPlanRetriesUnreadablePlanOnce(t *testing.T) {
	good := `{"blocks":[{"type":"quote","sentences":["P1.S1"]}]}`

	recovering := &scriptedLLM{replies: []string{"I cannot produce JSON, sorry.", "Here you go:\n```json\n" + good + "\n```"}}
	answer, err := Plan(context.Background(), recovering, "q", testPack())
	if err != nil {
		t.Fatalf("a second attempt should rescue the plan: %v", err)
	}
	if recovering.calls != 2 || len(quoteBlocks(answer)) != 1 {
		t.Errorf("calls=%d blocks=%+v", recovering.calls, answer.Blocks)
	}

	hopeless := &scriptedLLM{replies: []string{"no json", "{ still broken", "never reached"}}
	if _, err := Plan(context.Background(), hopeless, "q", testPack()); err == nil || !strings.Contains(err.Error(), "did not return an editing plan") {
		t.Errorf("want a missing-plan error, got %v", err)
	}
	if hopeless.calls != 2 {
		t.Errorf("exactly one retry expected, got %d calls", hopeless.calls)
	}

	malformed := &scriptedLLM{replies: []string{`{"blocks": nope}`, `{"blocks": "also wrong"}`}}
	if _, err := Plan(context.Background(), malformed, "q", testPack()); err == nil || !strings.Contains(err.Error(), "malformed editing plan") {
		t.Errorf("want a malformed-plan error, got %v", err)
	}

	failing := &scriptedLLM{err: errors.New("rate limited")}
	if _, err := Plan(context.Background(), failing, "q", testPack()); err == nil || err.Error() != "rate limited" {
		t.Errorf("a model error should surface unchanged, got %v", err)
	}
	if failing.calls != 1 {
		t.Errorf("a model error is not retried here, got %d calls", failing.calls)
	}
}

func TestPackLabels(t *testing.T) {
	pack := testPack()
	if item, ok := pack.item("p2"); !ok || item.Passage.Author != "bob" {
		t.Errorf("labels are case-insensitive: %+v %v", item, ok)
	}
	if _, ok := pack.item("P7"); ok {
		t.Error("P7 does not exist")
	}
	if _, ok := pack.item("P0"); ok {
		t.Error("P0 does not exist")
	}
	only := pack.Format(map[string]bool{"P2": true})
	if strings.Contains(only, "[P1]") || !strings.Contains(only, "[P2]") {
		t.Errorf("Format(only) = %s", only)
	}
}
