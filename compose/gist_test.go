package compose

import (
	"strings"
	"testing"
)

const gistPlan = `{"gist":"The writers say a small team pays for microservices in coordination.","blocks":[
  {"type":"quote","sentences":["P1.S2","P1.S3"],"emphasize":["P1.S3"]},
  {"type":"quote","sentences":["P2.S2"],"emphasize":["P2.S2"]}
],"gap":""}`

func TestPlanKeepsOneLineGist(t *testing.T) {
	answer := planWith(t, gistPlan)
	if answer.Gist != "The writers say a small team pays for microservices in coordination." {
		t.Fatalf("gist = %q", answer.Gist)
	}
	if !strings.HasPrefix(Markdown(answer), "*The writers say a small team pays for microservices in coordination.*\n\n> ") {
		t.Errorf("the gist should open the rendered answer in italics:\n%s", Markdown(answer))
	}
}

func TestPlanDropsGistThatCannotStand(t *testing.T) {
	long := strings.Repeat("word ", maxGistWords+1)
	tooLong := planWith(t, strings.Replace(gistPlan, "The writers say a small team pays for microservices in coordination.", strings.TrimSpace(long), 1))
	if tooLong.Gist != "" {
		t.Errorf("an over-long gist should be dropped, got %q", tooLong.Gist)
	}
	// A summary with nothing quoted under it would be an unsupported claim.
	alone := planWith(t, `{"gist":"Microservices are costly.","blocks":[],"gap":"No source covers this."}`)
	if alone.Gist != "" || !alone.Empty() {
		t.Errorf("a gist needs excerpts: %+v", alone)
	}
}

func TestVerifyRemovesUnsupportedGist(t *testing.T) {
	answer, llm := planAndVerify(t, gistPlan, `{"gist":"unsupported","gist_reason":"No quote mentions cost.","blocks":[]}`)
	if answer.Gist != "" {
		t.Fatalf("gist should be removed, got %q", answer.Gist)
	}
	if len(quoteBlocks(answer)) != 2 || answer.Check.Removed != 1 {
		t.Errorf("only the gist goes: blocks=%d check=%+v", len(quoteBlocks(answer)), answer.Check)
	}
	if !hasNote(answer, "removed a summary the excerpts do not support (No quote mentions cost.)") {
		t.Errorf("notes = %q", answer.Check.Notes)
	}
	if !strings.Contains(llm.lastUserMessage(), "gist: The writers say a small team pays for microservices in coordination.") {
		t.Error("the verifier must be shown the gist")
	}

	kept, _ := planAndVerify(t, gistPlan, `{"gist":"ok","blocks":[]}`)
	if kept.Gist == "" || kept.Check.Removed != 0 {
		t.Errorf("a supported gist stays: %+v", kept.Check)
	}
	offSubject, _ := planAndVerify(t, gistPlan, `{"on_subject":false,"blocks":[]}`)
	if offSubject.Gist != "" {
		t.Errorf("an off-subject answer keeps no gist: %q", offSubject.Gist)
	}
}

// The compact view shows an emphasized sentence on its own. Verification can
// say that a particular one must keep its neighbours.
func TestVerifyFlagsQuotesThatNeedContext(t *testing.T) {
	answer, llm := planAndVerify(t, gistPlan, `{"blocks":[{"n":1,"verdict":"ok","keep_context":true}]}`)
	quotes := quoteBlocks(answer)
	if len(quotes) != 2 {
		t.Fatalf("flagging context removes nothing: %+v", answer.Blocks)
	}
	if !quotes[0].NeedsContext || quotes[1].NeedsContext {
		t.Errorf("needs_context = %v, %v", quotes[0].NeedsContext, quotes[1].NeedsContext)
	}
	if answer.Check.Removed != 0 || answer.Check.Repaired != 0 {
		t.Errorf("check = %+v", answer.Check)
	}
	// The verifier can only judge the emphasized sentence if it can see which one it is.
	if !strings.Contains(llm.lastUserMessage(), "*") {
		t.Error("the emphasized sentence should be marked in the verifier listing")
	}
}
