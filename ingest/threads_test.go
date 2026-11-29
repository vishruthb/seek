package ingest

import (
	"errors"
	"strings"
	"testing"

	"seek/corpus"
)

func TestHNStoryID(t *testing.T) {
	cases := map[string]int64{
		"hn:123": 123,
		"HN:45":  45,
		" hn:7 ": 7,
		"https://news.ycombinator.com/item?id=29576352": 29576352,
		"news.ycombinator.com/item?id=99":               99,
		"http://news.ycombinator.com/item?id=5&p=2":     5,
	}
	for ref, want := range cases {
		got, ok := HNStoryID(ref)
		if !ok || got != want {
			t.Errorf("HNStoryID(%q) = %d, %v; want %d", ref, got, ok, want)
		}
	}
	for _, ref := range []string{"hn:", "hn:abc", "hn:-3", "hn:0", "https://example.com/item?id=1", "microservices", ""} {
		if id, ok := HNStoryID(ref); ok {
			t.Errorf("HNStoryID(%q) = %d, want no match", ref, id)
		}
	}
	if got := HNThreadURL(42); got != "https://news.ycombinator.com/item?id=42" {
		t.Errorf("HNThreadURL = %q", got)
	}
}

func hnFixture() HNItem {
	return HNItem{
		ID:        100,
		Type:      "story",
		Author:    "poster",
		Title:     "  Don't start with   microservices ",
		URL:       "https://example.com/article",
		CreatedAt: "2021-12-16T09:30:00Z",
		Children: []HNItem{
			{
				ID:     101,
				Author: "alice",
				Text: "We ran forty services with a team of five and it nearly sank the company.<p>" +
					"&gt; microservices are always the right choice for every team<p>" +
					"Every deploy needed three people on a call, which is not what anyone signed up for.",
				Children: []HNItem{
					{
						ID:     102,
						Author: "bob",
						Text:   "Same experience here. We merged everything back into one service and the on-call load dropped by half within a month.",
						Children: []HNItem{
							{
								ID:     103,
								Author: "carol",
								Text:   "How long did the merge take you, and did you keep the separate databases or consolidate those as well afterwards?",
							},
						},
					},
					{ID: 104, Author: "dave", Text: "This."},
				},
			},
			{ID: 105, Author: "", Text: "A deleted comment still carries its text here, long enough to pass the length filter for comments."},
			{
				ID:     106,
				Author: "erin",
				Text:   "The counterpoint: with two hundred engineers a monolith became the bottleneck for us, so the answer depends on size.",
			},
		},
	}
}

func TestThreadFromHN(t *testing.T) {
	doc, err := ThreadFromHN(hnFixture())
	if err != nil {
		t.Fatal(err)
	}
	if doc.URL != "https://news.ycombinator.com/item?id=100" || doc.Kind != corpus.DocThread || doc.Site != "Hacker News" {
		t.Errorf("doc = %q %q %q", doc.URL, doc.Kind, doc.Site)
	}
	if doc.Title != "Don't start with microservices" {
		t.Errorf("title = %q", doc.Title)
	}
	if got := doc.PublishedAt.Format("2006-01-02"); got != "2021-12-16" {
		t.Errorf("published = %s", got)
	}

	if len(doc.Passages) != 4 {
		t.Fatalf("want 4 passages (alice, bob, carol, erin), got %d: %q", len(doc.Passages), passageTexts(doc))
	}
	alice, bob, carol, erin := doc.Passages[0], doc.Passages[1], doc.Passages[2], doc.Passages[3]

	if alice.Author != "alice" || alice.Group != 101 || alice.ParentOrdinal != -1 {
		t.Errorf("alice = %+v", alice)
	}
	if alice.Permalink != "https://news.ycombinator.com/item?id=101" || alice.Kind != corpus.KindComment {
		t.Errorf("alice permalink/kind = %q %q", alice.Permalink, alice.Kind)
	}
	if strings.Contains(alice.Text, "always the right choice") {
		t.Errorf("a line quoting someone else must be dropped: %q", alice.Text)
	}
	if alice.Text != "We ran forty services with a team of five and it nearly sank the company.\nEvery deploy needed three people on a call, which is not what anyone signed up for." {
		t.Errorf("alice paragraphs should merge into one passage: %q", alice.Text)
	}

	if bob.Author != "bob" || bob.ParentOrdinal != 0 || bob.Group != 102 {
		t.Errorf("bob should reply to alice's first passage: %+v", bob)
	}
	if carol.Author != "carol" || carol.ParentOrdinal != 1 {
		t.Errorf("carol should reply to bob: %+v", carol)
	}
	if erin.Author != "erin" || erin.ParentOrdinal != -1 {
		t.Errorf("erin is top level: %+v", erin)
	}
	for _, passage := range doc.Passages {
		if passage.Author == "dave" || passage.Author == "" {
			t.Errorf("short or authorless comment kept: %+v", passage)
		}
		if passage.Heading != "" {
			t.Errorf("comments have no section heading: %q", passage.Heading)
		}
	}
}

func TestThreadFromHNAskPostAndEdges(t *testing.T) {
	ask := HNItem{
		ID:     200,
		Author: "asker",
		Title:  "Ask HN: How do you version your services?",
		Text:   "We have twelve services in one repository and releases are getting painful. How do other small teams handle versioning?",
		Children: []HNItem{
			{ID: 201, Author: "replier", Text: "We tag the whole repository and deploy everything together, which removed the need to track compatible versions at all."},
		},
	}
	doc, err := ThreadFromHN(ask)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Passages) != 2 {
		t.Fatalf("want the post text and one reply, got %q", passageTexts(doc))
	}
	if doc.Passages[0].Author != "asker" || doc.Passages[0].Group != 200 {
		t.Errorf("story text passage = %+v", doc.Passages[0])
	}
	// Top-level comments are not replies to the story text.
	if doc.Passages[1].ParentOrdinal != -1 {
		t.Errorf("top-level comment parent = %d", doc.Passages[1].ParentOrdinal)
	}

	if _, err := ThreadFromHN(HNItem{}); err == nil {
		t.Error("an item without an id is not a thread")
	}
	empty := HNItem{ID: 300, Title: "Link only", Children: []HNItem{{ID: 301, Author: "x", Text: "short"}}}
	if _, err := ThreadFromHN(empty); !errors.Is(err, ErrNoContent) {
		t.Errorf("a thread with nothing worth keeping should be ErrNoContent, got %v", err)
	}
	untitled := HNItem{ID: 400, Children: ask.Children}
	doc, err = ThreadFromHN(untitled)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title != "Hacker News discussion 400" {
		t.Errorf("fallback title = %q", doc.Title)
	}
}

func TestThreadFromHNDepthAndFanoutLimits(t *testing.T) {
	long := func(label string) string {
		return label + " is a comment with enough text in it to clear the minimum comment length used by the thread builder."
	}
	var replies []HNItem
	for i := 0; i < hnRepliesPerParent+3; i++ {
		replies = append(replies, HNItem{ID: int64(1000 + i), Author: "r", Text: long("Reply number " + string(rune('A'+i)))})
	}
	deep := HNItem{ID: 2000, Author: "d1", Text: long("Depth one"), Children: []HNItem{
		{ID: 2001, Author: "d2", Text: long("Depth two"), Children: []HNItem{
			{ID: 2002, Author: "d3", Text: long("Depth three")},
		}},
	}}
	story := HNItem{ID: 1, Title: "Limits", Children: []HNItem{
		{ID: 10, Author: "top", Text: long("Top level"), Children: replies},
		{ID: 11, Author: "top2", Text: long("Second top level"), Children: []HNItem{deep}},
	}}
	doc, err := ThreadFromHN(story)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, passage := range doc.Passages {
		counts[passage.Author]++
	}
	if counts["r"] != hnRepliesPerParent {
		t.Errorf("replies kept per parent = %d, want %d", counts["r"], hnRepliesPerParent)
	}
	if counts["d1"] != 1 || counts["d2"] != 1 {
		t.Errorf("depth 1 and 2 replies should be kept: %v", counts)
	}
	if counts["d3"] != 0 {
		t.Errorf("replies deeper than %d levels should be dropped: %v", hnMaxDepth, counts)
	}
}

func TestPostBlocksKeepsCodeSeparateAndDropsQuotes(t *testing.T) {
	blocks := postBlocks(`<p>You can make the tokenizer keep identifiers intact by changing its separators.</p>
<blockquote><p>The unicode61 tokenizer treats all punctuation as separators by default.</p></blockquote>
<pre><code>CREATE VIRTUAL TABLE t USING fts5(x, tokenize = "unicode61 tokenchars '_'");</code></pre>
<p>After that, a search for snake_case names matches the whole name.</p>`, corpus.KindAnswer)
	if len(blocks) != 3 {
		t.Fatalf("want prose, code, prose; got %d: %+v", len(blocks), blocks)
	}
	if blocks[0].Kind != corpus.KindAnswer || blocks[1].Kind != corpus.KindCode || blocks[2].Kind != corpus.KindAnswer {
		t.Errorf("kinds = %q %q %q", blocks[0].Kind, blocks[1].Kind, blocks[2].Kind)
	}
	for _, block := range blocks {
		if strings.Contains(block.Text, "treats all punctuation") {
			t.Errorf("text quoted from another source must not be attributed to the poster: %q", block.Text)
		}
	}
	if postBlocks("   ", corpus.KindComment) != nil {
		t.Error("blank post should give no blocks")
	}
}

func TestThreadFromStackExchange(t *testing.T) {
	longAnswer := func(lead string) string {
		return "<p>" + lead + " " + strings.Repeat("This sentence pads the answer so that it clears the minimum answer length. ", 4) + "</p>"
	}
	question := seQuestion{
		QuestionID:     305665,
		Title:          "How to manage microservices &amp; repos?",
		Link:           "https://softwareengineering.stackexchange.com/questions/305665/how-to-manage-microservices?utm_source=x",
		Body:           "<p>After adopting the microservice approach we have ten to twenty repositories for one application.</p><p>How do small teams keep this manageable?</p>",
		Owner:          seOwner{DisplayName: "shih&#39;peng"},
		CreationDate:   1451606400, // 2016-01-01
		ContentLicense: "CC BY-SA 3.0",
	}
	answers := []seAnswer{
		{AnswerID: 1, QuestionID: 305665, Owner: seOwner{DisplayName: "Michael Durrant"}, Score: 12, Body: longAnswer("Once you get past three or four services things get tricky.")},
		{AnswerID: 2, QuestionID: 305665, Owner: seOwner{DisplayName: "lowscore"}, Score: 0, Body: longAnswer("An unvoted answer that should be skipped.")},
		{AnswerID: 3, QuestionID: 305665, Owner: seOwner{DisplayName: "accepted"}, Score: 0, IsAccepted: true, Body: longAnswer("The accepted answer is kept even with no votes.")},
		{AnswerID: 4, QuestionID: 305665, Owner: seOwner{DisplayName: "terse"}, Score: 50, Body: "<p>Use a monorepo.</p>"},
	}

	doc, ok := threadFromStackExchange(question, answers, "Software Engineering Stack Exchange")
	if !ok {
		t.Fatal("thread should be built")
	}
	if doc.URL != "https://softwareengineering.stackexchange.com/questions/305665/how-to-manage-microservices" {
		t.Errorf("url = %q", doc.URL)
	}
	if doc.Title != "How to manage microservices & repos?" || doc.Author != "shih'peng" {
		t.Errorf("entities not decoded: %q by %q", doc.Title, doc.Author)
	}
	if doc.Kind != corpus.DocThread || doc.Site != "Software Engineering Stack Exchange" || doc.License != "CC BY-SA 3.0" {
		t.Errorf("doc = %+v", doc)
	}
	if got := doc.PublishedAt.Format("2006-01-02"); got != "2016-01-01" {
		t.Errorf("published = %s", got)
	}

	first := doc.Passages[0]
	if first.Kind != corpus.KindQuestion || first.Author != "shih'peng" || first.ParentOrdinal != -1 || first.Permalink != doc.URL {
		t.Errorf("question passage = %+v", first)
	}

	authors := map[string]corpus.NewPassage{}
	for _, passage := range doc.Passages[1:] {
		if passage.Kind != corpus.KindAnswer {
			t.Errorf("non-answer passage after the question: %+v", passage)
		}
		if passage.ParentOrdinal != 0 {
			t.Errorf("answers reply to the question, got parent %d", passage.ParentOrdinal)
		}
		authors[passage.Author] = passage
	}
	if _, kept := authors["Michael Durrant"]; !kept {
		t.Error("voted answer missing")
	}
	if _, kept := authors["accepted"]; !kept {
		t.Error("accepted answer missing")
	}
	if _, kept := authors["lowscore"]; kept {
		t.Error("unvoted, unaccepted answer kept")
	}
	if _, kept := authors["terse"]; kept {
		t.Error("too-short answer kept")
	}
	if got := authors["Michael Durrant"].Permalink; got != "https://softwareengineering.stackexchange.com/a/1" {
		t.Errorf("answer permalink = %q", got)
	}
	if got := authors["accepted"].Group; got != 3 {
		t.Errorf("answer group = %d", got)
	}

	if _, ok := threadFromStackExchange(question, answers[1:2], "x"); ok {
		t.Error("a question with no usable answer should be skipped")
	}
	question.Link = "::bad"
	if _, ok := threadFromStackExchange(question, answers, "x"); ok {
		t.Error("an unusable link should skip the thread")
	}
}

func TestThreadFromStackExchangeCapsAnswers(t *testing.T) {
	question := seQuestion{QuestionID: 9, Title: "Many answers", Link: "https://stackoverflow.com/questions/9/many", Body: "<p>Why does this happen to my program every time?</p>"}
	var answers []seAnswer
	for i := 0; i < seAnswersPerQ+4; i++ {
		answers = append(answers, seAnswer{
			AnswerID: int64(100 + i), QuestionID: 9, Score: 5, Owner: seOwner{DisplayName: "user"},
			Body: "<p>" + strings.Repeat("Answer "+string(rune('A'+i))+" explains the cause in its own distinct words. ", 5) + "</p>",
		})
	}
	doc, ok := threadFromStackExchange(question, answers, "Stack Overflow")
	if !ok {
		t.Fatal("thread should be built")
	}
	groups := map[int]bool{}
	for _, passage := range doc.Passages {
		if passage.Kind == corpus.KindAnswer {
			groups[passage.Group] = true
		}
	}
	if len(groups) != seAnswersPerQ {
		t.Errorf("answers kept = %d, want %d", len(groups), seAnswersPerQ)
	}
}
