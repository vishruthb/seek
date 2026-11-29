package retrieve

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"

	"seek/corpus"
	"seek/llm"
)

const (
	rrfK         = 60.0
	mmrLambda    = 0.75
	contextBytes = 320
)

type Options struct {
	LexicalK    int // lexical candidates
	SemanticK   int // semantic candidates
	RerankK     int // fused candidates that get reranked
	SelectK     int // passages in the evidence pack
	PerDoc      int // max evidence passages from one document
	BudgetBytes int // max total evidence text
}

func (o Options) withDefaults() Options {
	if o.LexicalK <= 0 {
		o.LexicalK = 100
	}
	if o.SemanticK <= 0 {
		o.SemanticK = 100
	}
	if o.RerankK <= 0 {
		o.RerankK = 40
	}
	if o.SelectK <= 0 {
		o.SelectK = 10
	}
	if o.PerDoc <= 0 {
		o.PerDoc = 3
	}
	if o.BudgetBytes <= 0 {
		o.BudgetBytes = 9000
	}
	return o
}

// Candidate is a passage that survived fusion, with the signals that ranked it.
type Candidate struct {
	Passage  *corpus.Passage
	Doc      *corpus.Document
	LexRank  int // 1-based; 0 when absent from the lexical list
	SemRank  int // 1-based; 0 when absent from the semantic list
	Cosine   float64
	Coverage float64 // share of the question's content words present
	Score    float64

	fused  float64 // reciprocal-rank fusion score, scaled to 0..1
	vector []float32
	stems  map[string]bool
}

// Evidence is a selected passage together with the context a reader (or an
// editor model) needs to interpret it correctly.
type Evidence struct {
	Candidate
	Prev   *corpus.Passage
	Next   *corpus.Passage
	Parent *corpus.Passage
}

type Stats struct {
	Lexical     int    `json:"lexical"`
	Semantic    int    `json:"semantic"`
	Embedded    int    `json:"embedded_now"`
	Corpus      int    `json:"corpus_vectors"`
	LexicalMs   int64  `json:"lexical_ms"`
	SemanticMs  int64  `json:"semantic_ms"`
	TotalMs     int64  `json:"total_ms"`
	SemanticErr string `json:"semantic_error,omitempty"`
}

// Coverage summarises whether the local corpus looks able to answer.
type Coverage struct {
	Strong     int  `json:"strong"`    // candidates that mention most of the question's terms
	Documents  int  `json:"documents"` // distinct documents among them
	Sufficient bool `json:"sufficient"`
}

type Result struct {
	Query      Query
	Candidates []Candidate
	Evidence   []Evidence
	Coverage   Coverage
	Stats      Stats
}

type Retriever struct {
	Store    *corpus.Store
	Embedder llm.Embedder // nil means lexical-only
}

// EmbedText is the text a passage is embedded as: the passage plus the title
// and section it sits under, so short passages keep their topic.
func EmbedText(title, heading, text string) string {
	var b strings.Builder
	if title = strings.TrimSpace(title); title != "" {
		b.WriteString(title)
		if heading = strings.TrimSpace(heading); heading != "" {
			b.WriteString(" — ")
			b.WriteString(heading)
		}
		b.WriteString("\n")
	}
	b.WriteString(text)
	return b.String()
}

func (r *Retriever) Search(ctx context.Context, question string, opts Options) (*Result, error) {
	opts = opts.withDefaults()
	started := time.Now()
	result := &Result{Query: ParseQuery(question)}
	r.weighTerms(&result.Query)

	// Lexical search is a few milliseconds and tells us which passages need
	// a vector before the semantic pass can see them.
	lexStart := time.Now()
	lexHits, err := r.Store.SearchLexical(result.Query.MatchExpr(), opts.LexicalK)
	if err != nil {
		return nil, err
	}
	result.Stats.LexicalMs = time.Since(lexStart).Milliseconds()
	result.Stats.Lexical = len(lexHits)

	var (
		queryVec []float32
		vectors  *corpus.VectorSet
		semIDs   []int64
		semCos   []float64
	)
	if r.Embedder != nil && result.Query.Text != "" {
		start := time.Now()
		lexIDs := make([]int64, len(lexHits))
		for idx, hit := range lexHits {
			lexIDs[idx] = hit.PassageID
		}
		// Freshly read pages have no vectors yet. Embedding the lexical
		// hits now (one batch, alongside the query) lets them take part in
		// semantic ranking immediately; the rest are filled in later.
		embedded := make(chan int, 1)
		go func() { embedded <- r.embedMissing(ctx, lexIDs) }()
		embeddedQuery, embedErr := r.Embedder.Embed(ctx, []string{result.Query.Text}, llm.EmbedQuery)
		result.Stats.Embedded = <-embedded

		if embedErr == nil && len(embeddedQuery) == 1 {
			queryVec = corpus.Normalize(embeddedQuery[0])
		}
		if queryVec != nil {
			vectors, semIDs, semCos, embedErr = r.semantic(queryVec, opts.SemanticK)
		}
		if embedErr != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			// Retrieval degrades to lexical-only rather than failing.
			result.Stats.SemanticErr = embedErr.Error()
			queryVec = nil
		}
		result.Stats.SemanticMs = time.Since(start).Milliseconds()
		result.Stats.Corpus = vectors.Len()
	}
	result.Stats.Semantic = len(semIDs)
	// Reciprocal rank fusion.
	type fused struct {
		id               int64
		lexRank, semRank int
		cosine, rrf      float64
	}
	byID := map[int64]*fused{}
	order := []int64{}
	entry := func(id int64) *fused {
		item := byID[id]
		if item == nil {
			item = &fused{id: id}
			byID[id] = item
			order = append(order, id)
		}
		return item
	}
	for idx, hit := range lexHits {
		item := entry(hit.PassageID)
		item.lexRank = idx + 1
		item.rrf += 1 / (rrfK + float64(idx+1))
	}
	for idx, id := range semIDs {
		item := entry(id)
		item.semRank = idx + 1
		item.cosine = semCos[idx]
		item.rrf += 1 / (rrfK + float64(idx+1))
	}
	if len(order) == 0 {
		result.Stats.TotalMs = time.Since(started).Milliseconds()
		return result, nil
	}
	sort.SliceStable(order, func(i, j int) bool { return byID[order[i]].rrf > byID[order[j]].rrf })
	if len(order) > opts.RerankK {
		order = order[:opts.RerankK]
	}

	passages, err := r.Store.Passages(order)
	if err != nil {
		return nil, err
	}
	docIDs := make([]int64, 0, len(passages))
	seenDoc := map[int64]bool{}
	for _, passage := range passages {
		if !seenDoc[passage.DocID] {
			seenDoc[passage.DocID] = true
			docIDs = append(docIDs, passage.DocID)
		}
	}
	docs, err := r.Store.Documents(docIDs)
	if err != nil {
		return nil, err
	}

	maxRRF := byID[order[0]].rrf
	seenText := map[string]bool{}
	for _, id := range order {
		passage := passages[id]
		if passage == nil || docs[passage.DocID] == nil || seenText[passage.TextHash] {
			continue
		}
		seenText[passage.TextHash] = true
		item := byID[id]
		cand := Candidate{
			Passage: passage,
			Doc:     docs[passage.DocID],
			LexRank: item.lexRank,
			SemRank: item.semRank,
			Cosine:  item.cosine,
			stems:   StemSet(passage.Text),
		}
		if queryVec != nil {
			cand.vector = vectors.Get(id)
			if cand.vector != nil && cand.SemRank == 0 {
				cand.Cosine = dot(queryVec, cand.vector)
			}
		}
		cand.Coverage = coverage(result.Query, cand)
		cand.fused = item.rrf / maxRRF
		result.Candidates = append(result.Candidates, cand)
	}
	scoreAll(result.Candidates)
	sort.SliceStable(result.Candidates, func(i, j int) bool { return result.Candidates[i].Score > result.Candidates[j].Score })

	result.Coverage = assessCoverage(result.Query, result.Candidates)
	result.Evidence = r.withContext(selectDiverse(result.Candidates, opts))
	result.Stats.TotalMs = time.Since(started).Milliseconds()
	return result, nil
}

// weighTerms assigns each query term an inverse-document-frequency weight.
// Small corpora give unreliable counts, so there every term weighs the same.
func (r *Retriever) weighTerms(q *Query) {
	q.Weights = make([]float64, len(q.Terms))
	for idx := range q.Weights {
		q.Weights[idx] = 1
	}
	freq, total, err := r.Store.TermFrequency(q.Terms)
	if err != nil || total < 200 {
		return
	}
	for idx, term := range q.Terms {
		df := float64(freq[term])
		q.Weights[idx] = math.Log(1 + (float64(total)-df+0.5)/(df+0.5))
	}
}

func (r *Retriever) semantic(queryVec []float32, k int) (*corpus.VectorSet, []int64, []float64, error) {
	vectors, err := r.Store.Vectors(r.Embedder.Name())
	if err != nil {
		return nil, nil, nil, err
	}
	if vectors.Len() == 0 || vectors.Dim != len(queryVec) {
		return vectors, nil, nil, nil
	}

	scores := make([]float64, vectors.Len())
	index := make([]int, vectors.Len())
	for idx := range scores {
		scores[idx] = dot(queryVec, vectors.At(idx))
		index[idx] = idx
	}
	sort.Slice(index, func(i, j int) bool { return scores[index[i]] > scores[index[j]] })
	if len(index) > k {
		index = index[:k]
	}
	ids := make([]int64, len(index))
	cos := make([]float64, len(index))
	for pos, idx := range index {
		ids[pos] = vectors.IDs[idx]
		cos[pos] = scores[idx]
	}
	return vectors, ids, cos, nil
}

// embedMissing gives vectors to the listed passages that lack one and
// returns how many were embedded. Failures are silent: semantic ranking
// simply sees fewer passages.
func (r *Retriever) embedMissing(ctx context.Context, ids []int64) int {
	missing, err := r.Store.MissingEmbeddings(r.Embedder.Name(), ids, 0)
	if err != nil || len(missing) == 0 {
		return 0
	}
	texts := make([]string, len(missing))
	for idx, pending := range missing {
		texts[idx] = EmbedText(pending.Title, pending.Heading, pending.Text)
	}
	embedded, err := r.Embedder.Embed(ctx, texts, llm.EmbedDocument)
	if err != nil || len(embedded) != len(missing) {
		return 0
	}
	fresh := make(map[int64][]float32, len(missing))
	for idx, pending := range missing {
		if vec := storable(embedded[idx]); vec != nil {
			fresh[pending.PassageID] = vec
		}
	}
	if err := r.Store.PutEmbeddings(r.Embedder.Name(), fresh); err != nil {
		return 0
	}
	return len(fresh)
}

// Backfill embeds every passage that has no vector yet. It is the "expensive
// work before the question" step and is safe to interrupt and resume. It
// returns how many vectors were stored.
func Backfill(ctx context.Context, store *corpus.Store, embedder llm.Embedder, progress func(done int)) (int, error) {
	if embedder == nil {
		return 0, nil
	}
	done := 0
	attempted := map[int64]bool{}
	for {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		missing, err := store.MissingEmbeddings(embedder.Name(), nil, 128)
		if err != nil {
			return done, err
		}
		// A passage the backend cannot embed stays missing. Once a round
		// offers nothing that has not been tried, there is no progress left
		// to make.
		fresh := 0
		for _, pending := range missing {
			if !attempted[pending.PassageID] {
				attempted[pending.PassageID] = true
				fresh++
			}
		}
		if fresh == 0 {
			return done, nil
		}

		texts := make([]string, len(missing))
		for idx, pending := range missing {
			texts[idx] = EmbedText(pending.Title, pending.Heading, pending.Text)
		}
		embedded, err := embedder.Embed(ctx, texts, llm.EmbedDocument)
		if err != nil {
			return done, err
		}
		vectors := make(map[int64][]float32, len(missing))
		for idx, pending := range missing {
			if idx < len(embedded) {
				if vec := storable(embedded[idx]); vec != nil {
					vectors[pending.PassageID] = vec
				}
			}
		}
		if err := store.PutEmbeddings(embedder.Name(), vectors); err != nil {
			return done, err
		}
		done += len(vectors)
		if progress != nil {
			progress(done)
		}
	}
}

// storable returns a vector that can be stored for a passage. A zero or NaN
// vector (text with nothing to embed) becomes a unit axis: it matches no
// query, and having it stored keeps the passage from being embedded again
// on every run. An empty vector cannot be stored at all.
func storable(vec []float32) []float32 {
	if len(vec) == 0 {
		return nil
	}
	if corpus.Normalize(vec) != nil {
		return vec
	}
	axis := make([]float32, len(vec))
	axis[0] = 1
	return axis
}

func (r *Retriever) withContext(selected []Candidate) []Evidence {
	out := make([]Evidence, 0, len(selected))
	for _, cand := range selected {
		ev := Evidence{Candidate: cand}
		p := cand.Passage
		if prev, err := r.Store.PassageAt(p.DocID, p.Ordinal-1); err == nil && prev != nil && prev.Group == p.Group {
			ev.Prev = prev
		}
		if next, err := r.Store.PassageAt(p.DocID, p.Ordinal+1); err == nil && next != nil && next.Group == p.Group {
			ev.Next = next
		}
		if p.ParentOrdinal >= 0 {
			if parent, err := r.Store.PassageAt(p.DocID, p.ParentOrdinal); err == nil {
				ev.Parent = parent
			}
		}
		out = append(out, ev)
	}
	return out
}

// ContextSnippet trims neighbouring text to a short lead-in or follow-on.
func ContextSnippet(p *corpus.Passage, fromEnd bool) string {
	if p == nil {
		return ""
	}
	text := strings.Join(strings.Fields(p.Text), " ")
	if len(text) <= contextBytes {
		return text
	}
	if fromEnd {
		cut := len(text) - contextBytes
		for cut < len(text) && text[cut]&0xC0 == 0x80 {
			cut++
		}
		if space := strings.IndexByte(text[cut:], ' '); space >= 0 {
			cut += space + 1
		}
		return "… " + text[cut:]
	}
	cut := contextBytes
	for cut > 0 && text[cut]&0xC0 == 0x80 {
		cut--
	}
	if space := strings.LastIndexByte(text[:cut], ' '); space > 0 {
		cut = space
	}
	return text[:cut] + " …"
}

func dot(a, b []float32) float64 {
	if len(a) != len(b) {
		return 0
	}
	var sum float32
	for idx := range a {
		sum += a[idx] * b[idx]
	}
	return float64(sum)
}
