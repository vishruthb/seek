package retrieve

import (
	"context"
	"errors"
	"hash/fnv"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"seek/corpus"
	"seek/llm"
)

// hashEmbedder is a deterministic bag-of-words embedder: every word is
// hashed into one of dim buckets. Texts that share words get similar vectors.
type hashEmbedder struct {
	mu       sync.Mutex
	dim      int
	docTexts int
	queries  int
	err      error
	// blank returns a zero-length vector for texts containing this word.
	blank string
}

func (h *hashEmbedder) Name() string { return "fake/hash" }

func (h *hashEmbedder) Embed(_ context.Context, texts []string, kind llm.EmbedKind) ([][]float32, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.err != nil {
		return nil, h.err
	}
	if kind == llm.EmbedQuery {
		h.queries += len(texts)
	} else {
		h.docTexts += len(texts)
	}
	dim := h.dim
	if dim == 0 {
		dim = 64
	}
	out := make([][]float32, len(texts))
	for idx, text := range texts {
		if h.blank != "" && strings.Contains(text, h.blank) {
			out[idx] = nil
			continue
		}
		vec := make([]float32, dim)
		for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			if stopwords[word] {
				continue
			}
			hasher := fnv.New32a()
			hasher.Write([]byte(Stem(word)))
			vec[int(hasher.Sum32()%uint32(dim))]++
		}
		out[idx] = vec
	}
	return out, nil
}

func (h *hashEmbedder) counts() (docs, queries int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.docTexts, h.queries
}

func openStore(t *testing.T) *corpus.Store {
	t.Helper()
	store, err := corpus.Open(filepath.Join(t.TempDir(), "corpus.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

const (
	textAdopted  = "We adopted microservices with a small team of five engineers, mostly because the conference talks made it sound like the obvious way to build software in 2019."
	textPainful  = "The result was painful because every deploy needed coordination across twelve repositories, and the small team could not keep up with the operational work."
	textMonolith = "In hindsight a monolith would have served the team better for the first three years of the company."
	textAlice    = "For a small team microservices mostly add operational overhead, in my experience, because nobody has the time to run the platform they depend on."
	textBob1     = "We found the opposite: a small team can run microservices well when the platform underneath is fully managed by someone else."
	textBob2     = "It depends on how much of that platform you have to operate yourself, and on whether you are woken up when it breaks."
	textBread    = "Feed the sourdough starter twice a day and keep it somewhere warm until it has doubled in size and smells pleasantly sour."
	textBread2   = "A wetter dough gives a more open crumb, but it is harder to shape and needs a longer, gentler fermentation in the fridge."
)

// seed builds a small corpus: an article, a discussion thread, an unrelated
// article and a syndicated copy of one paragraph.
func seed(t *testing.T, store *corpus.Store) map[string]int64 {
	t.Helper()
	sourceID, err := store.EnsureSource(corpus.SourcePage, "https://example.com/", "Example")
	if err != nil {
		t.Fatal(err)
	}
	docs := []corpus.NewDocument{
		{
			URL: "https://example.com/leaving", Title: "Leaving microservices", Author: "Ada", Site: "example.com",
			Passages: []corpus.NewPassage{
				{Text: textAdopted, ParentOrdinal: -1},
				{Text: textPainful, ParentOrdinal: -1, Heading: "What went wrong"},
				{Text: textMonolith, ParentOrdinal: -1, Heading: "What went wrong"},
			},
		},
		{
			URL: "https://news.example.org/item?id=1", Kind: corpus.DocThread, Title: "Ask: microservices for small teams?", Site: "Example News",
			Passages: []corpus.NewPassage{
				{Text: textAlice, Kind: corpus.KindComment, Group: 1, ParentOrdinal: -1, Author: "alice", Permalink: "https://news.example.org/item?id=11"},
				{Text: textBob1, Kind: corpus.KindComment, Group: 2, ParentOrdinal: 0, Author: "bob", Permalink: "https://news.example.org/item?id=12"},
				{Text: textBob2, Kind: corpus.KindComment, Group: 2, ParentOrdinal: 0, Author: "bob", Permalink: "https://news.example.org/item?id=12"},
			},
		},
		{
			URL: "https://bakery.example.net/starter", Title: "Sourdough basics", Author: "Baker",
			Passages: []corpus.NewPassage{
				{Text: textBread, ParentOrdinal: -1},
				{Text: textBread2, ParentOrdinal: -1},
			},
		},
		{
			URL: "https://mirror.example.io/leaving-copy", Title: "Leaving microservices (syndicated)",
			Passages: []corpus.NewPassage{
				{Text: strings.ToUpper(textPainful[:1]) + textPainful[1:] + "  ", ParentOrdinal: -1},
				{Text: "This mirror republishes the article with permission from the original author, without any changes.", ParentOrdinal: -1},
			},
		},
	}
	ids := map[string]int64{}
	for _, doc := range docs {
		stored, err := store.UpsertDocument(sourceID, doc)
		if err != nil {
			t.Fatal(err)
		}
		ids[doc.URL] = stored.DocID
	}
	return ids
}

const question = "What breaks when a small team adopts microservices?"

func TestSearchLexicalOnly(t *testing.T) {
	store := openStore(t)
	seed(t, store)
	r := &Retriever{Store: store}

	result, err := r.Search(context.Background(), question, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Stats.Lexical == 0 || result.Stats.Semantic != 0 || result.Stats.Embedded != 0 {
		t.Errorf("stats = %+v", result.Stats)
	}
	if len(result.Candidates) == 0 || len(result.Evidence) == 0 {
		t.Fatalf("no results: %+v", result)
	}
	if !sort.SliceIsSorted(result.Candidates, func(i, j int) bool { return result.Candidates[i].Score > result.Candidates[j].Score }) {
		t.Error("candidates are not sorted by score")
	}

	painful := 0
	for _, cand := range result.Candidates {
		if strings.Contains(cand.Passage.Text, "sourdough") || strings.Contains(cand.Passage.Text, "crumb") {
			t.Errorf("unrelated passage retrieved: %q", cand.Passage.Text)
		}
		if strings.Contains(cand.Passage.Text, "twelve repositories") {
			painful++
		}
		if cand.LexRank == 0 || cand.SemRank != 0 {
			t.Errorf("lexical-only candidate ranks = %d/%d", cand.LexRank, cand.SemRank)
		}
		if cand.Doc == nil || cand.Doc.Title == "" {
			t.Errorf("candidate without its document: %+v", cand)
		}
	}
	if painful != 1 {
		t.Errorf("a syndicated copy should collapse into one candidate, got %d", painful)
	}

	top := result.Candidates[0]
	if !strings.Contains(top.Passage.Text, "microservices") || top.Coverage < 0.5 {
		t.Errorf("top candidate = %q (coverage %.2f)", top.Passage.Text, top.Coverage)
	}
	for _, weight := range result.Query.Weights {
		if weight != 1 {
			t.Errorf("a small corpus should weigh every term equally, got %v", result.Query.Weights)
		}
	}
}

func TestSearchNoMatches(t *testing.T) {
	store := openStore(t)
	seed(t, store)
	r := &Retriever{Store: store}

	for _, q := range []string{"", "what is the", "quantum chromodynamics lattice"} {
		result, err := r.Search(context.Background(), q, Options{})
		if err != nil {
			t.Fatalf("Search(%q): %v", q, err)
		}
		if len(result.Candidates) != 0 || len(result.Evidence) != 0 || result.Coverage.Sufficient {
			t.Errorf("Search(%q) = %d candidates, coverage %+v", q, len(result.Candidates), result.Coverage)
		}
	}
}

func TestSearchPerDocumentCap(t *testing.T) {
	store := openStore(t)
	sourceID, _ := store.EnsureSource(corpus.SourcePage, "https://example.com/", "Example")
	var passages []corpus.NewPassage
	for _, angle := range []string{"deploys", "testing", "hiring", "on-call", "tooling", "databases"} {
		passages = append(passages, corpus.NewPassage{
			Text:          "A small team that adopts microservices finds that " + angle + " get harder, because each service needs its own care and attention every single week.",
			ParentOrdinal: -1,
		})
	}
	if _, err := store.UpsertDocument(sourceID, corpus.NewDocument{URL: "https://example.com/one", Title: "One long article", Passages: passages}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertDocument(sourceID, corpus.NewDocument{URL: "https://example.com/two", Title: "Another voice", Passages: []corpus.NewPassage{
		{Text: "Our small team adopted microservices and what broke first was local development, which needed a dozen containers running at once.", ParentOrdinal: -1},
	}}); err != nil {
		t.Fatal(err)
	}

	r := &Retriever{Store: store}
	result, err := r.Search(context.Background(), question, Options{PerDoc: 2})
	if err != nil {
		t.Fatal(err)
	}
	perDoc := map[int64]int{}
	for _, ev := range result.Evidence {
		perDoc[ev.Doc.ID]++
	}
	if len(perDoc) != 2 {
		t.Fatalf("evidence should draw on both documents: %v", perDoc)
	}
	for doc, count := range perDoc {
		if count > 2 {
			t.Errorf("document %d contributes %d passages, cap is 2", doc, count)
		}
	}
	if len(result.Candidates) != 7 {
		t.Errorf("the cap applies to evidence, not candidates: got %d candidates", len(result.Candidates))
	}

	tight, err := r.Search(context.Background(), question, Options{PerDoc: 6, SelectK: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(tight.Evidence) != 3 {
		t.Errorf("SelectK 3 gave %d evidence passages", len(tight.Evidence))
	}
	small, err := r.Search(context.Background(), question, Options{PerDoc: 6, BudgetBytes: 300})
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, ev := range small.Evidence {
		total += len(ev.Passage.Text)
	}
	if total > 300 || len(small.Evidence) == 0 {
		t.Errorf("evidence of %d bytes in %d passages ignores the 300 byte budget", total, len(small.Evidence))
	}
}

func TestSearchWithEmbedderEmbedsOnDemand(t *testing.T) {
	store := openStore(t)
	seed(t, store)
	embedder := &hashEmbedder{}
	r := &Retriever{Store: store, Embedder: embedder}

	first, err := r.Search(context.Background(), question, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if first.Stats.SemanticErr != "" {
		t.Fatalf("semantic error: %s", first.Stats.SemanticErr)
	}
	if first.Stats.Embedded == 0 || first.Stats.Embedded != first.Stats.Lexical {
		t.Errorf("every lexical hit should be embedded on first sight: %+v", first.Stats)
	}
	if first.Stats.Corpus != first.Stats.Embedded || first.Stats.Semantic != first.Stats.Embedded {
		t.Errorf("fresh vectors should take part in the semantic pass at once: %+v", first.Stats)
	}
	docs, queries := embedder.counts()
	if docs != first.Stats.Embedded || queries != 1 {
		t.Errorf("embedder saw %d passages and %d queries", docs, queries)
	}
	stats, _ := store.Stats()
	if stats.Embedded["fake/hash"] != first.Stats.Embedded {
		t.Errorf("vectors were not stored: %+v", stats.Embedded)
	}

	top := first.Candidates[0]
	if top.SemRank == 0 || top.LexRank == 0 || top.Cosine <= 0 {
		t.Errorf("top candidate should be found both ways: %+v", top)
	}
	if !strings.Contains(top.Passage.Text, "microservices") {
		t.Errorf("top candidate = %q", top.Passage.Text)
	}

	second, err := r.Search(context.Background(), question, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if second.Stats.Embedded != 0 {
		t.Errorf("nothing should need embedding the second time: %+v", second.Stats)
	}
	if docsAfter, _ := embedder.counts(); docsAfter != docs {
		t.Errorf("passages were re-embedded: %d -> %d", docs, docsAfter)
	}
}

func TestSearchSurvivesEmbedderFailure(t *testing.T) {
	store := openStore(t)
	seed(t, store)
	r := &Retriever{Store: store, Embedder: &hashEmbedder{err: errors.New("model not found")}}

	result, err := r.Search(context.Background(), question, Options{})
	if err != nil {
		t.Fatalf("retrieval should degrade to lexical, got %v", err)
	}
	if result.Stats.SemanticErr != "model not found" {
		t.Errorf("semantic error = %q", result.Stats.SemanticErr)
	}
	if len(result.Evidence) == 0 || result.Stats.Semantic != 0 {
		t.Errorf("lexical results missing: %+v", result.Stats)
	}
	for _, cand := range result.Candidates {
		if cand.SemRank != 0 || cand.Cosine != 0 {
			t.Errorf("semantic signals set despite failure: %+v", cand)
		}
	}
}

func TestSearchCancelledDuringEmbedding(t *testing.T) {
	store := openStore(t)
	seed(t, store)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := &Retriever{Store: store, Embedder: &hashEmbedder{err: context.Canceled}}
	if _, err := r.Search(ctx, question, Options{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled search should report cancellation, got %v", err)
	}
}

func TestSearchIgnoresVectorsOfAnotherDimension(t *testing.T) {
	store := openStore(t)
	seed(t, store)
	ctx := context.Background()

	if _, err := Backfill(ctx, store, &hashEmbedder{dim: 16}, nil); err != nil {
		t.Fatal(err)
	}
	// Same model name, different dimension: as if the model was swapped.
	r := &Retriever{Store: store, Embedder: &hashEmbedder{dim: 32}}
	result, err := r.Search(ctx, question, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Stats.Semantic != 0 || len(result.Evidence) == 0 {
		t.Errorf("mismatched vectors should be skipped, lexical results kept: %+v", result.Stats)
	}
}

func TestBackfill(t *testing.T) {
	store := openStore(t)
	seed(t, store)
	embedder := &hashEmbedder{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	stats, _ := store.Stats()
	var progress []int
	done, err := Backfill(ctx, store, embedder, func(n int) { progress = append(progress, n) })
	if err != nil {
		t.Fatal(err)
	}
	if done != stats.Passages {
		t.Errorf("embedded %d of %d passages", done, stats.Passages)
	}
	if len(progress) == 0 || progress[len(progress)-1] != done {
		t.Errorf("progress = %v", progress)
	}
	after, _ := store.Stats()
	if after.Embedded["fake/hash"] != stats.Passages {
		t.Errorf("stored vectors = %v", after.Embedded)
	}

	again, err := Backfill(ctx, store, embedder, nil)
	if err != nil || again != 0 {
		t.Errorf("second backfill = %d, %v", again, err)
	}
	if n, err := Backfill(ctx, store, nil, nil); n != 0 || err != nil {
		t.Errorf("nil embedder = %d, %v", n, err)
	}
}

func TestBackfillStopsOnErrorAndCancel(t *testing.T) {
	store := openStore(t)
	seed(t, store)

	if _, err := Backfill(context.Background(), store, &hashEmbedder{err: errors.New("rate limited")}, nil); err == nil || err.Error() != "rate limited" {
		t.Errorf("embedder error should surface, got %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Backfill(ctx, store, &hashEmbedder{}, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled backfill = %v", err)
	}
}

func TestBackfillStoresDegenerateVectors(t *testing.T) {
	store := openStore(t)
	sourceID, _ := store.EnsureSource(corpus.SourcePage, "https://example.com/", "Example")
	// The stopword-only passage hashes to an all-zero vector.
	if _, err := store.UpsertDocument(sourceID, corpus.NewDocument{URL: "https://example.com/z", Title: "", Passages: []corpus.NewPassage{
		{Text: "It is what it is, and that is that.", ParentOrdinal: -1},
		{Text: "Microservices need a platform team.", ParentOrdinal: -1},
	}}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done, err := Backfill(ctx, store, &hashEmbedder{}, nil)
	if err != nil {
		t.Fatalf("a zero vector must not stall the backfill: %v", err)
	}
	if done != 2 {
		t.Errorf("done = %d", done)
	}
	missing, _ := store.MissingEmbeddings("fake/hash", nil, 10)
	if len(missing) != 0 {
		t.Errorf("degenerate passage left without a vector, so it would be retried forever: %+v", missing)
	}
}

func TestBackfillTerminatesWhenEmbedderReturnsEmptyVector(t *testing.T) {
	store := openStore(t)
	seed(t, store)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, err := Backfill(ctx, store, &hashEmbedder{blank: "sourdough"}, nil); err != nil {
		t.Fatalf("backfill did not terminate on its own: %v", err)
	}
}

func TestWithContextRespectsThreadStructure(t *testing.T) {
	store := openStore(t)
	ids := seed(t, store)
	r := &Retriever{Store: store}

	article, err := store.DocumentPassages(ids["https://example.com/leaving"])
	if err != nil || len(article) != 3 {
		t.Fatalf("article passages: %v %v", article, err)
	}
	thread, err := store.DocumentPassages(ids["https://news.example.org/item?id=1"])
	if err != nil || len(thread) != 3 {
		t.Fatalf("thread passages: %v %v", thread, err)
	}

	evidence := r.withContext([]Candidate{
		{Passage: article[1]}, {Passage: article[0]}, {Passage: article[2]},
		{Passage: thread[0]}, {Passage: thread[1]}, {Passage: thread[2]},
	})
	if len(evidence) != 6 {
		t.Fatalf("evidence = %d", len(evidence))
	}

	middle, first, last := evidence[0], evidence[1], evidence[2]
	if middle.Prev == nil || middle.Prev.Text != textAdopted || middle.Next == nil || middle.Next.Text != textMonolith {
		t.Errorf("middle paragraph context = %+v / %+v", middle.Prev, middle.Next)
	}
	if first.Prev != nil || first.Next == nil || first.Next.Text != textPainful {
		t.Errorf("first paragraph context = %+v / %+v", first.Prev, first.Next)
	}
	if last.Next != nil || last.Prev == nil {
		t.Errorf("last paragraph context = %+v / %+v", last.Prev, last.Next)
	}
	if middle.Parent != nil {
		t.Errorf("article paragraphs have no parent: %+v", middle.Parent)
	}

	alice, bob1, bob2 := evidence[3], evidence[4], evidence[5]
	if alice.Prev != nil || alice.Next != nil || alice.Parent != nil {
		t.Errorf("neighbouring comments by other people are not context: %+v", alice)
	}
	if bob1.Parent == nil || bob1.Parent.Text != textAlice {
		t.Errorf("a reply's parent is the comment it answers: %+v", bob1.Parent)
	}
	if bob1.Prev != nil || bob1.Next == nil || bob1.Next.Text != textBob2 {
		t.Errorf("context should stay within one comment: prev=%+v next=%+v", bob1.Prev, bob1.Next)
	}
	if bob2.Prev == nil || bob2.Prev.Text != textBob1 || bob2.Next != nil || bob2.Parent == nil {
		t.Errorf("second paragraph of the reply: %+v", bob2)
	}
}
