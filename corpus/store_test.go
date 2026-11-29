package corpus

import (
	"path/filepath"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "corpus.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func sampleDoc(url string, texts ...string) NewDocument {
	doc := NewDocument{URL: url, Title: "Notes on " + url, Author: "Ada", Site: "example.com"}
	for _, text := range texts {
		doc.Passages = append(doc.Passages, NewPassage{Text: text, ParentOrdinal: -1})
	}
	return doc
}

func TestUpsertDocumentVersions(t *testing.T) {
	store := openTestStore(t)
	src, err := store.EnsureSource(SourcePage, "https://example.com/a", "A")
	if err != nil {
		t.Fatal(err)
	}

	first, err := store.UpsertDocument(src, sampleDoc("https://example.com/a", "Alpha beta. Gamma delta.", "", "Second paragraph."))
	if err != nil {
		t.Fatal(err)
	}
	if !first.Created || first.Version != 1 || first.Passages != 2 {
		t.Fatalf("unexpected first result: %+v", first)
	}

	same, err := store.UpsertDocument(src, sampleDoc("https://example.com/a", "Alpha beta. Gamma delta.", "Second paragraph."))
	if err != nil {
		t.Fatal(err)
	}
	if same.Changed || same.Version != 1 || same.Passages != 2 {
		t.Fatalf("unchanged content should not bump version: %+v", same)
	}

	changed, err := store.UpsertDocument(src, sampleDoc("https://example.com/a", "Alpha beta rewritten."))
	if err != nil {
		t.Fatal(err)
	}
	if !changed.Changed || changed.Created || changed.Version != 2 {
		t.Fatalf("changed content should bump version: %+v", changed)
	}

	hits, err := store.SearchLexical(`"gamma"`, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("stale passage still indexed: %+v", hits)
	}
	hits, err = store.SearchLexical(`"rewritten"`, 10)
	if err != nil || len(hits) != 1 {
		t.Fatalf("new passage not indexed: %+v %v", hits, err)
	}

	passage, err := store.Passage(hits[0].PassageID)
	if err != nil {
		t.Fatal(err)
	}
	if got := passage.Sentence(0); got != "Alpha beta rewritten." {
		t.Fatalf("sentence = %q", got)
	}
}

func TestEmbeddingsLifecycle(t *testing.T) {
	store := openTestStore(t)
	src, _ := store.EnsureSource(SourcePage, "https://example.com/b", "B")
	res, err := store.UpsertDocument(src, sampleDoc("https://example.com/b", "One.", "Two.", "Three."))
	if err != nil {
		t.Fatal(err)
	}
	passages, err := store.DocumentPassages(res.DocID)
	if err != nil || len(passages) != 3 {
		t.Fatalf("passages: %v %v", passages, err)
	}

	missing, err := store.MissingEmbeddings("m", nil, 10)
	if err != nil || len(missing) != 3 {
		t.Fatalf("missing = %d, %v", len(missing), err)
	}
	if err := store.PutEmbeddings("m", map[int64][]float32{
		passages[0].ID: {3, 4},
		passages[1].ID: {0, 2},
		999999:         {1, 0}, // passage vanished while embedding
	}); err != nil {
		t.Fatal(err)
	}

	set, err := store.Vectors("m")
	if err != nil {
		t.Fatal(err)
	}
	if set.Len() != 2 || set.Dim != 2 {
		t.Fatalf("vector set = %d x %d", set.Len(), set.Dim)
	}
	if vec := set.Get(passages[0].ID); vec[0] < 0.59 || vec[0] > 0.61 || vec[1] < 0.79 || vec[1] > 0.81 {
		t.Fatalf("vector not normalised: %v", vec)
	}

	missing, _ = store.MissingEmbeddings("m", []int64{passages[1].ID, passages[2].ID}, 10)
	if len(missing) != 1 || missing[0].PassageID != passages[2].ID {
		t.Fatalf("missing after put = %+v", missing)
	}

	if _, err := store.RemoveSource("https://example.com/b"); err != nil {
		t.Fatal(err)
	}
	set, _ = store.Vectors("m")
	if set.Len() != 0 {
		t.Fatalf("vectors should cascade on removal, got %d", set.Len())
	}
	stats, _ := store.Stats()
	if stats.Documents != 0 || stats.Passages != 0 {
		t.Fatalf("stats after removal: %+v", stats)
	}
	if hits, _ := store.SearchLexical(`"one"`, 5); len(hits) != 0 {
		t.Fatalf("fts rows survived removal: %+v", hits)
	}
}

func TestDiscoveredDocumentsAreAdopted(t *testing.T) {
	store := openTestStore(t)
	web, err := store.DiscoveredSource()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertDocument(web, sampleDoc("https://example.com/post", "Body text here.")); err != nil {
		t.Fatal(err)
	}
	feed, _ := store.EnsureSource(SourceFeed, "https://example.com/feed.xml", "Feed")
	if _, err := store.UpsertDocument(feed, sampleDoc("https://example.com/post", "Body text here.")); err != nil {
		t.Fatal(err)
	}
	sources, err := store.Sources()
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range sources {
		if src.Kind == SourceFeed && src.Documents != 1 {
			t.Fatalf("feed should own the document: %+v", src)
		}
		if src.Kind == SourceWeb && src.Documents != 0 {
			t.Fatalf("discovered source should have given it up: %+v", src)
		}
	}
}

func TestThreadParentRemap(t *testing.T) {
	store := openTestStore(t)
	src, _ := store.DiscoveredSource()
	doc := NewDocument{URL: "https://example.com/thread", Kind: DocThread, Title: "Thread", Passages: []NewPassage{
		{Text: "Top comment.", Kind: KindComment, Group: 1, ParentOrdinal: -1},
		{Text: "   ", Kind: KindComment, Group: 2, ParentOrdinal: 0},
		{Text: "Reply to top.", Kind: KindComment, Group: 3, ParentOrdinal: 0},
		{Text: "Reply to the blank one.", Kind: KindComment, Group: 4, ParentOrdinal: 1},
	}}
	res, err := store.UpsertDocument(src, doc)
	if err != nil {
		t.Fatal(err)
	}
	passages, _ := store.DocumentPassages(res.DocID)
	if len(passages) != 3 {
		t.Fatalf("want 3 passages, got %d", len(passages))
	}
	if passages[1].ParentOrdinal != 0 || passages[2].ParentOrdinal != -1 {
		t.Fatalf("parent ordinals = %d, %d", passages[1].ParentOrdinal, passages[2].ParentOrdinal)
	}
}
