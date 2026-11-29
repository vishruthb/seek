package retrieve

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"seek/corpus"
)

func TestParseQuery(t *testing.T) {
	q := ParseQuery("  What breaks when a small team adopts microservices?  ")
	if q.Text != "What breaks when a small team adopts microservices?" {
		t.Errorf("text = %q", q.Text)
	}
	if want := []string{"breaks", "small", "team", "adopts", "microservices"}; !reflect.DeepEqual(q.Terms, want) {
		t.Errorf("terms = %q, want %q", q.Terms, want)
	}
	if len(q.Stems) != len(q.Terms) {
		t.Fatalf("stems and terms must align: %q vs %q", q.Stems, q.Terms)
	}
	if q.Stems[0] != "break" || q.Stems[2] != "team" || q.Stems[3] != "adopt" {
		t.Errorf("stems = %q", q.Stems)
	}
}

func TestParseQueryKeepsIdentifiersAndDedupes(t *testing.T) {
	q := ParseQuery("Why is node.js slower than C++ for teams' team’s TEAM workloads in pgvector_v2?")
	joined := " " + strings.Join(q.Terms, " ") + " "
	for _, want := range []string{" node.js ", " c++ ", " pgvector_v2 ", " slower ", " workloads "} {
		if !strings.Contains(joined, want) {
			t.Errorf("terms %q should contain %q", q.Terms, strings.TrimSpace(want))
		}
	}
	teams := 0
	for _, stem := range q.Stems {
		if stem == "team" {
			teams++
		}
	}
	if teams != 1 {
		t.Errorf("inflections of one word should collapse to one term, got %d in %q", teams, q.Stems)
	}
	for _, term := range q.Terms {
		if stopwords[term] {
			t.Errorf("stopword %q kept", term)
		}
	}

	if empty := ParseQuery("what is the"); len(empty.Terms) != 0 || empty.MatchExpr() != "" {
		t.Errorf("a question of only stopwords has no terms: %+v", empty)
	}
}

func TestMatchExprQuotesTerms(t *testing.T) {
	q := Query{Terms: []string{"plain", `we"ird`, "node.js", "AND"}}
	want := `"plain" OR "we""ird" OR "node.js" OR "AND"`
	if got := q.MatchExpr(); got != want {
		t.Errorf("MatchExpr = %s, want %s", got, want)
	}
}

func TestStemAgreesAcrossInflections(t *testing.T) {
	groups := [][]string{
		{"team", "teams", "team's"},
		{"break", "breaks", "breaking"},
		{"adopt", "adopts", "adopted", "adopting"},
		{"query", "queries"},
		{"index", "indexes", "indexed", "indexing"},
		{"class", "classes"},
		{"process", "processes"},
		{"database", "databases"},
		{"stop", "stopped", "stopping"},
		{"match", "matches", "matched", "matching"},
	}
	for _, group := range groups {
		want := Stem(group[0])
		for _, word := range group[1:] {
			if got := Stem(word); got != want {
				t.Errorf("Stem(%q) = %q but Stem(%q) = %q", word, got, group[0], want)
			}
		}
	}
	for _, short := range []string{"is", "as", "bus", "gas", "less", "status"} {
		if got := Stem(short); got != short {
			t.Errorf("Stem(%q) = %q, short and -ss/-us words should be left alone", short, got)
		}
	}
}

func TestStemAgreesForWordsEndingInE(t *testing.T) {
	for _, pair := range [][2]string{
		{"service", "services"},
		{"microservice", "microservices"},
		{"node", "nodes"},
		{"cache", "caches"},
		{"page", "pages"},
		{"queue", "queues"},
		{"cache", "caching"},
	} {
		if a, b := Stem(pair[0]), Stem(pair[1]); a != b {
			t.Errorf("Stem(%q) = %q but Stem(%q) = %q", pair[0], a, pair[1], b)
		}
	}
}

func TestStemSet(t *testing.T) {
	set := StemSet("The teams were adopting pgvector; the team’s deploys failed.")
	for _, want := range []string{"team", "adopt", "pgvector", "deploy", "fail"} {
		if !set[want] {
			t.Errorf("stem set %v missing %q", set, want)
		}
	}
	if set["the"] || set["were"] {
		t.Errorf("stopwords in stem set: %v", set)
	}
}

func TestEmbedText(t *testing.T) {
	if got := EmbedText(" Title ", " Section ", "Body."); got != "Title — Section\nBody." {
		t.Errorf("EmbedText = %q", got)
	}
	if got := EmbedText("Title", "", "Body."); got != "Title\nBody." {
		t.Errorf("EmbedText without heading = %q", got)
	}
	if got := EmbedText("", "Orphan heading", "Body."); got != "Body." {
		t.Errorf("EmbedText without title = %q", got)
	}
}

func TestContextSnippet(t *testing.T) {
	if got := ContextSnippet(nil, true); got != "" {
		t.Errorf("nil passage = %q", got)
	}
	short := &corpus.Passage{Text: "A  short\npassage."}
	if got := ContextSnippet(short, false); got != "A short passage." {
		t.Errorf("short passage should be returned whole with collapsed space: %q", got)
	}

	words := strings.Repeat("naïve café résumé ", 40) // multi-byte runes throughout
	long := &corpus.Passage{Text: words}
	head := ContextSnippet(long, false)
	tail := ContextSnippet(long, true)
	for name, snippet := range map[string]string{"head": head, "tail": tail} {
		if !utf8.ValidString(snippet) {
			t.Errorf("%s snippet is not valid UTF-8: %q", name, snippet)
		}
		if len(snippet) > contextBytes+8 {
			t.Errorf("%s snippet too long: %d bytes", name, len(snippet))
		}
	}
	if !strings.HasSuffix(head, " …") || !strings.HasPrefix(head, "naïve café") {
		t.Errorf("head snippet = %q", head)
	}
	if !strings.HasPrefix(tail, "… ") || !strings.HasSuffix(tail, "résumé") {
		t.Errorf("tail snippet = %q", tail)
	}
	// Cuts land on word boundaries.
	if strings.HasSuffix(strings.TrimSuffix(head, " …"), "caf") || strings.HasPrefix(strings.TrimPrefix(tail, "… "), "é") {
		t.Errorf("snippet cut inside a word: head=%q tail=%q", head, tail)
	}

	// No spaces at all: the cut must still land on a rune boundary.
	solid := &corpus.Passage{Text: "a" + strings.Repeat("é", 400)}
	for _, fromEnd := range []bool{false, true} {
		if got := ContextSnippet(solid, fromEnd); !utf8.ValidString(got) {
			t.Errorf("unbroken text cut mid-rune (fromEnd=%v)", fromEnd)
		}
	}
}
