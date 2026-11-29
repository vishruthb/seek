package retrieve

import (
	"strings"

	"seek/corpus"
)

// explanatoryMarkers are phrases that tend to appear where someone is giving
// a reason, a condition, an example or first-hand experience, as opposed to
// merely mentioning the topic.
var explanatoryMarkers = []string{
	"because", "the reason", "which means", "as a result", "therefore", "this is why", "that's why",
	"turns out", "turned out", "we found", "we learned", "i learned", "in practice", "in my experience",
	"in our experience", "the problem", "the trouble", "trade-off", "tradeoff", "however", "unless",
	"when you", "if you", "for example", "e.g.", "for instance", "instead", "the hard part",
	"the downside", "the upside", "ended up", "we had to", "it depends", "works well", "doesn't work",
	"didn't work", "failed", "lesson", "so that", "in order to", "the cost", "at the cost", "only when",
	"as long as", "in hindsight", "what happened", "the catch",
}

const (
	// strongCoverage is the weighted share of a question's terms a passage
	// must mention to count as clearly on topic.
	strongCoverage = 0.5
	// evidenceFloor drops candidates scoring far below the best one, so a
	// thin corpus yields a short pack instead of a padded one.
	evidenceFloor = 0.62
	minEvidence   = 4
)

var boilerplateMarkers = []string{
	"subscribe", "newsletter", "all rights reserved", "sign up", "follow me on", "share this",
	"cookie", "privacy policy", "click here", "terms of service",
}

func coverage(q Query, cand Candidate) float64 {
	if len(q.Stems) == 0 {
		return 0
	}
	var (
		context        map[string]bool
		matched, total float64
	)
	for idx, stem := range q.Stems {
		weight := 1.0
		if idx < len(q.Weights) {
			weight = q.Weights[idx]
		}
		total += weight
		if cand.stems[stem] {
			matched += weight
			continue
		}
		if context == nil {
			context = StemSet(cand.Doc.Title + " " + cand.Passage.Heading)
		}
		// A term that only appears in the title or section heading still
		// says the passage is on topic, but less strongly.
		if context[stem] {
			matched += 0.5 * weight
		}
	}
	if total == 0 {
		return 0
	}
	return matched / total
}

// scoreAll turns retrieval signals into one usefulness score per candidate.
// Topical match (fusion, cosine, coverage) dominates; the remaining weight
// rewards passages that look like explanations a reader could stand on.
func scoreAll(cands []Candidate) {
	minCos, maxCos, withVectors := 1.0, -1.0, 0
	for _, cand := range cands {
		if cand.vector == nil {
			continue
		}
		withVectors++
		minCos = min(minCos, cand.Cosine)
		maxCos = max(maxCos, cand.Cosine)
	}

	for idx := range cands {
		cand := &cands[idx]
		text := strings.ToLower(cand.Passage.Text)

		var topical float64
		if withVectors >= 2 && maxCos > minCos {
			cosNorm := 0.0
			if cand.vector != nil {
				cosNorm = (cand.Cosine - minCos) / (maxCos - minCos)
			}
			topical = 0.38*cand.fused + 0.22*cosNorm + 0.20*cand.Coverage
		} else {
			topical = 0.52*cand.fused + 0.28*cand.Coverage
		}

		explain := 0.0
		for _, marker := range explanatoryMarkers {
			if strings.Contains(text, marker) {
				explain++
			}
		}
		explain = min(explain/3, 1)

		experience := 0.0
		padded := " " + text + " "
		for _, marker := range []string{" we ", " i ", " our ", " my ", " i've ", " we've ", " i'm "} {
			if strings.Contains(padded, marker) {
				experience = 1
				break
			}
		}

		score := topical + 0.12*explain + 0.04*experience + 0.04*lengthPrior(len(cand.Passage.Text))

		switch cand.Passage.Kind {
		case corpus.KindCode, corpus.KindTable:
			score *= 0.7
		case corpus.KindList:
			score *= 0.9
		}
		for _, marker := range boilerplateMarkers {
			if strings.Contains(text, marker) {
				score *= 0.5
				break
			}
		}
		// A passage that only asks the question does not answer it.
		if len(text) < 240 && strings.HasSuffix(strings.TrimSpace(text), "?") {
			score *= 0.6
		}
		cand.Score = score
	}
}

func lengthPrior(n int) float64 {
	switch {
	case n < 80:
		return 0.1
	case n < 160:
		return 0.5
	case n <= 1400:
		return 1
	default:
		return 0.8
	}
}

// assessCoverage is a cheap first read on whether the local corpus holds
// on-topic material at all. It deliberately ignores term weights: it asks
// "do several passages from different places talk about this", not "which
// passage is best". The editor's own verdict is the finer test.
func assessCoverage(q Query, cands []Candidate) Coverage {
	var report Coverage
	docs := map[int64]bool{}
	for _, cand := range cands {
		if len(cand.Passage.Text) < 120 || len(q.Stems) == 0 {
			continue
		}
		matched := 0
		for _, stem := range q.Stems {
			if cand.stems[stem] {
				matched++
			}
		}
		if float64(matched)/float64(len(q.Stems)) >= strongCoverage {
			report.Strong++
			docs[cand.Doc.ID] = true
		}
	}
	report.Documents = len(docs)
	report.Sufficient = report.Strong >= 3 && report.Documents >= 2
	return report
}

// selectDiverse picks the evidence pack with maximal marginal relevance: each
// pick balances usefulness against similarity to what is already chosen, with
// a per-document cap so the pack carries several voices.
func selectDiverse(cands []Candidate, opts Options) []Candidate {
	var (
		selected []Candidate
		perDoc   = map[int64]int{}
		used     = make([]bool, len(cands))
		budget   = opts.BudgetBytes
	)
	floor := 0.0
	if len(cands) > 0 {
		floor = cands[0].Score * evidenceFloor
	}
	for len(selected) < opts.SelectK {
		best, bestValue := -1, 0.0
		for idx, cand := range cands {
			if used[idx] || perDoc[cand.Doc.ID] >= opts.PerDoc || len(cand.Passage.Text) > budget {
				continue
			}
			if cand.Score < floor && len(selected) >= minEvidence {
				continue
			}
			redundancy := 0.0
			for _, chosen := range selected {
				redundancy = max(redundancy, similarity(cand, chosen))
			}
			value := mmrLambda*cand.Score - (1-mmrLambda)*redundancy
			if best < 0 || value > bestValue {
				best, bestValue = idx, value
			}
		}
		if best < 0 {
			break
		}
		used[best] = true
		perDoc[cands[best].Doc.ID]++
		budget -= len(cands[best].Passage.Text)
		selected = append(selected, cands[best])
	}
	return selected
}

func similarity(a, b Candidate) float64 {
	if a.vector != nil && b.vector != nil && len(a.vector) == len(b.vector) {
		return max(dot(a.vector, b.vector), 0)
	}
	if len(a.stems) == 0 || len(b.stems) == 0 {
		return 0
	}
	small, large := a.stems, b.stems
	if len(small) > len(large) {
		small, large = large, small
	}
	shared := 0
	for stem := range small {
		if large[stem] {
			shared++
		}
	}
	return float64(shared) / float64(len(a.stems)+len(b.stems)-shared)
}
