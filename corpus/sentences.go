package corpus

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Span is a half-open byte range [Start, End) into a passage's text.
type Span struct {
	Start int `json:"s"`
	End   int `json:"e"`
}

// abbreviations that end in a period without ending a sentence.
var abbreviations = map[string]bool{
	"e.g": true, "i.e": true, "etc": true, "vs": true, "cf": true, "al": true,
	"mr": true, "mrs": true, "ms": true, "dr": true, "prof": true, "sr": true,
	"jr": true, "st": true, "fig": true, "eq": true, "sec": true, "no": true,
	"vol": true, "approx": true, "inc": true, "ltd": true, "co": true,
	"corp": true, "dept": true, "est": true, "viz": true, "ca": true,
	"u.s": true, "u.k": true, "a.m": true, "p.m": true, "ph.d": true,
	"jan": true, "feb": true, "mar": true, "apr": true, "jun": true,
	"jul": true, "aug": true, "sep": true, "sept": true, "oct": true,
	"nov": true, "dec": true, "resp": true, "incl": true, "esp": true,
}

// abbreviations that are normally followed by more of the same sentence even
// when the next word is capitalised ("e.g. Postgres").
var midSentenceAbbreviations = map[string]bool{
	"e.g": true, "i.e": true, "vs": true, "cf": true, "mr": true, "mrs": true,
	"ms": true, "dr": true, "prof": true, "st": true, "fig": true, "eq": true,
	"sec": true, "no": true, "vol": true, "approx": true, "viz": true,
	"ca": true, "resp": true, "incl": true, "esp": true,
}

const minSentenceBytes = 4

// SplitSentences segments passage text into sentence spans. Code is kept as a
// single unit, and line-structured kinds (lists, tables) are split per line
// before sentence rules apply, so every span is a complete, quotable unit.
func SplitSentences(text, kind string) []Span {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if kind == KindCode {
		return trimSpans(text, []Span{{0, len(text)}})
	}

	var spans []Span
	offset := 0
	for _, line := range strings.SplitAfter(text, "\n") {
		if strings.TrimSpace(line) != "" {
			for _, span := range splitLine(line) {
				spans = append(spans, Span{Start: offset + span.Start, End: offset + span.End})
			}
		}
		offset += len(line)
	}
	return mergeFragments(text, trimSpans(text, spans))
}

func splitLine(line string) []Span {
	var spans []Span
	start := 0
	for i := 0; i < len(line); {
		r, size := utf8.DecodeRuneInString(line[i:])
		if !isTerminator(r) {
			i += size
			continue
		}

		// Swallow runs of terminators ("?!", "...") and trailing closers.
		end := i + size
		for end < len(line) {
			next, nextSize := utf8.DecodeRuneInString(line[end:])
			if !isTerminator(next) && !isCloser(next) {
				break
			}
			end += nextSize
		}

		if end >= len(line) {
			break
		}
		next, _ := utf8.DecodeRuneInString(line[end:])
		if !unicode.IsSpace(next) {
			// "3.14", "example.com", "v1.2" — not a boundary.
			i = end
			continue
		}

		following := firstNonSpace(line[end:])
		if following == utf8.RuneError {
			break
		}
		if r == '.' && !periodEndsSentence(line[start:i], following) {
			i = end
			continue
		}
		// A lowercase continuation means the mark sat inside the sentence:
		// `He asked "why now?" and left.` or "It worked... until it broke."
		if unicode.IsLower(following) {
			i = end
			continue
		}

		spans = append(spans, Span{Start: start, End: end})
		start = end
		i = end
	}
	if start < len(line) {
		spans = append(spans, Span{Start: start, End: len(line)})
	}
	return spans
}

func periodEndsSentence(before string, following rune) bool {
	word := lastToken(before)
	lower := strings.ToLower(strings.TrimRight(word, "."))
	if lower == "" {
		return true
	}
	// Single-letter initials: "J. Smith", "A. B. Testing".
	if utf8.RuneCountInString(lower) == 1 && unicode.IsUpper(firstRune(word)) {
		return false
	}
	if midSentenceAbbreviations[lower] {
		return false
	}
	if abbreviations[lower] {
		// "etc." or "U.S." can end a sentence; only split when the next
		// word clearly starts a new one.
		return unicode.IsUpper(following) || unicode.IsDigit(following) || isOpener(following)
	}
	// Numbered list markers at the very start: "1. Install the thing".
	if strings.TrimSpace(before) == word && isAllDigits(lower) {
		return false
	}
	return true
}

func isTerminator(r rune) bool {
	return r == '.' || r == '!' || r == '?' || r == '…'
}

func isCloser(r rune) bool {
	switch r {
	case '"', '\'', ')', ']', '}', '”', '’', '»':
		return true
	}
	return false
}

func isOpener(r rune) bool {
	switch r {
	case '"', '\'', '(', '[', '“', '‘', '«':
		return true
	}
	return false
}

func firstNonSpace(s string) rune {
	for _, r := range s {
		if !unicode.IsSpace(r) {
			return r
		}
	}
	return utf8.RuneError
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

func lastToken(s string) string {
	s = strings.TrimRightFunc(s, unicode.IsSpace)
	idx := strings.LastIndexFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || r == '(' || r == '[' || r == '"' || r == '“'
	})
	if idx < 0 {
		return s
	}
	_, size := utf8.DecodeRuneInString(s[idx:])
	return s[idx+size:]
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func trimSpans(text string, spans []Span) []Span {
	out := spans[:0]
	for _, span := range spans {
		for span.Start < span.End {
			r, size := utf8.DecodeRuneInString(text[span.Start:span.End])
			if !unicode.IsSpace(r) {
				break
			}
			span.Start += size
		}
		for span.End > span.Start {
			r, size := utf8.DecodeLastRuneInString(text[span.Start:span.End])
			if !unicode.IsSpace(r) {
				break
			}
			span.End -= size
		}
		if span.End > span.Start {
			out = append(out, span)
		}
	}
	return out
}

// mergeFragments folds tiny fragments ("No.", "1.") into a neighbour on the
// same line so that no selectable unit is a meaningless shard.
func mergeFragments(text string, spans []Span) []Span {
	if len(spans) < 2 {
		return spans
	}
	out := make([]Span, 0, len(spans))
	for idx := 0; idx < len(spans); idx++ {
		span := spans[idx]
		if span.End-span.Start >= minSentenceBytes {
			out = append(out, span)
			continue
		}
		if idx+1 < len(spans) && !strings.Contains(text[span.End:spans[idx+1].Start], "\n") {
			spans[idx+1].Start = span.Start
			continue
		}
		if len(out) > 0 && !strings.Contains(text[out[len(out)-1].End:span.Start], "\n") {
			out[len(out)-1].End = span.End
			continue
		}
		out = append(out, span)
	}
	return out
}
