package corpus

import (
	"testing"
	"time"
)

func TestTermFrequency(t *testing.T) {
	store := openTestStore(t)
	src, _ := store.EnsureSource(SourcePage, "https://example.com/tf", "TF")
	if _, err := store.UpsertDocument(src, sampleDoc("https://example.com/tf",
		"Microservices need a platform team.",
		"A small team rarely has one.",
		"The team said so.",
	)); err != nil {
		t.Fatal(err)
	}

	freq, total, err := store.TermFrequency([]string{"team", "teams", "microservices", "absent", `we"ird`})
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 {
		t.Errorf("total passages = %d", total)
	}
	if freq["team"] != 3 || freq["microservices"] != 1 || freq["absent"] != 0 {
		t.Errorf("frequencies = %v", freq)
	}
	// The index stems, so an inflected form counts the same passages.
	if freq["teams"] != freq["team"] {
		t.Errorf("stemmed lookup: teams=%d team=%d", freq["teams"], freq["team"])
	}
	if _, ok := freq[`we"ird`]; !ok {
		t.Error("a term with a quote in it must not break the query")
	}

	empty, total, err := store.TermFrequency(nil)
	if err != nil || len(empty) != 0 || total != 3 {
		t.Errorf("no terms: %v %d %v", empty, total, err)
	}
}

func TestDiscoveriesAreRememberedWithinTheWindow(t *testing.T) {
	store := openTestStore(t)
	if past, err := store.RecentDiscoveries(time.Now().Add(-time.Hour)); err != nil || len(past) != 0 {
		t.Fatalf("fresh store: %v %v", past, err)
	}

	if err := store.RecordDiscovery("what breaks?", []string{"break", "team"}); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordDiscovery("second question", []string{"cache", "invalidation"}); err != nil {
		t.Fatal(err)
	}

	recent, err := store.RecentDiscoveries(time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 2 {
		t.Fatalf("recent = %v", recent)
	}
	if recent[0][0] != "cache" || recent[1][0] != "break" || len(recent[1]) != 2 {
		t.Errorf("discoveries should come back newest first with their stems: %v", recent)
	}

	later, err := store.RecentDiscoveries(time.Now().Add(time.Hour))
	if err != nil || len(later) != 0 {
		t.Errorf("nothing was discovered after the cut-off: %v %v", later, err)
	}
}

func TestDocumentMetadataRoundTrip(t *testing.T) {
	store := openTestStore(t)
	src, _ := store.EnsureSource(SourcePage, "https://example.com/meta", "Meta")
	published := time.Date(2020, 5, 6, 7, 8, 9, 0, time.UTC)
	doc := NewDocument{
		URL: "https://example.com/meta", Kind: DocThread, Title: "A question", Author: "asker", Site: "Example Q&A",
		License: "CC BY-SA 4.0", PublishedAt: published,
		Passages: []NewPassage{
			{Text: "How does it work?", Kind: KindQuestion, Group: 7, ParentOrdinal: -1, Author: "asker", Permalink: "https://example.com/q/7"},
			{Text: "It works like this. Then it stops.", Kind: KindAnswer, Group: 8, ParentOrdinal: 0, Author: "answerer", Permalink: "https://example.com/a/8", Heading: "ignored"},
		},
	}
	stored, err := store.UpsertDocument(src, doc)
	if err != nil {
		t.Fatal(err)
	}

	docs, err := store.Documents([]int64{stored.DocID, 424242})
	if err != nil {
		t.Fatal(err)
	}
	got := docs[stored.DocID]
	if len(docs) != 1 || got == nil {
		t.Fatalf("documents = %v", docs)
	}
	if got.Kind != DocThread || got.Title != "A question" || got.Author != "asker" || got.Site != "Example Q&A" || got.License != "CC BY-SA 4.0" || got.Version != 1 || got.SourceID != src {
		t.Errorf("document = %+v", got)
	}
	if !got.PublishedAt.Equal(published) || got.FetchedAt.IsZero() || got.ContentHash == "" {
		t.Errorf("dates/hash = %v %v %q", got.PublishedAt, got.FetchedAt, got.ContentHash)
	}

	answer, err := store.PassageAt(stored.DocID, 1)
	if err != nil || answer == nil {
		t.Fatalf("PassageAt: %v %v", answer, err)
	}
	if answer.Kind != KindAnswer || answer.Group != 8 || answer.ParentOrdinal != 0 || answer.Author != "answerer" || answer.Permalink != "https://example.com/a/8" {
		t.Errorf("passage = %+v", answer)
	}
	if len(answer.Sentences) != 2 || answer.Sentence(1) != "Then it stops." || answer.Sentence(2) != "" || answer.Sentence(-1) != "" {
		t.Errorf("sentences = %v", answer.Sentences)
	}
	if missing, err := store.PassageAt(stored.DocID, 5); err != nil || missing != nil {
		t.Errorf("an ordinal past the end is nil, not an error: %v %v", missing, err)
	}
	if before, err := store.PassageAt(stored.DocID, -1); err != nil || before != nil {
		t.Errorf("a negative ordinal is nil: %v %v", before, err)
	}
	if _, err := store.Passage(999999); err == nil {
		t.Error("a missing passage id should be an error")
	}

	ok, fetched, err := store.HasDocument("https://example.com/meta")
	if err != nil || !ok || fetched.IsZero() {
		t.Errorf("HasDocument = %v %v %v", ok, fetched, err)
	}
	if ok, _, err := store.HasDocument("https://example.com/other"); err != nil || ok {
		t.Errorf("unknown document = %v %v", ok, err)
	}

	recent, err := store.RecentDocuments(0, 5)
	if err != nil || len(recent) != 1 || recent[0].ID != stored.DocID {
		t.Errorf("RecentDocuments = %v %v", recent, err)
	}
	if other, err := store.RecentDocuments(src+100, 5); err != nil || len(other) != 0 {
		t.Errorf("another source has no documents: %v %v", other, err)
	}
}

func TestUpsertRejectsEmptyDocuments(t *testing.T) {
	store := openTestStore(t)
	src, _ := store.EnsureSource(SourcePage, "https://example.com/e", "E")
	if _, err := store.UpsertDocument(src, NewDocument{URL: "  ", Passages: []NewPassage{{Text: "x"}}}); err == nil {
		t.Error("a document needs a URL")
	}
	if _, err := store.UpsertDocument(src, NewDocument{URL: "https://example.com/e", Passages: []NewPassage{{Text: "  "}, {Text: ""}}}); err == nil {
		t.Error("a document needs at least one non-blank passage")
	}
	if stats, _ := store.Stats(); stats.Documents != 0 {
		t.Errorf("nothing should be stored: %+v", stats)
	}
	if _, err := Open(""); err == nil {
		t.Error("an empty database path should be rejected")
	}
}

func TestSearchLexicalRanksAndLimits(t *testing.T) {
	store := openTestStore(t)
	src, _ := store.EnsureSource(SourcePage, "https://example.com/s", "S")
	if _, err := store.UpsertDocument(src, sampleDoc("https://example.com/s",
		"Caching caching caching: the cache is everything here.",
		"One mention of a cache among many other unrelated words about deployment and testing and hiring.",
		"Nothing relevant.",
	)); err != nil {
		t.Fatal(err)
	}
	hits, err := store.SearchLexical(`"cache"`, 10)
	if err != nil || len(hits) != 2 {
		t.Fatalf("hits = %v %v", hits, err)
	}
	if hits[0].Score < hits[1].Score {
		t.Errorf("higher score should come first: %v", hits)
	}
	first, _ := store.Passage(hits[0].PassageID)
	if first.Ordinal != 0 {
		t.Errorf("the passage that is mostly about the term should rank first, got ordinal %d", first.Ordinal)
	}
	if limited, _ := store.SearchLexical(`"cache"`, 1); len(limited) != 1 {
		t.Errorf("limit ignored: %v", limited)
	}
	if none, err := store.SearchLexical("", 10); err != nil || none != nil {
		t.Errorf("an empty expression matches nothing: %v %v", none, err)
	}
	if none, err := store.SearchLexical(`"cache"`, 0); err != nil || none != nil {
		t.Errorf("a zero limit returns nothing: %v %v", none, err)
	}
	// Title text is indexed alongside the passage.
	if byTitle, _ := store.SearchLexical(`"notes"`, 10); len(byTitle) != 3 {
		t.Errorf("every passage should match its document title, got %d", len(byTitle))
	}
}
