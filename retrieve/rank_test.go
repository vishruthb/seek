package retrieve

import (
	"fmt"
	"strings"
	"testing"

	"seek/corpus"
)

// cand builds a synthetic candidate. Each call gets its own document unless
// docID is given.
func cand(id int64, docID int64, score float64, text string) Candidate {
	return Candidate{
		Passage: &corpus.Passage{ID: id, DocID: docID, Text: text, Kind: corpus.KindPara, TextHash: corpus.TextHash(text)},
		Doc:     &corpus.Document{ID: docID, Title: "Doc " + fmt.Sprint(docID)},
		Score:   score,
		stems:   StemSet(text),
	}
}

func ids(cands []Candidate) []int64 {
	out := make([]int64, len(cands))
	for idx, c := range cands {
		out[idx] = c.Passage.ID
	}
	return out
}

func distinctText(n int) string {
	// Unrelated vocabulary per candidate, so redundancy never decides a pick.
	words := []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot", "golf", "hotel", "india", "juliet"}
	return strings.Repeat(words[n%len(words)]+" ", 6)
}

func TestSelectDiverseAppliesEvidenceFloor(t *testing.T) {
	opts := Options{}.withDefaults()

	// Plenty of good candidates: the weak tail is left out.
	var strong []Candidate
	for idx, score := range []float64{1.0, 0.9, 0.8, 0.7, 0.65, 0.3, 0.2} {
		strong = append(strong, cand(int64(idx+1), int64(idx+1), score, distinctText(idx)))
	}
	got := ids(selectDiverse(strong, opts))
	if len(got) != 5 {
		t.Fatalf("candidates under %.0f%% of the best score should be dropped: picked %v", evidenceFloor*100, got)
	}
	for _, id := range got {
		if id > 5 {
			t.Errorf("weak candidate %d made it into the evidence", id)
		}
	}

	// A thin corpus: weak candidates fill the pack up to the minimum only.
	var thin []Candidate
	for idx, score := range []float64{1.0, 0.9, 0.3, 0.25, 0.2, 0.1} {
		thin = append(thin, cand(int64(idx+1), int64(idx+1), score, distinctText(idx)))
	}
	got = ids(selectDiverse(thin, opts))
	if len(got) != minEvidence {
		t.Fatalf("want the minimum pack of %d, got %v", minEvidence, got)
	}

	if picked := selectDiverse(nil, opts); len(picked) != 0 {
		t.Errorf("no candidates should give no evidence: %v", picked)
	}
}

func TestSelectDiversePrefersNewInformation(t *testing.T) {
	opts := Options{SelectK: 2}.withDefaults()
	base := "small team microservices deploys coordination repositories overhead"
	cands := []Candidate{
		cand(1, 1, 1.00, base),
		cand(2, 2, 0.98, base+" again"), // nearly the same words as the first
		cand(3, 3, 0.90, "managed platform kubernetes operators pagers outages"),
	}
	got := ids(selectDiverse(cands, opts))
	if len(got) != 2 || got[0] != 1 || got[1] != 3 {
		t.Errorf("the second pick should add something new, got %v", got)
	}
}

func TestSelectDiverseCapsAndBudget(t *testing.T) {
	var sameDoc []Candidate
	for idx := 0; idx < 6; idx++ {
		sameDoc = append(sameDoc, cand(int64(idx+1), 7, 1.0-float64(idx)*0.01, distinctText(idx)))
	}
	if got := selectDiverse(sameDoc, Options{PerDoc: 2}.withDefaults()); len(got) != 2 {
		t.Errorf("per-document cap ignored: %v", ids(got))
	}

	big := strings.Repeat("x", 500)
	budgeted := []Candidate{
		cand(1, 1, 1.0, big),
		cand(2, 2, 0.9, big+"y"),
		cand(3, 3, 0.8, "short and still useful"),
	}
	got := ids(selectDiverse(budgeted, Options{BudgetBytes: 600}.withDefaults()))
	if len(got) != 2 || got[0] != 1 || got[1] != 3 {
		t.Errorf("a passage that does not fit the budget should be skipped, not end the pack: %v", got)
	}
}

func TestAssessCoverage(t *testing.T) {
	q := ParseQuery("What breaks when a small team adopts microservices?")
	onTopic := func(id, doc int64) Candidate {
		return cand(id, doc, 1, "A small team that adopts microservices will find that the operational work breaks their roadmap, because every service needs care and feeding.")
	}
	offTopic := cand(9, 9, 1, "Sourdough starters need feeding twice a day and a warm place to rise, otherwise the loaf turns out flat and dense and rather sad.")
	tooShort := cand(8, 8, 1, "Small team adopts microservices; it breaks.")

	report := assessCoverage(q, []Candidate{onTopic(1, 1), onTopic(2, 1), onTopic(3, 2), offTopic, tooShort})
	if report.Strong != 3 || report.Documents != 2 || !report.Sufficient {
		t.Errorf("three strong passages from two documents should be sufficient: %+v", report)
	}

	oneVoice := assessCoverage(q, []Candidate{onTopic(1, 1), onTopic(2, 1), onTopic(3, 1)})
	if oneVoice.Sufficient || oneVoice.Documents != 1 {
		t.Errorf("a single document is not sufficient coverage: %+v", oneVoice)
	}
	few := assessCoverage(q, []Candidate{onTopic(1, 1), onTopic(2, 2), offTopic, tooShort})
	if few.Sufficient || few.Strong != 2 {
		t.Errorf("two strong passages are not enough: %+v", few)
	}
	if empty := assessCoverage(ParseQuery("the of and"), []Candidate{onTopic(1, 1)}); empty.Strong != 0 || empty.Sufficient {
		t.Errorf("a question with no content words cannot be covered: %+v", empty)
	}
}

func TestCoverageWeightsAndTitleCredit(t *testing.T) {
	q := Query{Stems: []string{Stem("microservice"), Stem("team"), Stem("break")}, Weights: []float64{3, 1, 1}}

	body := cand(1, 1, 0, "the team said it would break")
	if got := coverage(q, body); got < 0.39 || got > 0.41 {
		t.Errorf("two light terms of weight 1 out of 5 = %.3f, want 0.4", got)
	}

	titled := cand(2, 2, 0, "the team said it would break")
	titled.Doc.Title = "Microservice regrets"
	if got := coverage(q, titled); got < 0.69 || got > 0.71 {
		t.Errorf("a title match earns half credit: got %.3f, want 0.7", got)
	}

	headed := cand(3, 3, 0, "nothing relevant here at all")
	headed.Passage.Heading = "When a team will break"
	if got := coverage(q, headed); got < 0.19 || got > 0.21 {
		t.Errorf("heading-only matches earn half credit: got %.3f, want 0.2", got)
	}

	if got := coverage(Query{}, body); got != 0 {
		t.Errorf("no terms = %.3f", got)
	}
	unweighted := Query{Stems: []string{"team", "break", "absent", "missing"}}
	if got := coverage(unweighted, body); got != 0.5 {
		t.Errorf("missing weights default to 1: got %.3f", got)
	}
}

func TestScoreAllRewardsExplanationsAndPenalisesNoise(t *testing.T) {
	plain := "The small team adopted microservices during the second year of the company and kept them for a long while afterwards, across many projects."
	mk := func(text, kind string) Candidate {
		c := cand(1, 1, 0, text)
		c.Passage.Kind = kind
		c.fused = 1
		c.Coverage = 1
		return c
	}
	cands := []Candidate{
		mk(plain, corpus.KindPara), // 0 baseline
		mk("The small team adopted microservices and it failed, because in practice we had to run a platform; in hindsight the lesson was obvious to everyone.", corpus.KindPara), // 1 explanation
		mk(plain+" Subscribe to the newsletter for more.", corpus.KindPara), // 2 boilerplate
		mk(plain, corpus.KindCode),                                      // 3 code
		mk("Should a small team adopt microservices?", corpus.KindPara), // 4 question only
		mk(plain, corpus.KindList),                                      // 5 list
	}
	scoreAll(cands)

	base := cands[0].Score
	if cands[1].Score <= base {
		t.Errorf("explanatory, first-hand prose should outrank a plain mention: %.3f vs %.3f", cands[1].Score, base)
	}
	if cands[2].Score >= base*0.6 {
		t.Errorf("boilerplate should be heavily penalised: %.3f vs %.3f", cands[2].Score, base)
	}
	if cands[3].Score >= base || cands[5].Score >= base || cands[3].Score >= cands[5].Score {
		t.Errorf("code < list < prose expected: code %.3f list %.3f prose %.3f", cands[3].Score, cands[5].Score, base)
	}
	if cands[4].Score >= base {
		t.Errorf("a passage that only asks the question should rank below one that states something: %.3f vs %.3f", cands[4].Score, base)
	}
}

func TestScoreAllUsesCosineWhenVectorsExist(t *testing.T) {
	text := "The small team adopted microservices during the second year of the company and kept them for a long while afterwards, across many projects."
	mk := func(cosine float64) Candidate {
		c := cand(1, 1, 0, text)
		c.fused = 0.5
		c.Coverage = 0.5
		c.Cosine = cosine
		c.vector = []float32{1, 0}
		return c
	}
	cands := []Candidate{mk(0.9), mk(0.5), mk(0.1)}
	scoreAll(cands)
	if !(cands[0].Score > cands[1].Score && cands[1].Score > cands[2].Score) {
		t.Errorf("with equal lexical signals, cosine should order candidates: %.3f %.3f %.3f", cands[0].Score, cands[1].Score, cands[2].Score)
	}
}

func TestSimilarity(t *testing.T) {
	a := cand(1, 1, 0, "small team microservices overhead")
	b := cand(2, 2, 0, "small team microservices benefits")
	c := cand(3, 3, 0, "sourdough starter hydration")
	if got := similarity(a, b); got < 0.59 || got > 0.61 {
		t.Errorf("jaccard of 3 shared out of 5 = %.3f", got)
	}
	if got := similarity(a, c); got != 0 {
		t.Errorf("disjoint texts = %.3f", got)
	}
	if got := similarity(a, Candidate{Passage: a.Passage, Doc: a.Doc}); got != 0 {
		t.Errorf("no stems = %.3f", got)
	}

	a.vector, b.vector, c.vector = []float32{1, 0}, []float32{0, 1}, []float32{-1, 0}
	if got := similarity(a, b); got != 0 {
		t.Errorf("vectors take precedence over shared words: %.3f", got)
	}
	if got := similarity(a, c); got != 0 {
		t.Errorf("negative cosine clamps to zero: %.3f", got)
	}
	if got := similarity(a, a); got != 1 {
		t.Errorf("identical vectors = %.3f", got)
	}
}

func TestLengthPrior(t *testing.T) {
	if !(lengthPrior(40) < lengthPrior(120) && lengthPrior(120) < lengthPrior(600) && lengthPrior(600) > lengthPrior(3000)) {
		t.Errorf("length prior should favour paragraph-sized passages: %v %v %v %v",
			lengthPrior(40), lengthPrior(120), lengthPrior(600), lengthPrior(3000))
	}
}
