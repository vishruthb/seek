package compose

import (
	"context"
	"errors"
	"strings"
	"testing"

	"seek/corpus"
)

const basePlan = `{"blocks":[
	{"type":"quote","sentences":["P1.S1"],"emphasize":["P1.S1"]},
	{"type":"connection","text":"A commenter reports the opposite.","supports":["P1","P2"]},
	{"type":"quote","sentences":["P2.S2"]}
]}`

// planAndVerify runs Plan with planReply, then Verify with verifyReply.
func planAndVerify(t *testing.T, planReply, verifyReply string) (*Answer, *scriptedLLM) {
	t.Helper()
	pack := testPack()
	answer, err := Plan(context.Background(), &scriptedLLM{replies: []string{planReply}}, "What breaks when a small team adopts microservices?", pack)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	verifier := &scriptedLLM{replies: []string{verifyReply}}
	Verify(context.Background(), verifier, answer, pack)
	return answer, verifier
}

func TestVerifyCleanPass(t *testing.T) {
	answer, verifier := planAndVerify(t, basePlan, `{"blocks":[],"answers_question":"yes","gap":""}`)
	if !answer.Check.Verified || answer.Check.Removed != 0 || answer.Check.Repaired != 0 || len(answer.Check.Notes) != 0 {
		t.Errorf("check = %+v", answer.Check)
	}
	if len(answer.Blocks) != 3 || answer.Gap != "" {
		t.Errorf("a clean pass changes nothing: %+v", answer)
	}

	if verifier.calls != 1 {
		t.Fatalf("verifier calls = %d", verifier.calls)
	}
	if system := verifier.messages[0][0].Content; !strings.Contains(system, "fact-checking editor") {
		t.Errorf("system prompt = %q", system)
	}
	prompt := verifier.lastUserMessage()
	for _, want := range []string{
		"[1] quote from P1 (P1.S1): *We adopted microservices in 2019.*",
		"[2] connection: A commenter reports the opposite.",
		"[3] quote from P2 (P2.S2): A small team can run microservices when the platform is managed.",
		"P1.S2: There were only three engineers at the time.",
		"in reply to alice:",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("verifier prompt is missing %q\n---\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "[P3]") || strings.Contains(prompt, "[P6]") {
		t.Errorf("only quoted passages should be sent for verification:\n%s", prompt)
	}
}

func TestVerifyRemovesUnsupportedConnection(t *testing.T) {
	answer, _ := planAndVerify(t, basePlan, `{"blocks":[{"n":2,"verdict":"unsupported","reason":"The sources never call it the opposite."}],"answers_question":"yes","gap":""}`)
	if len(answer.Blocks) != 2 || answer.Blocks[0].Type != BlockQuote || answer.Blocks[1].Type != BlockQuote {
		t.Fatalf("the connection should be gone: %+v", answer.Blocks)
	}
	if !answer.Check.Verified || answer.Check.Removed != 1 || answer.Check.Repaired != 0 {
		t.Errorf("check = %+v", answer.Check)
	}
	if !hasNote(answer, "removed a connection the sources do not support (The sources never call it the opposite.)") {
		t.Errorf("notes = %q", answer.Check.Notes)
	}

	misleading, _ := planAndVerify(t, basePlan, `{"blocks":[{"n":2,"verdict":"Misleading"}]}`)
	if len(misleading.Blocks) != 2 || misleading.Check.Removed != 1 {
		t.Errorf("any failing verdict removes a connection: %+v", misleading.Blocks)
	}
}

func TestVerifyRemovesMisleadingQuoteAndRenumbers(t *testing.T) {
	answer, _ := planAndVerify(t, basePlan, `{"blocks":[{"n":1,"verdict":"misleading","reason":"Reads as an endorsement."}],"answers_question":"partly"}`)
	if len(answer.Blocks) != 2 {
		t.Fatalf("blocks = %+v", answer.Blocks)
	}
	quotes := quoteBlocks(answer)
	if len(quotes) != 1 || quotes[0].Author != "bob" {
		t.Fatalf("bob's excerpt should remain: %+v", quotes)
	}
	if len(answer.Sources) != 1 || answer.Sources[0].N != 1 || answer.Sources[0].Title != "Ask: microservices for small teams?" || quotes[0].Source != 1 {
		t.Errorf("sources should be renumbered after a removal: %+v / block source %d", answer.Sources, quotes[0].Source)
	}
	if answer.Blocks[0].Type != BlockConnection || len(answer.Blocks[0].Supports) != 1 || answer.Blocks[0].Supports[0] != 1 {
		t.Errorf("the connection should only cite sources still quoted: %+v", answer.Blocks[0])
	}
	if !hasNote(answer, "removed an excerpt that would mislead out of context") {
		t.Errorf("notes = %q", answer.Check.Notes)
	}
}

func TestVerifyDoesNotRemoveQuotesForOtherVerdicts(t *testing.T) {
	// An excerpt is verbatim, so it cannot be "unsupported", and relevance
	// is not the verifier's call.
	for _, verdict := range []string{"unsupported", "off_topic", "ok", "irrelevant", ""} {
		answer, _ := planAndVerify(t, basePlan, `{"blocks":[{"n":1,"verdict":"`+verdict+`","reason":"x"},{"n":3,"verdict":"`+verdict+`"}]}`)
		if len(quoteBlocks(answer)) != 2 || answer.Check.Removed != 0 {
			t.Errorf("verdict %q removed an excerpt: %+v", verdict, answer.Check)
		}
	}
	// Likewise a connection is only removed for failing its own test.
	answer, _ := planAndVerify(t, basePlan, `{"blocks":[{"n":2,"verdict":"off_topic"}]}`)
	if len(answer.Blocks) != 3 {
		t.Errorf("blocks = %+v", answer.Blocks)
	}
}

func TestVerifyExtendsQuoteWithQualification(t *testing.T) {
	answer, _ := planAndVerify(t, basePlan,
		`{"blocks":[{"n":1,"verdict":"ok","reason":"The team size matters.","add":["P1.S2","P1.S4","P2.S1","P1.S99","P1.S1"]}]}`)
	first := quoteBlocks(answer)[0]
	got := sentenceTexts(first)
	want := []string{"We adopted microservices in 2019.", "There were only three engineers at the time.", "In hindsight a monolith was enough."}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("only sentences of the block's own passage may be added, in order: %q", got)
	}
	if first.Sentences[0].GapBefore || first.Sentences[1].GapBefore || !first.Sentences[2].GapBefore {
		t.Errorf("gap markers after extension = %+v", first.Sentences)
	}
	if !first.Sentences[0].Emphasis || first.Sentences[1].Emphasis {
		t.Errorf("emphasis should stay on the sentence it was given to: %+v", first.Sentences)
	}
	if answer.Check.Repaired != 1 || answer.Check.Removed != 0 {
		t.Errorf("check = %+v", answer.Check)
	}
	if !hasNote(answer, "extended an excerpt with its qualification (The team size matters.)") {
		t.Errorf("notes = %q", answer.Check.Notes)
	}
	second := quoteBlocks(answer)[1]
	if len(second.Sentences) != 1 {
		t.Errorf("a sentence from another passage must not be added to it: %+v", second)
	}
}

func TestVerifyRepairWinsOverRemoval(t *testing.T) {
	answer, _ := planAndVerify(t, basePlan, `{"blocks":[{"n":1,"verdict":"misleading","add":["P1.S2"]}]}`)
	if len(quoteBlocks(answer)) != 2 || answer.Check.Removed != 0 || answer.Check.Repaired != 1 {
		t.Errorf("an excerpt the verifier knows how to repair should be kept: %+v", answer.Check)
	}

	// A repair that names nothing usable is no repair.
	unusable, _ := planAndVerify(t, basePlan, `{"blocks":[{"n":1,"verdict":"misleading","add":["P2.S1","nonsense"]}]}`)
	if len(quoteBlocks(unusable)) != 1 || unusable.Check.Removed != 1 || unusable.Check.Repaired != 0 {
		t.Errorf("check = %+v", unusable.Check)
	}

	// "add" on a connection means nothing.
	onConnection, _ := planAndVerify(t, basePlan, `{"blocks":[{"n":2,"verdict":"unsupported","add":["P1.S2"]}]}`)
	if len(onConnection.Blocks) != 2 || onConnection.Check.Repaired != 0 {
		t.Errorf("check = %+v blocks = %+v", onConnection.Check, onConnection.Blocks)
	}
}

func TestVerifyIgnoresOutOfRangeFindings(t *testing.T) {
	answer, _ := planAndVerify(t, basePlan, `{"blocks":[{"n":0,"verdict":"misleading"},{"n":9,"verdict":"unsupported"},{"n":-1,"verdict":"misleading"}]}`)
	if len(answer.Blocks) != 3 || answer.Check.Removed != 0 || !answer.Check.Verified {
		t.Errorf("answer = %+v", answer)
	}
}

func TestVerifyGapHandling(t *testing.T) {
	fromVerifier, _ := planAndVerify(t, basePlan, `{"blocks":[],"answers_question":"partly","gap":" No source compares   larger teams. "}`)
	if fromVerifier.Gap != "No source compares larger teams." {
		t.Errorf("gap = %q", fromVerifier.Gap)
	}

	plannerGap := basePlan[:strings.LastIndex(basePlan, "]}")] + `],"gap":"The editor's own gap."}`
	kept, _ := planAndVerify(t, plannerGap, `{"blocks":[],"gap":"The verifier's gap."}`)
	if kept.Gap != "The editor's own gap." {
		t.Errorf("the editor's gap should not be overwritten: %q", kept.Gap)
	}

	notAnswered, _ := planAndVerify(t, basePlan, `{"blocks":[],"answers_question":"NO","gap":""}`)
	if notAnswered.Gap == "" {
		t.Error("an answer judged not to address the question needs a gap note")
	}
}

func TestVerifyEverythingRemoved(t *testing.T) {
	answer, _ := planAndVerify(t, basePlan, `{"blocks":[{"n":1,"verdict":"misleading"},{"n":3,"verdict":"misleading"}],"answers_question":"yes"}`)
	if !answer.Empty() || len(answer.Blocks) != 0 {
		t.Fatalf("with no excerpts left the connection has nothing to connect: %+v", answer.Blocks)
	}
	if len(answer.Sources) != 0 {
		t.Errorf("sources = %+v", answer.Sources)
	}
	if answer.Gap == "" {
		t.Error("an emptied answer must say so")
	}
}

func TestVerifyFailureLeavesAnswerIntact(t *testing.T) {
	cases := map[string]*scriptedLLM{
		"model error":     {err: errors.New("connection refused")},
		"prose reply":     {replies: []string{"Looks good to me!"}},
		"malformed reply": {replies: []string{`{"blocks": "all fine"}`}},
	}
	for name, verifier := range cases {
		t.Run(name, func(t *testing.T) {
			pack := testPack()
			answer, err := Plan(context.Background(), &scriptedLLM{replies: []string{basePlan}}, "q", pack)
			if err != nil {
				t.Fatal(err)
			}
			Verify(context.Background(), verifier, answer, pack)
			if answer.Check.Verified {
				t.Error("a check that did not run must not be reported as verified")
			}
			if len(answer.Blocks) != 3 || answer.Check.Removed != 0 {
				t.Errorf("answer changed: %+v", answer)
			}
			if !hasNote(answer, "verification did not run") {
				t.Errorf("notes = %q", answer.Check.Notes)
			}
			if got := sentenceTexts(answer.Blocks[0]); len(got) != 1 || got[0] != "We adopted microservices in 2019." {
				t.Errorf("excerpt text lost: %q", got)
			}
		})
	}
}

func TestVerifySkipsEmptyAnswers(t *testing.T) {
	verifier := &scriptedLLM{}
	answer := &Answer{Question: "q", Gap: "nothing found"}
	Verify(context.Background(), verifier, answer, testPack())
	if verifier.calls != 0 || answer.Check.Verified {
		t.Errorf("an answer with no excerpts has nothing to verify: calls=%d check=%+v", verifier.calls, answer.Check)
	}
}

func TestMarkdownRendersExcerptsAndConnections(t *testing.T) {
	answer, _ := planAndVerify(t, `{"blocks":[
		{"type":"quote","sentences":["P1.S1","P1.S2","P1.S4"],"emphasize":["P1.S2"]},
		{"type":"connection","text":"A commenter *reports* the opposite."},
		{"type":"quote","sentences":["P2.S2"]},
		{"type":"quote","sentences":["P3.S1","P3.S2"]},
		{"type":"quote","sentences":["P4.S1"]},
		{"type":"quote","sentences":["P5.S1"]},
		{"type":"quote","sentences":["P6.S1"]}
	],"gap":"No source covers [large] teams."}`, `{"blocks":[]}`)
	md := Markdown(answer)

	for _, want := range []string{
		"> We adopted microservices in 2019. **There were only three engineers at the time.** […] In hindsight a monolith was enough.\n>\n> — Ada · Leaving microservices · example.com · 2021 [1]",
		`*A commenter \*reports\* the opposite.*`,
		"> — bob · comment on “Ask: microservices for small teams?” · news.example.org [2]",
		`> It depends on \*who\* runs the platform\_team \[sic\]. Costs were \#1 for us.`,
		"> — carol · comment on “Ask: microservices for small teams?” · news.example.org [2]",
		"> — dana · answer to “How do small teams manage many services?” · softwareengineering.stackexchange.com · 2015 [3]",
		"> — erin · asking “How do small teams manage many services?” · softwareengineering.stackexchange.com · 2015 [3]",
		"```\ndocker compose up --build\nmake test\n```\n>\n> — Runbook · example.com [4]",
		`**Not covered.** No source covers \[large\] teams.`,
		"_Quoted text is verbatim. Italic lines are seek's own. Checked against the sources, nothing changed._",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown is missing:\n%s\n--- got ---\n%s", want, md)
		}
	}
	if strings.HasSuffix(md, "\n") || strings.HasPrefix(md, "\n") {
		t.Error("markdown should be trimmed")
	}
}

func TestMarkdownCheckLine(t *testing.T) {
	quote := Block{Type: BlockQuote, Source: 1, Author: "Ada", Sentences: []Sentence{{Text: "One sentence."}}}
	sources := []SourceRef{{N: 1, Title: "Title", Domain: "example.com", Kind: corpus.DocArticle}}

	cases := []struct {
		check Check
		want  string
	}{
		{Check{}, "Not checked against the sources."},
		{Check{Verified: true}, "Checked against the sources, nothing changed."},
		{Check{Verified: true, Removed: 2}, "Checked against the sources, 2 removed."},
		{Check{Verified: true, Repaired: 1}, "Checked against the sources, 1 extended."},
		{Check{Verified: true, Removed: 1, Repaired: 3}, "Checked against the sources, 1 removed, 3 extended."},
	}
	for _, tc := range cases {
		md := Markdown(&Answer{Blocks: []Block{quote}, Sources: sources, Check: tc.check})
		if !strings.Contains(md, tc.want) {
			t.Errorf("check %+v: markdown %q lacks %q", tc.check, md, tc.want)
		}
	}

	empty := Markdown(&Answer{Gap: "Nothing relevant was found."})
	if empty != "**Not covered.** Nothing relevant was found." {
		t.Errorf("an answer without excerpts shows only its gap: %q", empty)
	}
	if got := Markdown(&Answer{}); got != "" {
		t.Errorf("empty answer = %q", got)
	}
}

func TestAttributionOmitsMissingParts(t *testing.T) {
	answer := &Answer{Sources: []SourceRef{{N: 1, Title: "Untitled notes", Domain: "notes.example", Kind: corpus.DocArticle}}}
	if got := Attribution(Block{Source: 1}, answer); got != "Untitled notes · notes.example [1]" {
		t.Errorf("attribution = %q", got)
	}
	// A block whose source is out of range must not panic.
	if got := Attribution(Block{Source: 7, Author: "x"}, answer); !strings.Contains(got, "[7]") {
		t.Errorf("attribution = %q", got)
	}
	if ThreadRole(corpus.KindAnswer) != "answer to" || ThreadRole(corpus.KindQuestion) != "asking" || ThreadRole(corpus.KindComment) != "comment on" || ThreadRole("") != "comment on" {
		t.Error("thread roles changed")
	}
}
