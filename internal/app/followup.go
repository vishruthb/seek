package app

import (
	"regexp"
	"strings"
)

// A follow-up that only asks to reshape the last answer (shorter, simpler,
// as a table) needs no new search: the sources it was written from are
// reused. The rules are deliberately narrow. A question that names a new
// topic, or asks for anything current, is searched as usual, and /retry
// always searches.

var (
	// What the question asks to be done to the answer.
	reshapeRE = regexp.MustCompile(`\b(re-?summari[sz]e|summari[sz]e|summary|tl;?dr|shorten|shorter|briefer|condense|simplify|simpler|eli5|rephrase|reword|rewrite|elaborate|expand|clarify|explain|in other words|say that again|more details?|what do you mean|what does that mean|as a table|as bullets|as a list|bullet points|step by step|continue|go on|keep going)\b`)
	// Anything that wants new information is searched.
	freshRE = regexp.MustCompile(`\b(search|look up|google|find|latest|newest|current|currently|today|news|recent|price|compare|versus|vs)\b`)
	wordRE  = regexp.MustCompile(`[a-z0-9']+`)
)

// reshapeFiller is every word a reshaping request can use without naming a
// topic: words that point back at the answer, and small talk around them.
var reshapeFiller = wordSet(`
	that this it its those these above previous prior last your the answer
	response reply explanation part bit point section paragraph sentence
	sentences line lines word words code example examples list table
	a an and as at be but by can could do for from give i in into is just
	make me more much my of ok okay on one or please pls put show so some
	than then to two three four five up us was way with would you
	again short brief quick quickly simple plain english little less
	shorter simpler briefer now thanks
`)

func wordSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(words) {
		set[word] = true
	}
	return set
}

const maxReshapeWords = 12

// refersToLastAnswer reports whether question only asks to reshape the
// previous answer: it names a reshaping ("summarize", "as a table") and no
// topic of its own. "summarize that" qualifies; "summarize the raft paper"
// does not.
func refersToLastAnswer(question string) bool {
	question = strings.ToLower(strings.TrimSpace(question))
	if question == "" || strings.Contains(question, "@[") || strings.Contains(question, "://") {
		return false
	}
	if len(strings.Fields(question)) > maxReshapeWords || freshRE.MatchString(question) || !reshapeRE.MatchString(question) {
		return false
	}
	rest := reshapeRE.ReplaceAllString(question, " ")
	for _, word := range wordRE.FindAllString(rest, -1) {
		if !isNumber(word) && !reshapeFiller[word] {
			return false
		}
	}
	return true
}

func isNumber(word string) bool {
	for _, r := range word {
		if r < '0' || r > '9' {
			return false
		}
	}
	return word != ""
}

// A follow-up such as "what about python?" or "is it thread safe" names
// little of its own topic, so searching it alone finds nothing useful. It is
// searched together with the question before it.

var (
	// connectiveRE matches openings that continue the last question.
	connectiveRE = regexp.MustCompile(`^(and|also|but|so|then|or|plus|what about|how about|what if|same|versus|vs\.?|compared to|instead)\b`)
	// backReferences are words that point at something said before.
	backReferences = wordSet(`it its it's they them their these those this that he him his she her`)
)

const (
	maxContextualWords = 10
	// maxCarriedWords caps how much of the previous query rides along, so a
	// long chain of follow-ups does not grow the query without end.
	maxCarriedWords = 16
)

// leansOnContext reports whether question needs the previous question to be
// searched: it opens with a connective ("and in rust?"), is a few words
// ("why?", "in python"), or refers back ("is it thread safe") while naming
// at most two topic words of its own.
func leansOnContext(question string) bool {
	question = strings.ToLower(strings.TrimSpace(question))
	if question == "" || strings.Contains(question, "@[") || strings.Contains(question, "://") {
		return false
	}
	words := wordRE.FindAllString(question, -1)
	switch {
	case len(words) == 0:
		return false
	case connectiveRE.MatchString(question):
		return true
	case len(words) <= 3:
		// "why?" or "in python" leans on the last question; "postgres
		// vacuum full" is a topic of its own.
		return len(contentWords(question)) <= 1
	case len(words) > maxContextualWords:
		return false
	}
	for _, word := range words {
		if backReferences[word] {
			return len(contentWords(question)) <= 2
		}
	}
	return false
}

// contextualSearchQuery is the search query for a follow-up: the previous
// turn's query, capped, then the follow-up.
func contextualSearchQuery(previous Turn, query string) string {
	carried := strings.TrimSpace(previous.SearchQuery)
	if carried == "" {
		carried = strings.TrimSpace(previous.Query)
	}
	if words := strings.Fields(carried); len(words) > maxCarriedWords {
		carried = strings.Join(words[:maxCarriedWords], " ")
	}
	if carried == "" {
		return query
	}
	return carried + " " + query
}

// reusableTurn returns the turn whose sources a follow-up can reuse: the
// previous one, if it was answered and its search results are still in
// memory. A chat reopened from history has none, so it searches.
func (m *model) reusableTurn(turn Turn) (Turn, bool) {
	previous, ok := m.priorTurn(len(m.turns) - 1)
	if !ok || m.orchestrator == nil || !m.orchestrator.WebSearchEnabled() || turn.PipedInput != nil || len(turn.AttachedFiles) > 0 || !refersToLastAnswer(turn.Query) {
		return Turn{}, false
	}
	if previous.Error != "" || strings.TrimSpace(previous.Response) == "" || !previous.resultsKept {
		return Turn{}, false
	}
	return previous, true
}
