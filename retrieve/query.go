// Package retrieve finds the passages worth reading for a question: lexical
// and semantic search over the local corpus, fused, reranked for explanatory
// usefulness and narrowed to a small set of complementary excerpts.
package retrieve

import (
	"regexp"
	"strings"
)

var (
	termRE = regexp.MustCompile(`[\p{L}\p{N}][\p{L}\p{N}_+#.'’-]*`)

	stopwords = makeSet(`a about above after again all also am an and any are aren't as at be because been
		before being below between both but by can can't cannot could couldn't did didn't do does doesn't doing
		don't down during each ever few for from further get gets got had hadn't has hasn't have haven't having
		he her here hers him his how however i i'm i've if in into is isn't it it's its just let like me more most
		much my no nor not of off on once one only or other ought our ours out over own same she should shouldn't
		so some such than that that's the their theirs them then there there's these they they're this those
		through to too under until up us use used using very was wasn't we we're were weren't what what's when
		where which while who whom why will with won't would wouldn't you you're your yours actually really
		something someone anything explain tell know think want need please vs versus`)
)

func makeSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(words) {
		set[word] = true
	}
	return set
}

// Query is a question prepared for retrieval.
type Query struct {
	Text  string
	Terms []string // distinct content words, in order of appearance
	Stems []string // stemmed Terms, used for coverage checks
	// Weights holds one weight per term: rare words in the corpus say more
	// about what a question is about than common ones.
	Weights []float64
}

func ParseQuery(text string) Query {
	q := Query{Text: strings.TrimSpace(text)}
	seen := map[string]bool{}
	for _, raw := range termRE.FindAllString(strings.ToLower(q.Text), -1) {
		term := strings.Trim(strings.ReplaceAll(raw, "’", "'"), ".'-")
		if len(term) < 2 || stopwords[term] {
			continue
		}
		stem := Stem(term)
		if seen[stem] {
			continue
		}
		seen[stem] = true
		q.Terms = append(q.Terms, term)
		q.Stems = append(q.Stems, stem)
	}
	return q
}

// MatchExpr builds an FTS5 expression that matches any content term. BM25
// then ranks passages by how many, and how rare, the matched terms are.
func (q Query) MatchExpr() string {
	parts := make([]string, 0, len(q.Terms))
	for _, term := range q.Terms {
		parts = append(parts, `"`+strings.ReplaceAll(term, `"`, `""`)+`"`)
	}
	return strings.Join(parts, " OR ")
}

// Stem is a deliberately small suffix stripper. It only needs to agree with
// itself so that "teams" in a question matches "team" in a passage, and
// "services" matches "service".
func Stem(word string) string {
	word = strings.TrimSuffix(word, "'s")
	n := len(word)
	switch {
	case n > 4 && strings.HasSuffix(word, "ies"):
		return word[:n-3] + "y"
	case n > 5 && strings.HasSuffix(word, "sses"):
		word = word[:n-2]
	case n > 5 && strings.HasSuffix(word, "ing"):
		word = undouble(word[:n-3])
	case n > 4 && strings.HasSuffix(word, "ed"):
		word = undouble(word[:n-2])
	case n > 4 && strings.HasSuffix(word, "es") && !strings.HasSuffix(word, "ses"):
		word = word[:n-2]
	case n > 3 && strings.HasSuffix(word, "s") && !strings.HasSuffix(word, "ss") && !strings.HasSuffix(word, "us"):
		word = word[:n-1]
	}
	// A final "e" is dropped on every path, otherwise "service" and
	// "services" (→ "servic") would never meet.
	if len(word) > 3 {
		word = strings.TrimSuffix(word, "e")
	}
	return word
}

func undouble(stem string) string {
	n := len(stem)
	if n > 3 && stem[n-1] == stem[n-2] && !strings.ContainsRune("aeiouls", rune(stem[n-1])) {
		return stem[:n-1]
	}
	return stem
}

// StemSet returns the distinct stems of the content words in text.
func StemSet(text string) map[string]bool {
	set := map[string]bool{}
	for _, raw := range termRE.FindAllString(strings.ToLower(text), -1) {
		term := strings.Trim(strings.ReplaceAll(raw, "’", "'"), ".'-")
		if len(term) < 2 || stopwords[term] {
			continue
		}
		set[Stem(term)] = true
	}
	return set
}
