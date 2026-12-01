package app

import "strings"

// stopwords are words that say nothing about a question's topic.
var stopwords = wordSet(`
	a about above after again all also am an and any are as at be because
	been before being between both but by can could did do does doing done
	down during each either else even ever every few for from get gets got
	had has have having he her here hers him his how i if in into is it its
	itself just let like may me might mine more most much must my no nor not
	now of off ok okay on once one only or other our ours out over own please
	pls same say says she should show so some such tell than that the their
	theirs them then there these they this those though through to too under
	until up us use used using very want was way we were what when where
	whether which while who whom whose why will with without would yes yet
	you your yours explain example examples give make thing things work works
	need needs know really still help
`)

// contentWords returns the lowercase words of text that can name a topic,
// in order, without repeats.
func contentWords(text string) []string {
	seen := map[string]bool{}
	var words []string
	for _, word := range wordRE.FindAllString(strings.ToLower(text), -1) {
		word = strings.Trim(word, "'")
		if len(word) < 2 || stopwords[word] || seen[word] || isNumber(word) {
			continue
		}
		seen[word] = true
		words = append(words, word)
	}
	return words
}
